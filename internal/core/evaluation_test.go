package core_test

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// essay is a submitted paper with one auto-graded choice question (1 mark,
// answered right) and two written answers of 5 marks each; the pass mark is
// 6 of 11. ev is its evaluator.
type essay struct {
	c      *core.Core
	s      *models.Schedule
	ev     *models.User
	cand   *models.User
	id     string
	choice string
	texts  []string // question ids of the written answers, in paper order
}

func newEssay(t *testing.T) *essay {
	t.Helper()
	c := setup(t)
	mkCategory(t, c, staff, "Choice")
	mkCategory(t, c, staff, "Written")
	fill(t, c, staff, "Choice", 1, 1)
	for _, q := range []string{"Explain TCP", "Explain UDP"} {
		_, err := c.CreateQuestion(staff, inputQ("Written", q, 5))
		noErr(t, err)
	}
	in := examIn("Essay", row("Choice", 1, 1), row("Written", 2, 5))
	in.QuestionType, in.PassPercentage = sp(models.TypeMixed), ff(50)
	in.ShowResult = sp(models.ShowAfterSubmission)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)

	x := &essay{c: c, s: mkSchedule(t, c, "sched", e.ID, 1)}
	x.ev = mkUser(t, c, "ev@example.com")
	_, err = c.SetScheduleExaminers(staff, x.s.ID, []core.ExaminerInput{{Examiner: "ev@example.com", CanEvaluate: true}})
	noErr(t, err)
	x.cand, x.id = enrol(t, c, x.s.ID, "cand@example.com")
	return x
}

// sit answers the paper and submits it.
func (x *essay) sit(t *testing.T) {
	t.Helper()
	clock.Advance(61 * time.Minute)
	_, err := x.c.StartExam(x.cand, x.id)
	noErr(t, err)
	for seq := 1; seq <= 3; seq++ {
		q, err := x.c.PaperQuestion(x.cand, x.id, seq)
		noErr(t, err)
		answer := "1"
		if q.Type == models.TypeUserInput {
			answer = "my essay <script>alert(1)</script>"
			x.texts = append(x.texts, q.Name)
		} else {
			x.choice = q.Name
		}
		_, err = x.c.SubmitAnswer(x.cand, x.id, q.Name, seq, answer, false)
		noErr(t, err)
	}
	_, err = x.c.EndExam(x.cand, x.id)
	noErr(t, err)
}

