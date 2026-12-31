package core_test

import (
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestAnswerReview(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Reviewed", func(in *core.ExamInput) {
		in.ShowResult, in.AllowAnswerReview = sp(models.ShowAfterSubmission), fb(true)
	})
	if !e.AllowAnswerReview {
		t.Fatal("allow_answer_review was not saved")
	}
	s := mkSchedule(t, c, "sched", e.ID, 1)
	if s.AnswerReview != models.ReviewExamSetting {
		t.Fatalf("a new schedule follows its exam: %q", s.AnswerReview)
	}
	other := mkUser(t, c, "other@example.com")
	clock.Advance(61 * time.Minute)

	// One right (sit), one wrong.
	u, id := sit(t, c, s.ID, "a@example.com")
	q2, err := c.PaperQuestion(u, id, 2)
	noErr(t, err)
	_, err = c.SubmitAnswer(u, id, q2.Name, 2, "2", false)
	noErr(t, err)
	// Another who answers nothing.
	blank, blankID := enrol(t, c, s.ID, "blank@example.com")
	_, err = c.StartExam(blank, blankID)
	noErr(t, err)

	// Not while the exam is on: there is no score yet.
	_, err = c.AnswerReview(u, id)
	wantMsg(t, err, 403, "once your score is shown")
	if v, err := c.Result(u, id); err != nil || v.AnswerReview {
		t.Fatalf("result in progress offers the review: %+v %v", v, err)
	}

	for _, st := range []struct {
		u  *models.User
		id string
	}{{u, id}, {blank, blankID}} {
		_, err := c.EndExam(st.u, st.id)
		noErr(t, err)
	}
	v, err := c.Result(u, id)
	noErr(t, err)
	if v.Type != core.ResultScorecard || !v.AnswerReview {
		t.Fatalf("scorecard does not offer the review: %+v", v)
	}

	r, err := c.AnswerReview(u, id)
	noErr(t, err)
	if r.ExamTitle != "Reviewed" || r.Score != 1 || r.ExamTotalMarks != 2 || r.ResultStatus != models.ResultPassed ||
		len(r.Questions) != 2 || r.Right != 1 || r.Wrong != 1 || r.Skipped != 0 || r.CompletedAt == nil {
		t.Fatalf("review: %+v", r)
	}
	right, wrong := r.Questions[0], r.Questions[1]
	if right.SeqNo != 1 || right.State != core.ReviewRight || right.Mark != 1 || right.MaxMark != 1 || right.Summary == "" ||
		len(right.Options) != 2 || !right.Options[0].Correct || !right.Options[0].Picked || right.Options[1].Picked ||
		right.Options[0].Letter != "A" || right.Options[0].Text != "right" {
		t.Fatalf("right answer: %+v", right)
	}
	if wrong.SeqNo != 2 || wrong.State != core.ReviewWrong || wrong.Mark != 0 ||
		!wrong.Options[0].Correct || wrong.Options[0].Picked || wrong.Options[1].Correct || !wrong.Options[1].Picked {
		t.Fatalf("wrong answer: %+v", wrong)
	}
	r, err = c.AnswerReview(blank, blankID)
	noErr(t, err)
	if r.Skipped != 2 || r.Right != 0 || r.Questions[0].State != core.ReviewSkipped {
		t.Fatalf("blank paper: %+v", r)
	}

	// The candidate's own paper, and staff; nobody else's.
	_, err = c.AnswerReview(boss(t, c), id)
	noErr(t, err)
	_, err = c.AnswerReview(other, id)
	wantCode(t, err, 403)
	_, err = c.AnswerReview(nil, id)
	wantCode(t, err, 403)
	_, err = c.AnswerReview(u, "nope")
	wantCode(t, err, 404)

	// A schedule can turn it off for its candidates...
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, AnswerReview: sp(models.ReviewDoNotAllow)})
	noErr(t, err)
	_, err = c.AnswerReview(u, id)
	wantMsg(t, err, 403, "does not let candidates")
	if v, _ := c.Result(u, id); v.AnswerReview {
		t.Fatal("result offers a review the schedule turned off")
	}
	// ...or on, where the exam has it off.
	_, err = c.SaveExam(staff, e.ID, core.ExamInput{AllowAnswerReview: fb(false)})
	noErr(t, err)
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, AnswerReview: sp(models.ReviewAllow)})
	noErr(t, err)
	_, err = c.AnswerReview(u, id)
	noErr(t, err)
	// Back to the exam's setting, which is off.
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, AnswerReview: sp(models.ReviewExamSetting)})
	noErr(t, err)
	_, err = c.AnswerReview(u, id)
	wantCode(t, err, 403)
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, AnswerReview: sp("Sometimes")})
	wantCode(t, err, 400)

	// A schedule that allows it still waits for the score to be shown.
	never := paper(t, c, "Never shown", func(in *core.ExamInput) {
		in.ShowResult, in.AllowAnswerReview = sp(models.ShowNever), fb(true)
	})
	if never.AllowAnswerReview {
		t.Fatal("an exam that never shows the score allows the review")
	}
	ns, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "never sched", Exam: never.ID,
		StartDateTime: sp(at(-0.5)), AnswerReview: sp(models.ReviewAllow)})
	noErr(t, err)
	nu, nid := sit(t, c, ns.ID, "n@example.com")
	_, err = c.EndExam(nu, nid)
	noErr(t, err)
	_, err = c.AnswerReview(nu, nid)
	wantMsg(t, err, 403, "once your score is shown")
}
