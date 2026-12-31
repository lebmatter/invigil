package core

import (
	"fmt"
	"testing"

	"github.com/lebmatter/invigil/models"
)

func pool(sizes map[string]int, order ...string) []models.ExamQuestion {
	out := []models.ExamQuestion{}
	for _, cat := range order {
		for i := 0; i < sizes[cat]; i++ {
			out = append(out, models.ExamQuestion{QuestionID: fmt.Sprintf("%s-%d", cat, i), CategoryID: cat, Mark: 1})
		}
	}
	return out
}

func TestCategoryQuotas(t *testing.T) {
	for _, tc := range []struct {
		sizes map[string]int
		n     int
		want  map[string]int
	}{
		{map[string]int{"A": 60, "B": 40}, 50, map[string]int{"A": 30, "B": 20}},
		// 5 * 6/10 = 3, 5 * 4/10 = 2.
		{map[string]int{"A": 6, "B": 4}, 5, map[string]int{"A": 3, "B": 2}},
		// Remainders: A 7*5/12 = 2.9, B 7*4/12 = 2.3, C 7*3/12 = 1.75 -> 2, 2, 1, then A and C.
		{map[string]int{"A": 5, "B": 4, "C": 3}, 7, map[string]int{"A": 3, "B": 2, "C": 2}},
		// Equal remainders: the earlier category gets the extra one.
		{map[string]int{"A": 1, "B": 1, "C": 1}, 2, map[string]int{"A": 1, "B": 1, "C": 0}},
		{map[string]int{"A": 3}, 2, map[string]int{"A": 2}},
	} {
		order := []string{"A", "B", "C"}[:len(tc.sizes)]
		_, got := categoryQuotas(pool(tc.sizes, order...), tc.n)
		sum := 0
		for _, cat := range order {
			sum += got[cat]
			if got[cat] != tc.want[cat] || got[cat] > tc.sizes[cat] {
				t.Fatalf("%v of %d: got %v, want %v", tc.sizes, tc.n, got, tc.want)
			}
		}
		if sum != tc.n {
			t.Fatalf("%v of %d: %v adds up to %d", tc.sizes, tc.n, got, sum)
		}
	}
}

func TestDrawPaper(t *testing.T) {
	p := pool(map[string]int{"A": 60, "B": 40}, "A", "B")
	e := &models.Exam{RandomizeQuestions: true, QuestionSubset: 50}
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		ids := drawPaper(e, p)
		if len(ids) != 50 {
			t.Fatalf("drew %d", len(ids))
		}
		have, perCat := map[string]bool{}, map[string]int{}
		for _, id := range ids {
			if have[id] {
				t.Fatalf("drew %s twice: %v", id, ids)
			}
			have[id], seen[id] = true, true
			perCat[id[:1]]++
		}
		if perCat["A"] != 30 || perCat["B"] != 20 {
			t.Fatalf("per category: %v", perCat)
		}
	}
	// Over many papers every question turns up.
	if len(seen) != 100 {
		t.Fatalf("only %d of the questions were ever drawn", len(seen))
	}

	// Without a subset: every question, in order unless randomized.
	e = &models.Exam{QuestionSubset: 0}
	if ids := drawPaper(e, p); len(ids) != 100 || ids[0] != "A-0" || ids[99] != "B-39" {
		t.Fatalf("all in order: %v", ids)
	}
	e.RandomizeQuestions = true
	ids := drawPaper(e, p)
	have := map[string]bool{}
	for _, id := range ids {
		have[id] = true
	}
	if len(ids) != 100 || len(have) != 100 {
		t.Fatalf("all shuffled: %d drawn, %d distinct", len(ids), len(have))
	}
}

func TestPaperTotals(t *testing.T) {
	p := pool(map[string]int{"A": 6, "B": 4}, "A", "B")
	for i := range p {
		p[i].Mark = 2
	}
	e := &models.Exam{RandomizeQuestions: true, QuestionSubset: 5}
	if err := paperTotals(e, p, true); err != nil || e.TotalQuestions != 5 || e.TotalMarks != 10 || e.AddedQuestions != 10 {
		t.Fatalf("subset: %v %+v", err, e)
	}
	// All of them, or more than there are without strict: every question.
	for _, n := range []int{10, 11} {
		e = &models.Exam{RandomizeQuestions: true, QuestionSubset: n}
		if err := paperTotals(e, p, false); err != nil || e.QuestionSubset != 0 || e.TotalQuestions != 10 || e.TotalMarks != 20 {
			t.Fatalf("subset %d: %v %+v", n, err, e)
		}
	}
	e = &models.Exam{RandomizeQuestions: true, QuestionSubset: 11}
	if err := paperTotals(e, p, true); ErrCode(err) != 400 {
		t.Fatalf("too many: %v", err)
	}
	// Order kept: no subset.
	e = &models.Exam{QuestionSubset: 5}
	if err := paperTotals(e, p, true); err != nil || e.QuestionSubset != 0 || e.TotalQuestions != 10 {
		t.Fatalf("not randomized: %v %+v", err, e)
	}
	// Marks differ: refused, or all of them.
	p[0].Mark = 1
	e = &models.Exam{RandomizeQuestions: true, QuestionSubset: 5}
	if err := paperTotals(e, p, true); ErrCode(err) != 400 {
		t.Fatalf("mixed marks: %v", err)
	}
	if err := paperTotals(e, p, false); err != nil || e.QuestionSubset != 0 || e.TotalMarks != 19 {
		t.Fatalf("mixed marks, not strict: %v %+v", err, e)
	}
}