func TestEvaluationFlow(t *testing.T) {
	x := newEssay(t)
	c := x.c

	// Nothing to mark until the paper is in.
	pending, err := c.EvaluatorPending(x.ev)
	noErr(t, err)
	if len(pending) != 0 {
		t.Fatalf("pending before submission: %+v", pending)
	}
	_, err = c.EvaluationAnswers(x.ev, x.id)
	wantCode(t, err, 400)

	x.sit(t)
	got := sub(t, c, x.id)
	if got.EvaluationStatus != models.EvalPending || got.ResultStatus != models.ResultNA || got.TotalMarks != 1 {
		t.Fatalf("submitted paper: %+v", got)
	}

	pending, err = c.EvaluatorPending(x.ev)
	noErr(t, err)
	if len(pending) != 1 || pending[0].SubmissionID != x.id || pending[0].Title != "Essay" || pending[0].ScheduleID != x.s.ID {
		t.Fatalf("pending: %+v", pending)
	}
	// Papers are marked blind.
	if p := pending[0]; p.CandidateName != "Candidate 1" || strings.Contains(p.CandidateName, "Test") {
		t.Fatalf("candidate named to the evaluator: %+v", p)
	}
	cards, err := c.EvaluatorCards(x.ev)
	noErr(t, err)
	if len(cards) != 1 || cards[0].Description != "1 submission pending evaluation." || cards[0].ActionLink != "/evaluate" ||
		cards[0].RoleLabel != "Evaluation" || cards[0].StartDisplay != "Ready now" {
		t.Fatalf("cards: %+v", cards)
	}

	answers, err := c.EvaluationAnswers(x.ev, x.id)
	noErr(t, err)
	if len(answers) != 3 {
		t.Fatalf("answers: %+v", answers)
	}
	for _, a := range answers {
		switch a.QuestionType {
		case models.TypeUserInput:
			if a.EvaluationStatus != models.AnswerPending || a.MaxMarks != 5 || !strings.HasPrefix(a.Answer, "my essay") {
				t.Fatalf("written answer: %+v", a)
			}
		default:
			if a.EvaluationStatus != models.AnswerAuto || !a.IsCorrect || a.MaxMarks != 1 {
				t.Fatalf("choice answer: %+v", a)
			}
		}
	}

	// Marks outside the question's range, and for things an evaluator
	// does not mark, are refused.
	for _, bad := range []float64{-1, 5.5, 100, math.NaN(), math.Inf(1)} {
		_, err = c.SaveMarks(x.ev, x.id, x.texts[0], bad, "")
		wantCode(t, err, 400)
	}
	_, err = c.SaveMarks(x.ev, x.id, x.choice, 1, "") // auto-graded
	wantCode(t, err, 400)
	_, err = c.SaveMarks(x.ev, x.id, "nope", 1, "")
	wantCode(t, err, 400)
	_, err = c.SaveMarks(x.ev, x.id, x.texts[0], 1, strings.Repeat("x", 4001))
	wantCode(t, err, 400)
	if got := sub(t, c, x.id); got.TotalMarks != 1 || got.EvaluationStatus != models.EvalPending {
		t.Fatalf("paper changed by refused marks: %+v", got)
	}
	_, err = c.FinishEvaluation(x.ev, x.id)
	wantCode(t, err, 400) // answers still pending

	// First answer: 2 of 5. Total 3 of 11, still open.
	score, err := c.SaveMarks(x.ev, x.id, x.texts[0], 2, "  Needs more depth  ")
	noErr(t, err)
	if score.TotalMarks != 3 || score.EvaluationStatus != models.EvalPending || score.ResultStatus != models.ResultNA {
		t.Fatalf("after one mark: %+v", score)
	}
	if got := sub(t, c, x.id); got.EvaluatedAt != nil {
		t.Fatalf("evaluated at %v with marks to give", got.EvaluatedAt)
	}
	clock.Advance(time.Hour)
	finished := clock.Now()
	// Zero is a mark.
	score, err = c.SaveMarks(x.ev, x.id, x.texts[1], 0, "")
	noErr(t, err)
	if score.TotalMarks != 3 || score.EvaluationStatus != models.EvalFinished || score.ResultStatus != models.ResultFailed {
		t.Fatalf("after all marks: %+v", score)
	}
	// Finishing stamps the paper; revising a mark later does not move it.
	if got := sub(t, c, x.id); got.EvaluatedAt == nil || !got.EvaluatedAt.Equal(finished) {
		t.Fatalf("evaluated at %v, want %v", got.EvaluatedAt, finished)
	}
	clock.Advance(time.Hour)
	// A mark can be revised: 4.5 brings the total to 7.5, a pass.
	score, err = c.SaveMarks(x.ev, x.id, x.texts[1], 4.5, "Better on re-reading")
	noErr(t, err)
	if score.TotalMarks != 7.5 || score.ResultStatus != models.ResultPassed || score.EvaluationStatus != models.EvalFinished {
		t.Fatalf("after revising: %+v", score)
	}
	got = sub(t, c, x.id)
	if got.TotalMarks != 7.5 || got.ResultStatus != models.ResultPassed || got.EvaluationStatus != models.EvalFinished ||
		got.EvaluatedAt == nil || !got.EvaluatedAt.Equal(finished) {
		t.Fatalf("stored score: %+v", got)
	}
	answers, err = c.EvaluationAnswers(x.ev, x.id)
	noErr(t, err)
	for _, a := range answers {
		if a.QuestionID == x.texts[0] && (a.Mark != 2 || a.EvaluatorResponse != "Needs more depth" || a.EvaluationStatus != models.AnswerDone) {
			t.Fatalf("marked answer: %+v", a)
		}
	}
	score, err = c.FinishEvaluation(x.ev, x.id)
	noErr(t, err)
	if score.EvaluationStatus != models.EvalFinished || score.TotalMarks != 7.5 {
		t.Fatalf("finish: %+v", score)
	}

	// Done: off the evaluator's list, and the candidate sees the score.
	pending, err = c.EvaluatorPending(x.ev)
	noErr(t, err)
	if len(pending) != 0 {
		t.Fatalf("pending after finishing: %+v", pending)
	}
	v, err := c.Result(x.cand, x.id)
	noErr(t, err)
	if v.Type != core.ResultScorecard || v.Submission.TotalMarks != 7.5 {
		t.Fatalf("result after evaluation: %+v", v)
	}
}

