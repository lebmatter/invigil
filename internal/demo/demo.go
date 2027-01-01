// Package demo runs a public demo site: a database of its own that is
// emptied and filled with sample exams, people and results every time the
// server starts, and accounts a visitor signs in to with one click.
package demo

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/stuffbin"
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/models"
)

// markerTable is in every database this package made. Reset empties no
// other: turning demo mode on against a real site's database is refused.
const markerTable = "invigil_demo"

// ErrNotDemo is returned by Reset for a database it did not make.
var ErrNotDemo = errors.New("the database has tables that demo mode did not make: it needs an empty database of its own, which it empties again at every start")

// Reset empties a demo database and installs the current tables in it. It
// takes a database with no tables, or one it made before.
func Reset(db *sqlx.DB, fs stuffbin.FileSystem) error {
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tables []string
	if err := tx.Select(&tables, `SELECT tablename FROM pg_tables WHERE schemaname = current_schema()`); err != nil {
		return err
	}
	made := false
	for i, t := range tables {
		made = made || t == markerTable
		tables[i] = pq.QuoteIdentifier(t)
	}
	if len(tables) > 0 {
		if !made {
			return ErrNotDemo
		}
		if _, err := tx.Exec(`DROP TABLE ` + strings.Join(tables, ", ") + ` CASCADE`); err != nil {
			return err
		}
	}
	// In the same transaction, so a start that fails later on leaves a
	// database that the next one still knows as its own.
	if _, err := tx.Exec(`CREATE TABLE ` + markerTable + ` (made_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	_, err = store.Install(db, fs, store.Migrations)
	return err
}

// Account is a way into the demo site, offered on its login page.
type Account struct {
	// Key names it in the login call.
	Key   string
	Label string
	About string
	email string
}

// KeyCandidate is the account that is made anew for each visitor.
const KeyCandidate = "candidate"

// Accounts are the ways in, in the order the login page shows them.
var Accounts = []Account{
	{Key: KeyCandidate, Label: "Candidate", About: "Take an exam. You get an account of your own."},
	{Key: "examiner", Label: "Examiner", About: "Proctor candidates and mark written answers.", email: "examiner@example.com"},
	{Key: "manager", Label: "Exam manager", About: "Build exams, schedule them and read the results.", email: "manager@example.com"},
	{Key: "partner", Label: "Partner", About: "An outside organisation: its own exams, candidates and results.", email: "partner@example.com"},
	{Key: "admin", Label: "Administrator", About: "Everything, with users, teams and the audit log.", email: "admin@example.com"},
}

// User returns the user to sign a visitor in as. Asking for a candidate
// makes one, registered for the exam that is open.
func User(co *core.Core, key string) (*models.User, error) {
	for _, a := range Accounts {
		if a.Key != key {
			continue
		}
		if key == KeyCandidate {
			return newGuest(co)
		}
		return co.GetUserByEmail(a.email)
	}
	return nil, core.Invalid("There is no such demo account")
}

func newGuest(co *core.Core) (*models.User, error) {
	id := strings.ToLower(core.NewID(8))
	u, err := co.CreateUser(core.NewUser{Email: "guest-" + id + "@example.com", FirstName: "Guest", LastName: id,
		Roles: []string{models.RoleCandidate}})
	if err != nil {
		return nil, err
	}
	// Another visitor may have deleted the schedule; the guest can still
	// look around and register for what is open.
	if _, err := co.AddCandidates(all, OpenSchedule, []string{u.Email}, ""); err != nil && core.ErrCode(err) >= 500 {
		return nil, err
	}
	// A past too: an exam of the partner's and one of the site's, passed,
	// each with its certificate.
	for _, name := range GuestHistory {
		if err := sitInPast(co, u, name); err != nil && core.ErrCode(err) >= 500 {
			return nil, err
		}
	}
	// The demo training, in My trainings; one another visitor unpublished,
	// archived or deleted is left out.
	if err := assignTraining(co, u); err != nil && core.ErrCode(err) >= 500 {
		return nil, err
	}
	return u, nil
}

// assignTraining assigns the demo training to u, due in two weeks.
func assignTraining(co *core.Core, u *models.User) error {
	list, err := co.DemoTrainings(all)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Key == demoTraining && d.Imported {
			_, err := co.AssignTraining(all, core.AssignInput{Training: d.Training, Emails: []string{u.Email}, Due: trainingDue(co)})
			return err
		}
	}
	return nil
}

// trainingDue is two weeks from today, as the date an assignment takes.
func trainingDue(co *core.Core) string {
	return co.Now().In(co.Location()).AddDate(0, 0, 14).Format("2006-01-02")
}

// GuestHistory are the past sittings every guest has passed: the partner's
// Earth and Space last week, and the site's World Capitals yesterday.
var GuestHistory = []string{finishedSchedule, markingSchedule}

// sitInPast registers u for a schedule that is over and sits it then, on a
// clock of its own, answering every question right; a paper with typed
// answers is marked by the demo examiner. The exam's certificates are then
// issued. A schedule another visitor deleted or changed is left out.
func sitInPast(co *core.Core, u *models.User, schedule string) error {
	s, err := co.GetSchedule(all, schedule)
	if err != nil {
		return err
	}
	start := s.StartDateTime.Time
	clock := &Clock{}
	clock.set(start.Add(-time.Hour))
	past := co.Clocked(clock.Now)
	if _, err := past.AddCandidates(all, schedule, []string{u.Email}, ""); err != nil {
		return err
	}
	list, err := past.ScheduleCandidates(all, schedule)
	if err != nil {
		return err
	}
	var sub string
	for _, c := range list {
		if c.Candidate == u.Email {
			sub = c.ID
		}
	}
	if sub == "" {
		return core.NotFound("Attempt")
	}
	qs, err := past.ExamQuestions(all, s.ExamID)
	if err != nil {
		return err
	}

	clock.set(start.Add(2 * time.Minute))
	if _, err := past.StartExam(u, sub); err != nil {
		return err
	}
	for _, x := range qs {
		q, err := past.GetQuestion(all, x.QuestionID)
		if err != nil {
			return err
		}
		if _, err := past.SubmitAnswer(u, sub, q.ID, 0, answer(q, true), false); err != nil {
			return err
		}
	}
	clock.set(start.Add(9 * time.Minute))
	if _, err := past.EndExam(u, sub); err != nil {
		return err
	}

	clock.set(start.Add(3 * time.Hour))
	examiner, err := past.GetUserByEmail("examiner@example.com")
	if err != nil {
		return err
	}
	answers, err := past.EvaluationAnswers(examiner, sub)
	if err != nil && core.ErrCode(err) >= 500 {
		return err
	}
	for _, a := range answers {
		if a.EvaluationStatus == models.AnswerPending {
			if err := markPaper(past, examiner, sub); err != nil {
				return err
			}
			break
		}
	}
	_, err = past.IssueCertificates(all, schedule)
	return err
}

// Clock is a clock that can be set, for making a past.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// Now returns the time the clock was set to.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *Clock) set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

func wrap(what string, err error) error {
	if err != nil {
		return fmt.Errorf("demo: %s: %w", what, err)
	}
	return nil
}
