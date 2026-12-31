package core

import (
	"github.com/jmoiron/sqlx"

	"github.com/lebmatter/invigil/models"
)

// A candidate's paper.
//
// An exam holds its questions (exam_questions). Each candidate gets all of
// them, or, with randomize_questions on and question_subset set, that many
// of them: the same number from each category for everyone, drawn at
// random for each candidate. Every question of such an exam carries the same
// mark, so every paper is worth the same and the exam's total_marks, pass
// mark and percentages hold for all of them.

// paperTotals settles the exam's subset against the questions it holds and
// sets TotalQuestions and TotalMarks to those of one paper. strict refuses
// a subset that does not fit; otherwise it falls back to all the questions.
func paperTotals(e *models.Exam, pool []models.ExamQuestion, strict bool) error {
	if !e.RandomizeQuestions {
		e.QuestionSubset = 0
	}
	if strict && e.QuestionSubset > len(pool) {
		return Invalid("Each candidate can get at most %d questions: the exam holds %d", len(pool), len(pool))
	}
	if e.QuestionSubset >= len(pool) {
		e.QuestionSubset = 0
	}
	if e.QuestionSubset > 0 && !sameMark(pool) {
		if strict {
			return Invalid("Every question of the exam must carry the same mark for each candidate to get only some of them")
		}
		e.QuestionSubset = 0
	}
	e.AddedQuestions = len(pool)
	e.TotalQuestions, e.TotalMarks = len(pool), 0
	for _, q := range pool {
		e.TotalMarks += q.Mark
	}
	if e.QuestionSubset > 0 {
		e.TotalQuestions, e.TotalMarks = e.QuestionSubset, e.QuestionSubset*pool[0].Mark
	}
	return nil
}

func sameMark(pool []models.ExamQuestion) bool {
	for _, q := range pool {
		if q.Mark != pool[0].Mark {
			return false
		}
	}
	return true
}

// settleTotals brings the stored totals of an exam up to date with the
// questions it holds now, inside tx.
func (c *Core) settleTotals(tx *sqlx.Tx, e *models.Exam, strict bool) error {
	pool := []models.ExamQuestion{}
	if err := tx.Stmtx(c.q.GetExamQuestions).Select(&pool, e.ID); err != nil {
		return err
	}
	if err := paperTotals(e, pool, strict); err != nil {
		return err
	}
	_, err := tx.Stmtx(c.q.SetExamTotals).Exec(e.ID, e.TotalQuestions, e.TotalMarks, e.QuestionSubset, c.now())
	return err
}

// categoryQuotas shares n questions among the categories of the pool in
// proportion to their size: the whole part first, then one more to the
// categories with the largest remainders, the earlier one on a tie. It
// depends only on the pool, so every candidate gets the same shares.
func categoryQuotas(pool []models.ExamQuestion, n int) (order []string, quota map[string]int) {
	size := map[string]int{}
	for _, q := range pool {
		if size[q.CategoryID] == 0 {
			order = append(order, q.CategoryID)
		}
		size[q.CategoryID]++
	}
	total := len(pool)
	quota = map[string]int{}
	left := n
	for _, cat := range order {
		quota[cat] = n * size[cat] / total
		left -= quota[cat]
	}
	for ; left > 0; left-- {
		best, bestRem := "", -1
		for _, cat := range order {
			if rem := n * size[cat] % total; rem > bestRem && quota[cat] < size[cat] && quota[cat] == n*size[cat]/total {
				best, bestRem = cat, rem
			}
		}
		quota[best]++
	}
	return order, quota
}

// drawPaper picks a candidate's questions, in the order they get them.
// Each question of the pool appears at most once.
func drawPaper(e *models.Exam, pool []models.ExamQuestion) []string {
	if e.QuestionSubset <= 0 || e.QuestionSubset >= len(pool) {
		ids := make([]string, len(pool))
		for i, q := range pool {
			ids[i] = q.QuestionID
		}
		if e.RandomizeQuestions {
			return sample(ids, len(ids))
		}
		return ids
	}
	order, quota := categoryQuotas(pool, e.QuestionSubset)
	byCat := map[string][]string{}
	for _, q := range pool {
		byCat[q.CategoryID] = append(byCat[q.CategoryID], q.QuestionID)
	}
	ids := make([]string, 0, e.QuestionSubset)
	for _, cat := range order {
		ids = append(ids, sample(byCat[cat], quota[cat])...)
	}
	return sample(ids, len(ids))
}
