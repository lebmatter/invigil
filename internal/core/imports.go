package core

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

const (
	// MaxImportUsers bounds one CSV import.
	MaxImportUsers = 20000
	// maxImportFailures is how many failed rows an import keeps to show.
	maxImportFailures = 500
	// importStaleAfter is how long a running import may go without
	// finishing a row before its worker is taken to be gone.
	importStaleAfter = 2 * time.Minute
)

// importRow is one user of an uploaded CSV.
type importRow struct {
	Line      int
	Email     string
	FirstName string
	LastName  string
	Roles     []string
}

// parseUserCSV reads a user list. The first row names the columns: email is
// required; first_name, last_name and roles (separated by spaces, commas, ;
// or |) are optional. A user without roles is a candidate.
func parseUserCSV(text string) ([]importRow, error) {
	rd := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	// Read row by row to keep each one's line in the file: blank lines are
	// skipped by the reader, and a quoted cell can span several.
	var (
		col  map[string]int
		rows []importRow
	)
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, Invalid("The file is not valid CSV: %v", err)
		}
		if col == nil {
			col = map[string]int{}
			for i, h := range rec {
				col[strings.ToLower(strings.TrimSpace(h))] = i
			}
			if _, ok := col["email"]; !ok {
				return nil, Invalid("The first row must name the columns, and one must be \"email\"")
			}
			continue
		}
		if len(rows) == MaxImportUsers {
			return nil, Invalid("Import at most %d users at a time", MaxImportUsers)
		}
		cell := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return strings.TrimSpace(rec[i])
			}
			return ""
		}
		roles := strings.FieldsFunc(strings.ToLower(cell("roles")), func(r rune) bool {
			return r == ' ' || r == ';' || r == '|' || r == ','
		})
		if len(roles) == 0 {
			roles = []string{models.RoleCandidate}
		}
		line, _ := rd.FieldPos(0)
		rows = append(rows, importRow{
			Line: line, Email: cell("email"), FirstName: cell("first_name"), LastName: cell("last_name"), Roles: roles,
		})
	}
	if len(rows) == 0 {
		return nil, Invalid("The file needs a header row and at least one user")
	}
	return rows, nil
}

// StartUserImport checks an uploaded user list and queues it. The accounts
// are created in the background by RunNextUserImport; GetUserImport reports
// how far it has got. by is the admin who uploaded it. With invite, each new
// user is emailed a link to set a password.
func (c *Core) StartUserImport(by int64, csvText string, invite bool, filename string) (*models.UserImport, error) {
	rows, err := parseUserCSV(csvText)
	if err != nil {
		return nil, err
	}
	var id int64
	if err := c.q.InsertUserImport.Get(&id, by, invite, csvText, len(rows), c.now(), nil, models.ImportUsers, cleanFilename(filename)); err != nil {
		return nil, err
	}
	c.event("user_import", "import_users", strconv.FormatInt(id, 10), map[string]any{"rows": len(rows), "invite": invite})
	wake(c.importWake)
	return c.GetUserImport(id)
}

// StartBatchImport checks an uploaded user list and queues it for a batch
// the caller may access. The background worker creates a candidate account
// for each row that has none, emails the new ones a link to set a password,
// and adds everyone to the batch. A row needs a first name; a roles column
// is ignored, so the file cannot hand out roles.
func (c *Core) StartBatchImport(sc Scope, batch, csvText, filename string) (*models.UserImport, error) {
	b, err := c.GetBatch(sc, batch)
	if err != nil {
		return nil, err
	}
	rows, err := parseUserCSV(csvText)
	if err != nil {
		return nil, err
	}
	var id int64
	by := sql.NullInt64{Int64: sc.UserID, Valid: sc.UserID != 0}
	if err := c.q.InsertUserImport.Get(&id, by, true, csvText, len(rows), c.now(), b.ID, models.ImportBatchUsers, cleanFilename(filename)); err != nil {
		return nil, err
	}
	c.event("batch", "import_batch_users", b.ID, map[string]any{"import": id, "rows": len(rows)})
	wake(c.importWake)
	return c.GetBatchImport(sc, b.ID, id)
}

// GetBatchImport returns an import into a batch the caller may access: the
// one with the given id, or the batch's latest when id is 0.
func (c *Core) GetBatchImport(sc Scope, batch string, id int64) (*models.UserImport, error) {
	b, err := c.GetBatch(sc, batch)
	if err != nil {
		return nil, err
	}
	var imp models.UserImport
	if err := c.q.GetBatchUserImport.Get(&imp, b.ID, id); err != nil {
		return nil, notFoundOr(err, "Import")
	}
	return &imp, nil
}