func TestEvaluationAccess(t *testing.T) {
	x := newEssay(t)
	c := x.c
	x.sit(t)
	outsider := mkUser(t, c, "other-ev@example.com", models.RoleEvaluator)
	proctor := mkUser(t, c, "proctor@example.com", models.RoleProctor)

	for name, u := range map[string]*models.User{"another evaluator": outsider, "a proctor": proctor, "the candidate": x.cand, "nobody": nil} {
		_, err := c.EvaluationAnswers(u, x.id)
		if core.ErrCode(err) != 403 {
			t.Errorf("%s reads the answers: %v", name, err)
		}
		_, err = c.SaveMarks(u, x.id, x.texts[0], 5, "")
		if core.ErrCode(err) != 403 {
			t.Errorf("%s saves marks: %v", name, err)
		}
		_, err = c.FinishEvaluation(u, x.id)
		if core.ErrCode(err) != 403 {
			t.Errorf("%s finishes the evaluation: %v", name, err)
		}
	}
	if got := sub(t, c, x.id); got.TotalMarks != 1 {
		t.Fatalf("marks changed by someone unassigned: %+v", got)
	}
	if p, _ := c.EvaluatorPending(outsider); len(p) != 0 {
		t.Fatalf("another evaluator's list: %+v", p)
	}
	_, err := c.EvaluationAnswers(x.ev, "nope")
	wantCode(t, err, 404)

	// Staff can step in.
	_, err = c.SaveMarks(boss(t, c), x.id, x.texts[0], 5, "")
	noErr(t, err)

	// A candidate who is also the evaluator of the schedule cannot mark
	// their own paper.
	_, err = c.AddCandidates(staff, x.s.ID, []string{"ev@example.com"}, "")
	noErr(t, err)
	own := sub0(t, c, x.s.ID, "ev@example.com")
	_, err = tdb.DB.Exec(`UPDATE submissions SET status = 'Submitted', exam_submitted_time = NOW(), evaluation_status = 'Pending' WHERE id = $1`, own)
	noErr(t, err)
	_, err = c.EvaluationAnswers(x.ev, own)
	wantCode(t, err, 403)
	if p, _ := c.EvaluatorPending(x.ev); len(p) != 1 || p[0].SubmissionID != x.id {
		t.Fatalf("evaluator's own paper is on their list: %+v", p)
	}

	// The evaluation window: three days unless the exam says otherwise.
	clock.Advance(2 * 24 * time.Hour)
	if p, _ := c.EvaluatorPending(x.ev); len(p) == 0 {
		t.Fatal("paper left the list inside the evaluation window")
	}
	clock.Advance(2 * 24 * time.Hour)
	if p, _ := c.EvaluatorPending(x.ev); len(p) != 0 {
		t.Fatalf("paper listed after the evaluation window: %+v", p)
	}
}
