package core

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/lebmatter/invigil/models"
)

// maxFeedbackLen bounds the note an evaluator can leave on an answer.
const maxFeedbackLen = 4000

// EvalItem is a submitted paper waiting for an evaluator. The candidate is
// not named: papers are marked blind.
type EvalItem struct {
	SubmissionID      string          `db:"submission_id" json:"submission_id"`
	ExamID            string          `db:"exam_id" json:"name"`
	Title             string          `db:"title" json:"title"`
	CandidateName     string          `db:"-" json:"candidate_name"`
	Status            string          `db:"status" json:"status"`
	EvaluationStatus  string          `db:"evaluation_status" json:"evaluation_status"`
	ScheduleID        string          `db:"schedule_id" json:"exam_schedule"`
	Badge             string          `db:"badge" json:"-"`
	ExamSubmittedTime models.DateTime `db:"exam_submitted_time" json:"exam_submitted_time"`
}

// EvaluatorPending lists the papers assigned to the evaluator that still
// need marking.
func (c *Core) EvaluatorPending(u *models.User) ([]EvalItem, error) {
	out := []EvalItem{}
	if err := c.q.QueryEvaluatorPending.Select(&out, u.ID, c.now()); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].CandidateName = fmt.Sprintf("Candidate %d", i+1)
	}
	return out, nil
}

// EvaluatorCards are the evaluator's dashboard cards: one per schedule
// with papers waiting.
func (c *Core) EvaluatorCards(u *models.User) ([]DashCard, error) {
	items, err := c.EvaluatorPending(u)
	if err != nil {
		return nil, err
	}
	cards := []DashCard{}
	at := map[string]int{}
	counts := []int{}
	for _, it := range items {
		i, ok := at[it.ScheduleID]
		if !ok {
			badge := it.Badge
			if badge == "" {
				badge = "Exam"
			}
			cards = append(cards, DashCard{
				Kind: "evaluate", BadgeLabel: badge, RoleLabel: "Evaluation", RoleClass: "badge-evaluate", Title: it.Title,
				StartDisplay: "Ready now", ActionLink: "/evaluate", ActionText: "Open Evaluator",
			})
			counts = append(counts, 0)
			i = len(cards) - 1
			at[it.ScheduleID] = i
		}
		counts[i]++
	}
	for i := range cards {
		cards[i].Description = plural(counts[i], "submission") + " pending evaluation."
	}
	return cards, nil
}

// EvalAnswer is one answer of a paper as the evaluator sees it.
type EvalAnswer struct {
	ID                int64   `db:"id" json:"name"`
	SeqNo             int     `db:"seq_no" json:"seq_no"`
	QuestionID        string  `db:"question_id" json:"exam_question"`
	Question          string  `db:"question" json:"question"`
	QuestionType      string  `db:"question_type" json:"question_type"`
	MaxMarks          int     `db:"max_marks" json:"max_marks"`
	Answer            string  `db:"answer" json:"answer"`
	IsCorrect         bool    `db:"is_correct" json:"is_correct"`
	EvaluationStatus  string  `db:"evaluation_status" json:"evaluation_status"`
	EvaluatorResponse string  `db:"evaluator_response" json:"evaluator_response"`
	Mark              float64 `db:"mark" json:"mark"`
}

// evaluable loads a submitted paper for its assigned evaluator or staff.
func (c *Core) evaluable(u *models.User, id string) (*models.Submission, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	assigned := u != nil && sub.AssignedEvaluatorID != nil && *sub.AssignedEvaluatorID == u.ID
	// Nobody marks their own paper, whatever their role.
	if u == nil || u.ID == sub.CandidateID || !assigned && !c.staffOfSubmission(u, sub) {
		return nil, Forbidden("You are not assigned to evaluate this submission")
	}
	if sub.Status != models.SubSubmitted {
		return nil, Invalid("This exam has not been submitted.")
	}
	return sub, nil
}

// EvaluationAnswers returns a submitted paper's answers for marking.
func (c *Core) EvaluationAnswers(u *models.User, id string) ([]EvalAnswer, error) {
	sub, err := c.evaluable(u, id)
	if err != nil {
		return nil, err
	}
	out := []EvalAnswer{}
	err = c.q.QueryEvaluationAnswers.Select(&out, sub.ID)
	return out, err
}

// rescore recomputes a submitted paper's total and result from its
// answers. When nothing is left to mark the evaluation is finished.
func (c *Core) rescore(sub *models.Submission) (Score, error) {
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return Score{}, err
	}
	var answers []models.Answer
	if err := c.q.QueryAnswers.Select(&answers, sub.ID); err != nil {
		return Score{}, err
	}
	score := ScoreAnswers(exam, answers)
	if score.EvaluationStatus == models.EvalNA {
		score.EvaluationStatus = models.EvalFinished
	}
	_, err = c.q.SetSubmissionScore.Exec(sub.ID, score.TotalMarks, score.EvaluationStatus, score.ResultStatus, c.now())
	return score, err
}

// SaveMarks records the evaluator's mark and feedback for one answer and
// brings the paper's total and result up to date.
func (c *Core) SaveMarks(u *models.User, id, questionID string, marks float64, feedback string) (Score, error) {
	sub, err := c.evaluable(u, id)
	if err != nil {
		return Score{}, err
	}
	feedback = strings.TrimSpace(feedback)
	if utf8.RuneCountInString(feedback) > maxFeedbackLen {
		return Score{}, Invalid("Feedback is too long")
	}
	answers := []EvalAnswer{}
	if err := c.q.QueryEvaluationAnswers.Select(&answers, sub.ID); err != nil {
		return Score{}, err
	}
	var ans *EvalAnswer
	for i := range answers {
		if answers[i].QuestionID == questionID {
			ans = &answers[i]
		}
	}
	if ans == nil {
		return Score{}, Invalid("Invalid question requested.")
	}
	// Choices are graded by the system and a blank answer earns nothing;
	// an evaluator marks only what was written.
	if ans.EvaluationStatus != models.AnswerPending && ans.EvaluationStatus != models.AnswerDone {
		return Score{}, Invalid("This answer is not open for evaluation.")
	}
	// NaN fails both comparisons' complement, so it is refused too.
	if !(marks >= 0 && marks <= float64(ans.MaxMarks)) {
		return Score{}, Invalid("Marks must be between 0 and %d for this question", ans.MaxMarks)
	}
	if _, err := c.q.SetAnswerMark.Exec(ans.ID, marks, feedback, u.ID); err != nil {
		return Score{}, err
	}
	return c.rescore(sub)
}

// FinishEvaluation closes the evaluation of a paper once every answer
// that needed marking has been marked.
func (c *Core) FinishEvaluation(u *models.User, id string) (Score, error) {
	sub, err := c.evaluable(u, id)
	if err != nil {
		return Score{}, err
	}
	answers := []EvalAnswer{}
	if err := c.q.QueryEvaluationAnswers.Select(&answers, sub.ID); err != nil {
		return Score{}, err
	}
	for _, a := range answers {
		if a.EvaluationStatus == models.AnswerPending {
			return Score{}, Invalid("All questions must be evaluated before finishing the evaluation")
		}
	}
	return c.rescore(sub)
}