// GetUserImport returns an import by id, or the latest one when id is 0.
func (c *Core) GetUserImport(id int64) (*models.UserImport, error) {
	var (
		imp models.UserImport
		err error
	)
	if id == 0 {
		err = c.q.GetLatestUserImport.Get(&imp)
	} else {
		err = c.q.GetUserImport.Get(&imp, id)
	}
	if err != nil {
		return nil, notFoundOr(err, "Import")
	}
	return &imp, nil
}

// UserImportQueued signals that an import has been queued in this process.
func (c *Core) UserImportQueued() <-chan struct{} { return c.importWake }

// RunNextUserImport takes the oldest waiting import and creates its users,
// recording progress after every row. It reports whether there was an import
// to run. An import that was cut short (the process stopped) is carried on
// from the row it had reached. When ctx is cancelled the import is handed
// back for the next run. Unexpected errors on a row are passed to logf and
// the row is counted as failed.
func (c *Core) RunNextUserImport(ctx context.Context, logf func(format string, args ...any)) (bool, error) {
	var job struct {
		ID         int64   `db:"id"`
		SendInvite bool    `db:"send_invite"`
		CSV        string  `db:"csv"`
		Processed  int     `db:"processed"`
		BatchID    *string `db:"batch_id"`
	}
	now := c.now()
	if err := c.q.ClaimUserImport.Get(&job, now, now.Add(-importStaleAfter)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, nil
		}
		return false, err
	}

	rows, err := parseUserCSV(job.CSV)
	if err != nil {
		// It parsed when it was uploaded, so this is not expected.
		_, ferr := c.q.FinishUserImport.Exec(job.ID, models.ImportFailed, "The file could not be read", c.now())
		return true, ferr
	}
	for _, row := range rows[min(job.Processed, len(rows)):] {
		if ctx.Err() != nil {
			_, err := c.q.ReleaseUserImport.Exec(job.ID)
			return true, err
		}
		created, existing, failed, failures := 0, 0, 0, "[]"
		isNew, err := c.importUser(row, job.SendInvite, job.BatchID)
		switch {
		case err != nil:
			msg := "Could not be created"
			if code := ErrCode(err); code >= 400 && code < 500 {
				msg = err.Error()
			} else {
				logf("error: import %d: user on line %d: %v", job.ID, row.Line, err)
			}
			b, _ := json.Marshal([]models.ImportFailure{{Line: row.Line, Email: row.Email, Error: msg}})
			failed, failures = 1, string(b)
		case isNew:
			created = 1
		default:
			existing = 1
		}
		res, err := c.q.AdvanceUserImport.Exec(job.ID, created, existing, failed, failures, maxImportFailures, c.now())
		if err != nil {
			return true, err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			// No longer ours to run.
			return true, nil
		}
	}
	if _, err = c.q.FinishUserImport.Exec(job.ID, models.ImportDone, "", c.now()); err != nil {
		return true, err
	}
	// One row for the import, with what it did; the accounts it made are
	// not rows of their own.
	if im, err := c.GetUserImport(job.ID); err == nil {
		m := map[string]any{"import": im.ID, "rows": im.Total, "created": im.Created, "existing": im.Existing, "failed": im.Failed}
		if job.BatchID != nil {
			c.event("batch", "finish_batch_import", *job.BatchID, m)
		} else {
			c.event("user_import", "finish_user_import", strconv.FormatInt(job.ID, 10), m)
		}
	}
	return true, nil
}

// importUser creates the account of one row unless it exists, and invites a
// new user if asked to. With a batch, the row needs a first name, the user is
// a candidate whatever the file says, and joins the batch. It reports
// whether the account was created. Doing a row twice changes nothing, which
// is what lets an import that was cut short carry on.
func (c *Core) importUser(row importRow, invite bool, batch *string) (bool, error) {
	if batch != nil {
		if row.FirstName == "" {
			return false, Invalid("First name is required")
		}
		row.Roles = []string{models.RoleCandidate}
	}
	c = c.quiet()
	u, isNew, err := c.GetOrCreateUser(NewUser{
		Email: row.Email, FirstName: row.FirstName, LastName: row.LastName, Roles: row.Roles,
	})
	if err != nil {
		return false, err
	}
	if batch != nil && !isNew {
		b, err := c.getBatch(*batch)
		if err != nil {
			return false, err
		}
		if !enrollable(u, b.PartnerID != nil) {
			return false, errNotEnrollable
		}
	}
	if isNew && invite {
		if err := c.SendPasswordLink(u, true); err != nil {
			return false, err
		}
	}
	if batch != nil {
		if _, err := c.addToBatch(*batch, u.ID); err != nil {
			return false, err
		}
	}
	return isNew, nil
}
