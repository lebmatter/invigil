package core

import (
	"strconv"

	"github.com/jmoiron/sqlx"

	"github.com/lebmatter/invigil/models"
)

// ScheduleResultRows returns the candidates of a schedule and their results
// as rows for a CSV download, header first. It is the partner's export:
// candidates and results, nothing about proctoring.
func (c *Core) ScheduleResultRows(sc Scope, schedule string) (out [][]string, err error) {
	defer func() { c.accessed(err, "schedule", "export_results", schedule) }()
	cands, err := c.ScheduleCandidates(sc, schedule)
	if err != nil {
		return nil, err
	}
	rows := [][]string{{"Candidate", "Email", "Status", "Result", "Marks", "Out of", "Certificate"}}
	for _, cd := range cands {
		marks, cert := "", ""
		if cd.Status == models.SubSubmitted || cd.Status == models.SubTerminated {
			marks = strconv.FormatFloat(cd.TotalMarks, 'f', -1, 64)
		}
		if cd.IssuedCertificate != nil {
			cert = *cd.IssuedCertificate
		}
		rows = append(rows, []string{csvCell(cd.CandidateName), csvCell(cd.Candidate), cd.Status, cd.ResultStatus,
			marks, strconv.Itoa(cd.ExamTotalMarks), cert})
	}
	return rows, nil
}

// Hand-picking an exam's questions.
//
// An exam's questions are normally drawn from its category table when it is
// saved. Where an exam says its partner manages the questions, the partner
// may instead add and remove them one by one (the studio's Questions dialog). Staff
// may do the same for any exam.

// poolExam returns an exam whose question set the caller may edit.
func (c *Core) poolExam(sc Scope, id string) (*models.Exam, error) {
	e, err := c.GetExam(sc, id)
	if err != nil {
		return nil, err
	}
	if !sc.Staff() && !e.PartnerManagesQuestions {
		return nil, Forbidden("Question management for this exam is handled by the exam administrator.")
	}
	return e, nil
}

// poolType is the question type an exam's set is limited to ("" = any).
func poolType(e *models.Exam) string {
	if e.QuestionType == models.TypeMixed {
		return ""
	}
	return e.QuestionType
}

func plainQuestions(qs []models.ExamQuestion) []models.ExamQuestion {
	for i := range qs {
		// Listed as plain text; the bank holds rich text.
		qs[i].Question = shortText(qs[i].Question, 200)
	}
	return qs
}

// ExamPool returns an exam and its question set, for editing.
func (c *Core) ExamPool(sc Scope, id string) (*models.Exam, []models.ExamQuestion, error) {
	e, err := c.poolExam(sc, id)
	if err != nil {
		return nil, nil, err
	}
	qs := []models.ExamQuestion{}
	if err := c.q.GetExamQuestions.Select(&qs, e.ID); err != nil {
		return nil, nil, err
	}
	return e, plainQuestions(qs), nil
}

// ExamPoolOptions lists the questions of a category that could be added to
// the exam: those of a fitting type that are not in it yet. The category
// must be one the caller may use.
func (c *Core) ExamPoolOptions(sc Scope, id, category string) ([]models.ExamQuestion, error) {
	e, err := c.poolExam(sc, id)
	if err != nil {
		return nil, err
	}
	if _, err := c.ViewCategory(sc, category); err != nil {
		return nil, err
	}
	qs := []models.ExamQuestion{}
	if err := c.q.QueryExamQuestionOptions.Select(&qs, e.ID, category, poolType(e)); err != nil {
		return nil, err
	}
	return plainQuestions(qs), nil
}

// changePool makes one change to an exam's question set and brings the
// exam's totals back in line. change reports whether it changed a row;
// when it did not, missed is returned. The result is the size of the set.
// The set is left alone while candidates are sitting the exam.
func (c *Core) changePool(e *models.Exam, stmt *sqlx.Stmt, question string, missed error) (int, error) {
	var busy bool
	if err := c.q.ExamHasOpenPapers.Get(&busy, e.ID); err != nil {
		return 0, err
	}
	if busy {
		return 0, Conflict("Candidates are taking this exam right now. Try again when they have finished.")
	}
	tx, err := c.db.Beginx()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.Stmtx(stmt).Exec(e.ID, question)
	if err != nil {
		return 0, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return 0, missed
	}
	// A question of another mark cannot join an exam that gives each
	// candidate only some of its questions.
	subset := e.QuestionSubset
	if err := c.settleTotals(tx, e, false); err != nil {
		return 0, err
	}
	if subset > 0 && e.QuestionSubset == 0 && e.AddedQuestions > subset {
		return 0, Invalid("Each candidate gets %d of this exam's questions, so every question must carry the same mark", subset)
	}
	return e.AddedQuestions, tx.Commit()
}

// AddExamQuestion adds a question to an exam's set and returns the size of
// the set. The question must be in a category the caller may use and of a
// type the exam takes.
func (c *Core) AddExamQuestion(sc Scope, id, question string) (int, error) {
	e, err := c.poolExam(sc, id)
	if err != nil {
		return 0, err
	}
	q, err := c.ViewQuestion(sc, question)
	if err != nil {
		return 0, err
	}
	if t := poolType(e); t != "" && q.Type != t {
		return 0, Invalid("This exam only takes %s questions", t)
	}
	t := c.track("exam", "add_question_to_exam", e.ID)
	t.set("question", q.ID)
	n, err := c.changePool(e, c.q.AddExamQuestion, q.ID, Conflict("Question already added to this exam."))
	t.done(err)
	return n, err
}

// RemoveExamQuestion takes a question out of an exam's set and returns the
// size of the set.
func (c *Core) RemoveExamQuestion(sc Scope, id, question string) (int, error) {
	e, err := c.poolExam(sc, id)
	if err != nil {
		return 0, err
	}
	t := c.track("exam", "remove_question_from_exam", e.ID)
	t.set("question", question)
	n, err := c.changePool(e, c.q.DeleteExamQuestion, question, NotFound("Question"))
	t.done(err)
	return n, err
}
