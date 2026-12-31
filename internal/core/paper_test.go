package core_test

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

// paperQuestions lists the questions of a candidate's paper by category.
func paperQuestions(t *testing.T, sub string) (ids []string, perCat map[string]int) {
	t.Helper()
	rows := []struct {
		ID  string `db:"question_id"`
		Cat string `db:"category_id"`
	}{}
	noErr(t, tdb.DB.Select(&rows, `SELECT a.question_id, q.category_id FROM answers a
		JOIN questions q ON q.id = a.question_id WHERE a.submission_id = $1 ORDER BY a.seq_no`, sub))
	perCat = map[string]int{}
	for _, r := range rows {
		ids = append(ids, r.ID)
		perCat[r.Cat]++
	}
	return ids, perCat
}

func TestQuestionSubset(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Alpha")
	mkCategory(t, c, staff, "Beta")
	fill(t, c, staff, "Alpha", 6, 2)
	fill(t, c, staff, "Beta", 4, 2)
	fill(t, c, staff, "Beta", 1, 3)

	in := examIn("Subset", row("Alpha", 6, 2), row("Beta", 4, 2))
	in.RandomizeQuestions, in.QuestionSubset = fb(true), fi(5)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	// One paper: 5 questions of 2 marks, out of the 10 the exam holds.
	if e.QuestionSubset != 5 || e.TotalQuestions != 5 || e.TotalMarks != 10 || e.AddedQuestions != 10 {
		t.Fatalf("saved: subset %d, %d questions, %d marks, %d added", e.QuestionSubset, e.TotalQuestions, e.TotalMarks, e.AddedQuestions)
	}

	// Refused: more than the exam holds, or questions of different marks.
	_, err = c.SaveExam(staff, e.ID, core.ExamInput{QuestionSubset: fi(11)})
	wantMsg(t, err, 400, "at most 10")
	mixed := examIn("Mixed", row("Alpha", 2, 2), row("Beta", 1, 3))
	mixed.RandomizeQuestions, mixed.QuestionSubset = fb(true), fi(2)
	_, err = c.SaveExam(staff, "", mixed)
	wantMsg(t, err, 400, "same mark")

	// Each candidate gets 5 different questions: 3 of Alpha, 2 of Beta.
	s := mkSchedule(t, c, "sched", e.ID, 1)
	subs := []string{}
	users := []string{}
	for i := 0; i < 12; i++ {
		email := fmt.Sprintf("c%d@example.com", i)
		_, id := enrol(t, c, s.ID, email)
		subs, users = append(subs, id), append(users, email)
	}
	clock.Advance(61 * time.Minute)
	seen := map[string]bool{}
	for i, id := range subs {
		u, err := c.GetUserByEmail(users[i])
		noErr(t, err)
		// Two tabs start at once: one paper all the same.
		var wg sync.WaitGroup
		errs := make([]error, 4)
		for k := range errs {
			wg.Add(1)
			go func() { defer wg.Done(); _, errs[k] = c.StartExam(u, id) }()
		}
		wg.Wait()
		for _, err := range errs {
			noErr(t, err)
		}
		ids, perCat := paperQuestions(t, id)
		have := map[string]bool{}
		for _, q := range ids {
			if have[q] {
				t.Fatalf("paper %s holds %s twice", id, q)
			}
			have[q], seen[q] = true, true
		}
		if len(ids) != 5 || perCat["Alpha"] != 3 || perCat["Beta"] != 2 {
			t.Fatalf("paper %s: %d questions, %v", id, len(ids), perCat)
		}
		o, err := c.ExamOverview(u, id)
		noErr(t, err)
		if o.TotalQuestions != 5 {
			t.Fatalf("overview: %+v", o)
		}
	}
	if len(seen) <= 5 {
		t.Fatalf("every candidate got the same questions: %v", seen)
	}

	// The database refuses a question twice in a paper.
	_, err = tdb.DB.Exec(`INSERT INTO answers (submission_id, question_id, seq_no)
		SELECT submission_id, question_id, 99 FROM answers WHERE submission_id = $1 LIMIT 1`, subs[0])
	if err == nil {
		t.Fatal("a question was added to a paper twice")
	}

	// A copy keeps the subset.
	dup, err := c.DuplicateExam(staff, e.ID)
	noErr(t, err)
	if dup.QuestionSubset != 5 || dup.TotalQuestions != 5 || dup.AddedQuestions != 10 {
		t.Fatalf("copy: %+v", dup)
	}

	// Turning randomize off gives everyone every question again.
	e, err = c.SaveExam(staff, e.ID, core.ExamInput{RandomizeQuestions: fb(false)})
	noErr(t, err)
	if e.QuestionSubset != 0 || e.TotalQuestions != 10 || e.TotalMarks != 20 {
		t.Fatalf("not randomized: %+v", e)
	}
}

// A partner's hand-picked set keeps the subset in step.
func TestQuestionSubsetPool(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	bank := mkCategory(t, c, acme, "Acme Bank")
	fill(t, c, acme, bank.ID, 4, 1)
	big, err := c.CreateQuestion(acme, choiceQ(bank.ID, "Big", 3))
	noErr(t, err)
	in := examIn("Acme Exam", row(bank.ID, 4, 1))
	in.Partner, in.PartnerManagesQuestions = sp("Acme"), fb(true)
	in.RandomizeQuestions, in.QuestionSubset = fb(true), fi(3)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)

	// A question of another mark cannot join.
	_, err = c.AddExamQuestion(acme, e.ID, big.ID)
	wantMsg(t, err, 400, "same mark")
	_, qs, err := c.ExamPool(acme, e.ID)
	noErr(t, err)
	if len(qs) != 4 {
		t.Fatalf("pool: %d", len(qs))
	}
	// Down to the subset: everyone gets every question.
	_, err = c.RemoveExamQuestion(acme, e.ID, qs[0].QuestionID)
	noErr(t, err)
	got, err := c.GetExam(staff, e.ID)
	noErr(t, err)
	if got.QuestionSubset != 0 || got.TotalQuestions != 3 || got.TotalMarks != 3 || got.AddedQuestions != 3 {
		t.Fatalf("after removing: %+v", got)
	}
	// Now another mark may join.
	_, err = c.AddExamQuestion(acme, e.ID, big.ID)
	noErr(t, err)
	got, err = c.GetExam(staff, e.ID)
	noErr(t, err)
	if got.TotalQuestions != 4 || got.TotalMarks != 6 {
		t.Fatalf("after adding: %+v", got)
	}
}
