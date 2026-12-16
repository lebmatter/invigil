package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

func TestExamPool(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")

	// Acme's own bank: three choice questions (1 mark), one of 3 marks and
	// one written question.
	bank := mkCategory(t, c, acme, "Acme Bank")
	fill(t, c, acme, bank.ID, 3, 1)
	big, err := c.CreateQuestion(acme, choiceQ(bank.ID, "<p>The <b>big</b> one</p>", 3))
	noErr(t, err)
	essay, err := c.CreateQuestion(acme, inputQ(bank.ID, "Explain", 1))
	noErr(t, err)
	// Someone else's bank.
	other := mkCategory(t, c, beta, "Beta Bank")
	fill(t, c, beta, other.ID, 1, 1)
	var foreign string
	noErr(t, tdb.DB.Get(&foreign, `SELECT id FROM questions WHERE category_id = $1`, other.ID))

	in := examIn("Acme Exam", row(bank.ID, 2, 1))
	in.Partner, in.PartnerManagesQuestions = sp("Acme"), fb(true)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	locked := examIn("Locked Exam", row(bank.ID, 2, 1))
	locked.Partner = sp("Acme")
	le, err := c.SaveExam(staff, "", locked)
	noErr(t, err)

	exam, qs, err := c.ExamPool(acme, e.ID)
	noErr(t, err)
	if exam.ID != e.ID || len(qs) != 2 || exam.TotalMarks != 2 {
		t.Fatalf("pool: %+v %+v", exam, qs)
	}
	// Not theirs, or not theirs to manage.
	_, _, err = c.ExamPool(beta, e.ID)
	wantCode(t, err, 403)
	_, _, err = c.ExamPool(acme, le.ID)
	wantCode(t, err, 403)
	_, err = c.ExamPoolOptions(acme, le.ID, bank.ID)
	wantCode(t, err, 403)
	_, err = c.AddExamQuestion(acme, le.ID, big.ID)
	wantCode(t, err, 403)
	_, err = c.RemoveExamQuestion(acme, le.ID, qs[0].QuestionID)
	wantCode(t, err, 403)
	_, err = c.AddExamQuestion(beta, e.ID, foreign)
	wantCode(t, err, 403)
	// Staff may edit any exam's set.
	_, _, err = c.ExamPool(staff, le.ID)
	noErr(t, err)
	_, _, err = c.ExamPool(acme, "nope")
	wantCode(t, err, 404)

	// What can be added: the bank's choice questions not yet in the exam,
	// as plain text. The written question does not fit a choices exam.
	opts, err := c.ExamPoolOptions(acme, e.ID, bank.ID)
	noErr(t, err)
	if len(opts) != 2 {
		t.Fatalf("options: %+v", opts)
	}
	for _, o := range opts {
		if o.QuestionID == essay.ID || o.QuestionID == qs[0].QuestionID || strings.Contains(o.Question, "<") {
			t.Fatalf("option: %+v", o)
		}
	}
	// Another partner's bank is not on offer.
	_, err = c.ExamPoolOptions(acme, e.ID, other.ID)
	wantCode(t, err, 403)
	_, err = c.AddExamQuestion(acme, e.ID, foreign)
	wantCode(t, err, 403)
	_, err = c.AddExamQuestion(acme, e.ID, essay.ID)
	wantCode(t, err, 400)
	_, err = c.AddExamQuestion(acme, e.ID, "nope")
	wantCode(t, err, 404)

	n, err := c.AddExamQuestion(acme, e.ID, big.ID)
	noErr(t, err)
	got, err := c.GetExam(staff, e.ID)
	noErr(t, err)
	if n != 3 || got.TotalQuestions != 3 || got.TotalMarks != 5 {
		t.Fatalf("after adding: %d %+v", n, got)
	}
	_, err = c.AddExamQuestion(acme, e.ID, big.ID)
	wantCode(t, err, 409)

	n, err = c.RemoveExamQuestion(acme, e.ID, qs[0].QuestionID)
	noErr(t, err)
	got, err = c.GetExam(staff, e.ID)
	noErr(t, err)
	if n != 2 || got.TotalQuestions != 2 || got.TotalMarks != 4 {
		t.Fatalf("after removing: %d %+v", n, got)
	}
	_, err = c.RemoveExamQuestion(acme, e.ID, qs[0].QuestionID)
	wantCode(t, err, 404)

	// Saving the exam again with the same table keeps the hand-picked set.
	_, err = c.SaveExam(staff, e.ID, examIn("Acme Exam", row(bank.ID, 2, 1)))
	noErr(t, err)
	_, after, err := c.ExamPool(acme, e.ID)
	noErr(t, err)
	if len(after) != 2 || (after[0].QuestionID != big.ID && after[1].QuestionID != big.ID) {
		t.Fatalf("set after a save: %+v", after)
	}

	// While someone is sitting the exam the set is frozen.
	s := mkSchedule(t, c, "acme sitting", e.ID, 1)
	clock.Advance(61 * time.Minute)
	sit(t, c, s.ID, "cand@example.com")
	_, err = c.AddExamQuestion(acme, e.ID, qs[0].QuestionID)
	wantCode(t, err, 409)
	_, err = c.RemoveExamQuestion(acme, e.ID, big.ID)
	wantCode(t, err, 409)
	if st := statuses(t, c, s.ID); st["cand@example.com"] != models.SubStarted {
		t.Fatalf("the sitting: %v", st)
	}
}
