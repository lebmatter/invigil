package core

import (
	"database/sql"
	"encoding/json"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/lebmatter/invigil/models"
)

// The import history: every file imported, whatever it held, is a row of
// bulk_imports. User lists run there in the background (imports.go);
// question and exam files are saved in the request and recorded as they
// ended (recordImport).

// maxImportHistory bounds one page of the history.
const maxImportHistory = 100

// cleanFilename keeps the base name of an uploaded file, for the history.
func cleanFilename(name string) string {
	name = strings.TrimSpace(path.Base(strings.ReplaceAll(name, "\\", "/")))
	if name == "." || name == "/" {
		return ""
	}
	for len(name) > 200 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// recordImport adds a question or exam import that has ended to the history.
// A failure to record is logged, not returned: the import itself stands.
func (c *Core) recordImport(sc Scope, kind, target, filename string, total, created int, failures []QuestionImportFailure, failed int, cause error) {
	status, msg := models.ImportDone, ""
	if cause != nil || failed > 0 {
		status = models.ImportFailed
	}
	if cause != nil {
		msg = "The file could not be imported"
		if ErrCode(cause) < 500 {
			msg = cause.Error()
		}
	}
	if failures == nil {
		failures = []QuestionImportFailure{}
	}
	b, _ := json.Marshal(failures)
	by := sql.NullInt64{Int64: sc.UserID, Valid: sc.UserID != 0}
	var id int64
	if err := c.q.InsertFinishedImport.Get(&id, kind, by, status, target, cleanFilename(filename), total, created, failed, b, msg, c.now()); err != nil {
		c.logf("error: recording a %s import: %v", kind, err)
	}
}

// ImportHistoryFilter narrows ListImports.
type ImportHistoryFilter struct {
	Kind   string // "" = every kind
	Before int64  // 0 = from the newest
	Limit  int
}

// ListImports returns the import history the caller may see, newest first:
// an admin sees every import, anyone else the imports they ran. The rows
// carry no failures; GetImport has them.
func (c *Core) ListImports(sc Scope, f ImportHistoryFilter) ([]models.BulkImport, error) {
	switch f.Kind {
	case "", models.ImportUsers, models.ImportBatchUsers, models.ImportQuestions, models.ImportExam:
	default:
		return nil, Invalid("Unknown kind of import: %s", f.Kind)
	}
	if f.Limit <= 0 || f.Limit > maxImportHistory {
		f.Limit = maxImportHistory
	}
	var who int64
	if !sc.All {
		if sc.UserID == 0 {
			return nil, Forbidden("")
		}
		who = sc.UserID
	}
	out := []models.BulkImport{}
	if err := c.q.QueryBulkImports.Select(&out, who, f.Kind, f.Before, f.Limit); err != nil {
		return nil, err
	}
	return out, nil
}

// GetImport returns one import of the history the caller may see.
func (c *Core) GetImport(sc Scope, id int64) (*models.BulkImport, error) {
	var imp models.BulkImport
	if err := c.q.GetBulkImport.Get(&imp, id); err != nil {
		return nil, notFoundOr(err, "Import")
	}
	if !sc.All && (imp.CreatedBy == nil || *imp.CreatedBy != sc.UserID || sc.UserID == 0) {
		return nil, NotFound("Import")
	}
	return &imp, nil
}
