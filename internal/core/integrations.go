package core

import (
	"database/sql"
	"encoding/base64"
	"errors"
	mrand "math/rand/v2"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// What integrations reach through team tokens, which have no person behind
// them: everything here takes the token's strict team scope (TeamScope),
// never a user.

// tokenScope refuses a scope that is not a token's strict team scope.
func tokenScope(sc Scope) (string, error) {
	if !sc.Strict || len(sc.Teams) != 1 {
		return "", Forbidden("")
	}
	return sc.Teams[0], nil
}

// submissionIn returns a submission of the scope's team. One of another
// team, or of none, is not found, so a token cannot learn it exists.
func (c *Core) submissionIn(sc Scope, id string) (*models.Submission, error) {
	team, err := tokenScope(sc)
	if err != nil {
		return nil, err
	}
	if err := c.SubmissionInTeam(id, team); err != nil {
		return nil, err
	}
	return c.getSubmission(id)
}

// SubmissionDetailIn is SubmissionDetail for a token's team.
func (c *Core) SubmissionDetailIn(sc Scope, id string) (*SubmissionDetail, error) {
	sub, err := c.submissionIn(sc, id)
	if err != nil {
		return nil, err
	}
	return c.submissionDetail(sub)
}

// GrantExtraTimeIn is GrantExtraTime for a token's team.
func (c *Core) GrantExtraTimeIn(sc Scope, id string, minutes int) (*models.Submission, error) {
	if minutes < 0 || minutes > MaxExtraMinutes {
		return nil, Invalid("Extra time must be between 0 and %d minutes", MaxExtraMinutes)
	}
	sub, err := c.submissionIn(sc, id)
	if err != nil {
		return nil, err
	}
	return c.grantExtraTime(sub, minutes)
}

// --- feeds -------------------------------------------------------------------

// feedSettle is how long a change waits before a feed shows it, so a
// change committed late with an earlier time is not paged past.
const feedSettle = 5 * time.Second

// FeedFilter asks for a page of a feed.
type FeedFilter struct {
	Exam, Schedule string
	// Since shows changes at or after it; Cursor, from the page before,
	// carries on after its last row and wins over Since.
	Since  *time.Time
	Cursor string
	Limit  int
}

// after returns where a feed page starts.
func (f FeedFilter) after() (time.Time, string, error) {
	if f.Cursor != "" {
		return decodeCursor(f.Cursor)
	}
	if f.Since != nil {
		return *f.Since, "", nil
	}
	return time.Unix(0, 0).UTC(), "", nil
}

func (f FeedFilter) limit() int {
	if f.Limit <= 0 {
		return 100
	}
	return min(f.Limit, 200)
}

func encodeCursor(t time.Time, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(strconv.FormatInt(t.UnixMicro(), 10) + ":" + id))
}

func decodeCursor(s string) (time.Time, string, error) {
	bad := Invalid("The cursor is not one this API gave")
	if len(s) > 400 {
		return time.Time{}, "", bad
	}
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return time.Time{}, "", bad
	}
	us, id, ok := strings.Cut(string(b), ":")
	n, err := strconv.ParseInt(us, 10, 64)
	if !ok || err != nil || id == "" {
		return time.Time{}, "", bad
	}
	return time.UnixMicro(n).UTC(), id, nil
}

// ResultRow is one finished attempt in the results feed.
type ResultRow struct {
	Submission       string     `db:"id" json:"submission"`
	Schedule         string     `db:"schedule_id" json:"schedule"`
	Exam             string     `db:"exam_id" json:"exam"`
	ExamTitle        string     `db:"exam_title" json:"exam_title"`
	Candidate        string     `db:"candidate_email" json:"candidate"`
	CandidateName    string     `db:"candidate_name" json:"name,omitempty"`
	Status           string     `db:"status" json:"status"`
	ResultStatus     string     `db:"result_status" json:"result"`
	EvaluationStatus string     `db:"evaluation_status" json:"evaluation"`
	Marks            float64    `db:"total_marks" json:"marks"`
	OutOf            int        `db:"out_of" json:"out_of"`
	StartedAt        *time.Time `db:"exam_started_time" json:"started_at"`
	SubmittedAt      *time.Time `db:"exam_submitted_time" json:"submitted_at"`
	Certificate      *string    `db:"certificate" json:"certificate"`
	UpdatedAt        time.Time  `db:"updated_at" json:"updated_at"`
}

