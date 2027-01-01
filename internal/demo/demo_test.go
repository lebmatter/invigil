package demo_test

import (
	"errors"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/demo"
	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/internal/testutil"
)

var all = core.Scope{All: true}

func count(t *testing.T, db *testutil.DB, q string, want int) {
	t.Helper()
	var n int
	if err := db.Get(&n, q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if n != want {
		t.Errorf("%s: %d, want %d", q, n, want)
	}
}

func TestResetAndSeed(t *testing.T) {
	db := testutil.NewDB(t)
	t.Cleanup(db.Close)

	// A site's database is never emptied, even one with nobody in it yet.
	if _, err := db.Exec(`INSERT INTO users (email) VALUES ('real@example.com')`); err != nil {
		t.Fatal(err)
	}
	if err := demo.Reset(db.DB, db.FS); !errors.Is(err, demo.ErrNotDemo) {
		t.Fatalf("resetting a real site: %v", err)
	}
	count(t, db, `SELECT COUNT(*) FROM users`, 1)

	var schema string
	if err := db.Get(&schema, `SELECT current_schema()`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP SCHEMA ` + schema + ` CASCADE; CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 3, 1, 0, 20, 0, 0, time.UTC)
	// Twice: the second reset empties what the first one made.
	for range 2 {
		if err := demo.Reset(db.DB, db.FS); err != nil {
			t.Fatal(err)
		}
		count(t, db, `SELECT COUNT(*) FROM users`, 0)
		if todo, err := store.Pending(db.DB, store.Migrations); err != nil || len(todo) != 0 {
			t.Fatalf("migrations waiting after a reset: %v %v", todo, err)
		}
		q, err := store.LoadQueries(db.DB, db.FS)
		if err != nil {
			t.Fatal(err)
		}
		clock := &demo.Clock{}
		co := core.New(db.DB, q, core.Opt{RootURL: "http://demo.test", Now: clock.Now})
		if err := demo.Seed(co, clock, now); err != nil {
			t.Fatal(err)
		}
		if !clock.Now().Equal(now) {
			t.Errorf("the clock was left at %s", clock.Now())
		}

		count(t, db, `SELECT COUNT(*) FROM schedules`, 5)
		count(t, db, `SELECT COUNT(*) FROM submissions WHERE status = 'Submitted'`, 14)
		count(t, db, `SELECT COUNT(*) FROM submissions WHERE status = 'Not Attempted'`, 2)
		count(t, db, `SELECT COUNT(*) FROM submissions WHERE status = 'Registered'`, 8)
		// 60% passes: five of last week's seven have 3 or more right, and
		// the two of yesterday's papers that were marked passed.
		count(t, db, `SELECT COUNT(*) FROM certificates`, 7)
		count(t, db, `SELECT COUNT(*) FROM submissions WHERE evaluation_status = 'Pending'`, 5)
		count(t, db, `SELECT COUNT(*) FROM quizzes WHERE status = 'Published'`, 2)
		// The demo training, published with a certificate and open to all,
		// assigned to the batch.
		count(t, db, `SELECT COUNT(*) FROM trainings WHERE demo_key = 'training_infosec' AND status = 'Published'
			AND self_enroll AND enable_certificate`, 1)
		count(t, db, `SELECT COUNT(*) FROM training_assignments WHERE batch_id IS NOT NULL AND due_at IS NOT NULL`, 1)
		count(t, db, `SELECT COUNT(*) FROM users WHERE password_hash <> ''`, 0)
		count(t, db, `SELECT COUNT(*) FROM exams WHERE partner_id = 'Horizon Learning'`, 1)

		// The partner sees the exam handed to it, with its schedules.
		pu, err := demo.User(co, "partner")
		if err != nil {
			t.Fatal(err)
		}
		psc, err := core.ScopeFor(pu)
		if err != nil || psc.Partner != "Horizon Learning" {
			t.Fatalf("partner scope: %+v %v", psc, err)
		}

		open, err := co.OpenExams()
		if err != nil || len(open) != 2 {
			t.Fatalf("open exams: %v %v", open, err)
		}
		for _, a := range demo.Accounts {
			u, err := demo.User(co, a.Key)
			if err != nil {
				t.Fatalf("%s: %v", a.Key, err)
			}
			if again, err := demo.User(co, a.Key); err != nil || (again.ID == u.ID) == (a.Key == demo.KeyCandidate) {
				t.Errorf("%s: second visitor got %v (%v)", a.Key, again, err)
			}
		}
		if _, err := demo.User(co, "root"); core.ErrCode(err) != 400 {
			t.Errorf("unknown account: %v", err)
		}

		// A guest can start straight away, and still gets in when another
		// visitor has deleted the schedule.
		g, err := demo.User(co, demo.KeyCandidate)
		if err != nil {
			t.Fatal(err)
		}
		// and has passed two exams before, the partner's and the site's,
		// each with its certificate.
		d, err := co.CandidateDashboard(g)
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Past) != len(demo.GuestHistory) {
			t.Fatalf("guest's history: %+v", d.Past)
		}
		for _, p := range d.Past {
			if p.ResultStatus != "Passed" || !p.ShowResult || p.Certificate == "" {
				t.Errorf("guest's %s: %+v", p.ExamTitle, p)
			}
		}
		var partnered int
		if err := db.Get(&partnered, `SELECT COUNT(*) FROM certificates c JOIN submissions s ON s.id = c.submission_id
			JOIN exams e ON e.id = s.exam_id WHERE s.candidate_id = $1 AND e.partner_id IS NOT NULL`, g.ID); err != nil {
			t.Fatal(err)
		}
		if partnered != 1 {
			t.Errorf("guest's certificates of a partner's exam: %d", partnered)
		}
		// and has the demo training in My trainings.
		mine, err := co.MyTrainings(g)
		if err != nil || len(mine) != 1 || mine[0].Title != "Information security essentials" {
			t.Fatalf("guest's trainings: %+v %v", mine, err)
		}
		live, err := co.LiveExam(g)
		if err != nil || live == nil || !live.IsLive || live.ExamSchedule != demo.OpenSchedule {
			t.Fatalf("guest's exam: %+v %v", live, err)
		}
		if _, err := co.AddCandidates(all, demo.CameraSchedule, []string{g.Email}, ""); err != nil {
			t.Fatal(err)
		}
		if live, err = co.LiveExam(g); err != nil || live.ExamSchedule != demo.CameraSchedule || !live.EnableVideoProctoring {
			t.Fatalf("after registering for the camera exam: %+v %v", live, err)
		}
		if err := co.DeleteSchedule(all, demo.OpenSchedule); err != nil {
			t.Fatal(err)
		}
		if _, err := demo.User(co, demo.KeyCandidate); err != nil {
			t.Errorf("guest without the schedule: %v", err)
		}
	}
}
