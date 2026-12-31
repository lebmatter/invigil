package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// sit registers a new candidate, starts their exam and answers the first
// question correctly (one of two marks: a pass at 50%).
func sit(t *testing.T, c *core.Core, schedule, email string) (*models.User, string) {
	t.Helper()
	u, id := enrol(t, c, schedule, email)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	q, err := c.PaperQuestion(u, id, 1)
	noErr(t, err)
	_, err = c.SubmitAnswer(u, id, q.Name, 1, "1", false)
	noErr(t, err)
	return u, id
}

func TestResultFollowsShowResultPolicy(t *testing.T) {
	c := setup(t)
	publish := clock.Now().Add(72 * time.Hour).Format(time.RFC3339)
	policies := map[string]*models.Exam{
		models.ShowAfterSubmission: paper(t, c, "At once", func(in *core.ExamInput) { in.ShowResult = sp(models.ShowAfterSubmission) }),
		models.ShowAfterSchedule:   paper(t, c, "After schedule", nil),
		models.ShowNever:           paper(t, c, "Never", func(in *core.ExamInput) { in.ShowResult = sp(models.ShowNever) }),
		models.ShowAfterDate: paper(t, c, "On a date", func(in *core.ExamInput) {
			in.ShowResult, in.ShowResultAfterDate = sp(models.ShowAfterDate), sp(publish)
		}),
	}
	type seat struct {
		u  *models.User
		id string
	}
	scheds := map[string]*models.Schedule{}
	for policy, e := range policies {
		scheds[policy] = mkSchedule(t, c, "sched "+e.Title, e.ID, 1)
	}
	clock.Advance(61 * time.Minute)
	seats := map[string]seat{}
	for policy, s := range scheds {
		u, id := sit(t, c, s.ID, strings.ReplaceAll(strings.ToLower(policy), " ", "")+"@example.com")
		seats[policy] = seat{u, id}
	}

	result := func(policy string) *core.ResultView {
		t.Helper()
		v, err := c.Result(seats[policy].u, seats[policy].id)
		noErr(t, err)
		return v
	}

	// While the exam is on there is no result to show, whatever the policy.
	for policy := range policies {
		if v := result(policy); v.Type != core.ResultPending || !strings.Contains(v.Message, "in progress") {
			t.Fatalf("%s, in progress: %+v", policy, v)
		}
	}
	for policy, st := range seats {
		_, err := c.EndExam(st.u, st.id)
		noErr(t, err)
		_ = policy
	}

	// Just submitted.
	if v := result(models.ShowAfterSubmission); v.Type != core.ResultScorecard || v.Submission.TotalMarks != 1 ||
		v.Submission.ResultStatus != models.ResultPassed || v.ExamTitle != "At once" || v.ExamTotalMarks != 2 {
		t.Fatalf("after submission: %+v", v)
	}
	if v := result(models.ShowAfterSchedule); v.Type != core.ResultPending || !strings.Contains(v.Message, "Result will be published after") {
		t.Fatalf("after schedule, early: %+v", v)
	}
	if v := result(models.ShowNever); v.Type != core.ResultPending || !strings.Contains(v.Message, "will not be displayed") {
		t.Fatalf("never: %+v", v)
	}
	if v := result(models.ShowAfterDate); v.Type != core.ResultPending || !strings.Contains(v.Message, "Result will be published after") {
		t.Fatalf("on a date, early: %+v", v)
	}

	// The schedule is over.
	clock.Advance(time.Hour)
	if v := result(models.ShowAfterSchedule); v.Type != core.ResultScorecard {
		t.Fatalf("after schedule, late: %+v", v)
	}
	if v := result(models.ShowAfterDate); v.Type != core.ResultPending {
		t.Fatalf("on a date, before it: %+v", v)
	}
	// The date has come; "never" still means never.
	clock.Advance(72 * time.Hour)
	if v := result(models.ShowAfterDate); v.Type != core.ResultScorecard {
		t.Fatalf("on a date, after it: %+v", v)
	}
	if v := result(models.ShowNever); v.Type != core.ResultPending {
		t.Fatalf("never, later: %+v", v)
	}
}