// TeamResults pages through the finished attempts (submitted, ended or
// not attempted) of a token's team, oldest change first. An attempt shows
// again when it changes, as when its evaluation is finished. next is ""
// on the last page.
func (c *Core) TeamResults(sc Scope, f FeedFilter) (rows []ResultRow, next string, err error) {
	team, err := tokenScope(sc)
	if err != nil {
		return nil, "", err
	}
	at, id, err := f.after()
	if err != nil {
		return nil, "", err
	}
	n := f.limit()
	rows = []ResultRow{}
	if err := c.q.QueryTeamResults.Select(&rows, team, f.Exam, f.Schedule, at, id, c.now().Add(-feedSettle), n); err != nil {
		return nil, "", err
	}
	if len(rows) == n {
		last := rows[n-1]
		next = encodeCursor(last.UpdatedAt, last.Submission)
	}
	return rows, next, nil
}

// CertificateRow is one issued certificate in the certificates feed.
type CertificateRow struct {
	ID            string    `db:"id" json:"id"`
	Exam          string    `db:"exam_id" json:"exam"`
	ExamTitle     string    `db:"exam_title" json:"exam_title"`
	Schedule      string    `db:"schedule_id" json:"schedule"`
	Submission    string    `db:"submission_id" json:"submission"`
	Candidate     string    `db:"candidate_email" json:"candidate"`
	CandidateName string    `db:"candidate_name" json:"name,omitempty"`
	IssueDate     string    `db:"issue_date" json:"issue_date"`
	ExpiryDate    *string   `db:"expiry_date" json:"expiry_date"`
	CreatedAt     time.Time `db:"created_at" json:"created_at"`
	VerifyURL     string    `db:"-" json:"verify_url"`
}

// TeamCertificates pages through the certificates issued for a token's
// team's exams, oldest first.
func (c *Core) TeamCertificates(sc Scope, f FeedFilter) (rows []CertificateRow, next string, err error) {
	team, err := tokenScope(sc)
	if err != nil {
		return nil, "", err
	}
	at, id, err := f.after()
	if err != nil {
		return nil, "", err
	}
	n := f.limit()
	rows = []CertificateRow{}
	if err := c.q.QueryTeamCertificates.Select(&rows, team, f.Exam, at, id, c.now().Add(-feedSettle), n); err != nil {
		return nil, "", err
	}
	for i := range rows {
		rows[i].VerifyURL = c.opt.RootURL + "/verify-certificate?id=" + rows[i].ID
	}
	if len(rows) == n {
		last := rows[n-1]
		next = encodeCursor(last.CreatedAt, last.ID)
	}
	return rows, next, nil
}

// --- roster sync -------------------------------------------------------------

// RosterRow is one person to register for a schedule.
type RosterRow struct {
	Email     string `json:"email"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
}

// Roster outcomes.
const (
	RosterRegistered = "registered"
	RosterCreated    = "created"
	RosterAlready    = "already"
	RosterRefused    = "refused"
)

// RosterOutcome is what became of one row.
type RosterOutcome struct {
	Email   string `json:"email"`
	Outcome string `json:"outcome"`
	Reason  string `json:"reason,omitempty"`
}

// SyncCandidates registers people for a schedule of a token's team. An
// existing account is registered if it is an enabled candidate-only
// account, and never changed. An unknown email gets a candidate account
// when create is set (within the site's allowed email domains), and is
// refused otherwise. A new account is emailed a link to set its password,
// as a batch upload's are: candidates always sign in to Invigil
// themselves, and the API never signs anyone in. Staff and disabled accounts are refused with the same
// reason, so a token cannot tell them apart. Every row stands alone and
// registering twice changes nothing, so a call that fails part way can be
// sent again.
func (c *Core) SyncCandidates(sc Scope, schedule string, rows []RosterRow, create bool) ([]RosterOutcome, error) {
	if _, err := tokenScope(sc); err != nil {
		return nil, err
	}
	s, err := c.GetSchedule(sc, schedule)
	if err != nil {
		return nil, err
	}
	if s.Status == models.StatusCompleted {
		return nil, Invalid("This schedule is over; candidates can no longer be added")
	}
	out := make([]RosterOutcome, 0, len(rows))
	seen := map[string]bool{}
	// One row for the sync: counts and the ids of who was made or added.
	loud := c
	c = c.quiet()
	made, added := []int64{}, []int64{}
	defer func() {
		n := map[string]int{}
		for _, o := range out {
			n[o.Outcome]++
		}
		if len(made) > 0 || len(added) > 0 {
			loud.event("schedule", "sync_candidates", s.ID, map[string]any{"rows": len(rows), "outcomes": n,
				"new_users": idList(made), "users": idList(added)})
		}
	}()
	for _, r := range rows {
		o := RosterOutcome{Email: strings.TrimSpace(r.Email)}
		email, err := NormalizeEmail(r.Email)
		if err != nil {
			o.Outcome, o.Reason = RosterRefused, "not a valid email"
			out = append(out, o)
			continue
		}
		o.Email = email
		if seen[email] {
			o.Outcome, o.Reason = RosterRefused, "listed twice"
			out = append(out, o)
			continue
		}
		seen[email] = true

		isNew := false
		u, err := c.GetUserByEmail(email)
		switch {
		case err == nil:
		case ErrCode(err) != 404:
			return out, err
		case !create:
			o.Outcome, o.Reason = RosterRefused, "no account"
			out = append(out, o)
			continue
		default:
			u, err = c.CreateUser(NewUser{Email: email, FirstName: r.FirstName, LastName: r.LastName, Roles: []string{models.RoleCandidate}})
			if ErrCode(err) == 409 { // made meanwhile
				u, err = c.GetUserByEmail(email)
			} else if err == nil {
				isNew = true
				made = append(made, u.ID)
				if err := c.SendPasswordLink(u, c.siteName(), true); err != nil {
					return out, err
				}
			}
			if err != nil {
				if ErrCode(err) == 400 {
					o.Outcome, o.Reason = RosterRefused, err.Error()
					out = append(out, o)
					continue
				}
				return out, err
			}
		}
		if !u.Enabled || !u.OnlyCandidate() {
			o.Outcome, o.Reason = RosterRefused, "this account cannot be registered"
			out = append(out, o)
			continue
		}
		ok, err := c.register(s, u.ID, nil)
		if err != nil {
			return out, err
		}
		if ok {
			added = append(added, u.ID)
		}
		switch {
		case isNew:
			o.Outcome = RosterCreated
		case ok:
			o.Outcome = RosterRegistered
		default:
			o.Outcome = RosterAlready
		}
		out = append(out, o)
	}
	return out, nil
}

// --- idempotency -------------------------------------------------------------

// IdempotencyTTL is how long the answer to a REST call sent with an
// Idempotency-Key is kept.
const IdempotencyTTL = 24 * time.Hour

// IdempotentAnswer is the kept answer to a call.
type IdempotentAnswer struct {
	// Request tells calls apart: a key sent again with another request is
	// refused, not answered with the first one's answer.
	Request string `db:"request"`
	Status  int    `db:"status"`
	Body    []byte `db:"body"`
}

// GetIdempotent returns the kept answer to a token's call with key, or nil.
func (c *Core) GetIdempotent(token, key string) (*IdempotentAnswer, error) {
	var a IdempotentAnswer
	err := c.q.GetIdempotent.Get(&a, token, key, c.now().Add(-IdempotencyTTL))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &a, nil
}

// PutIdempotent keeps the answer to a token's call with key; the first
// answer kept stays. Now and then it drops answers past their day.
func (c *Core) PutIdempotent(token, key string, a IdempotentAnswer) error {
	now := c.now()
	if _, err := c.q.PutIdempotent.Exec(token, key, a.Request, a.Status, a.Body, now); err != nil {
		return err
	}
	if mrand.IntN(64) == 0 {
		_, err := c.q.PruneIdempotent.Exec(now.Add(-IdempotencyTTL))
		return err
	}
	return nil
}