func TestResultStatesAndAccess(t *testing.T) {
	c := setup(t)
	noErr(t, c.SaveSettings(models.Settings{LinkedinShareText: "I scored {score}", XShareText: "Passed {exam_name}"}))
	e := paper(t, c, "Net", func(in *core.ExamInput) {
		in.ShowResult, in.EnableVideoProctoring = sp(models.ShowAfterSubmission), fb(true)
	})
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	_, absent := enrol(t, c, s.ID, "absent@example.com")
	late, lateID := enrol(t, c, s.ID, "late@example.com")
	clock.Advance(61 * time.Minute)
	u, id := sit(t, c, s.ID, "a@example.com")
	bad, badID := sit(t, c, s.ID, "bad@example.com")
	other, _ := enrol(t, c, s.ID, "other@example.com")

	// Only the candidate and staff. The proctor supervises; the score is
	// not theirs to see here.
	_, err = c.Result(other, id)
	wantCode(t, err, 403)
	_, err = c.Result(proctor, id)
	wantCode(t, err, 403)
	_, err = c.Result(nil, id)
	wantCode(t, err, 403)
	_, err = c.Result(u, "nope")
	wantCode(t, err, 404)

	_, err = c.EndExam(u, id)
	noErr(t, err)
	for _, who := range []*models.User{u, boss(t, c)} {
		v, err := c.Result(who, id)
		noErr(t, err)
		if v.Type != core.ResultScorecard || v.LinkedinShareText != "I scored {score}" || v.XShareText != "Passed {exam_name}" ||
			v.Submission.Candidate != "a@example.com" {
			t.Fatalf("scorecard: %+v", v)
		}
	}

	// Terminated: the reason given by the system, not a score.
	noErr(t, c.PostMessage(bad, badID, "timeout", models.MsgCritical, models.WarnNoFaceTimeout))
	v, err := c.Result(bad, badID)
	noErr(t, err)
	if v.Type != core.ResultTerminated || !strings.Contains(v.Message, "no face was visible") {
		t.Fatalf("terminated: %+v", v)
	}
	// A termination with no notice on record still explains itself.
	_, err = tdb.DB.Exec(`DELETE FROM messages WHERE submission_id = $1`, badID)
	noErr(t, err)
	v, err = c.Result(bad, badID)
	noErr(t, err)
	if v.Type != core.ResultTerminated || !strings.Contains(v.Message, "violation of exam rules") {
		t.Fatalf("terminated without a notice: %+v", v)
	}

	// Opening the result after time ran out closes the paper first: the
	// one never started becomes Not Attempted.
	_, err = c.StartExam(late, lateID)
	noErr(t, err)
	clock.Advance(time.Hour)
	v, err = c.Result(late, lateID)
	noErr(t, err)
	if v.Submission.Status != models.SubSubmitted || v.Type != core.ResultScorecard || v.Submission.ResultStatus != models.ResultFailed {
		t.Fatalf("expired paper: %+v %+v", v, v.Submission)
	}
	v, err = c.Result(boss(t, c), absent)
	noErr(t, err)
	if v.Type != core.ResultPending || !strings.Contains(v.Message, "did not attempt") {
		t.Fatalf("no-show: %+v", v)
	}

	// Written answers hold the result back until they are evaluated.
	_, err = tdb.DB.Exec(`UPDATE submissions SET evaluation_status = 'Pending' WHERE id = $1`, id)
	noErr(t, err)
	v, err = c.Result(u, id)
	noErr(t, err)
	if v.Type != core.ResultPending || !strings.Contains(v.Message, "Evaluation pending") {
		t.Fatalf("evaluation pending: %+v", v)
	}
	// Evaluated but undecided is not shown as a score either.
	_, err = tdb.DB.Exec(`UPDATE submissions SET evaluation_status = 'NA', result_status = 'NA' WHERE id = $1`, id)
	noErr(t, err)
	v, err = c.Result(u, id)
	noErr(t, err)
	if v.Type != core.ResultPending || !strings.Contains(v.Message, "not evaluated yet") {
		t.Fatalf("undecided: %+v", v)
	}
	// A cancelled registration has no result.
	_, err = tdb.DB.Exec(`UPDATE submissions SET status = 'Registration Cancelled' WHERE id = $1`, id)
	noErr(t, err)
	v, err = c.Result(u, id)
	noErr(t, err)
	if v.Type != core.ResultPending || !strings.Contains(v.Message, "cancelled") {
		t.Fatalf("cancelled: %+v", v)
	}
}
