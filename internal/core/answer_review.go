package core

import (
	"html/template"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// How an answer came out, in the answer review.
const (
	ReviewRight   = "right"
	ReviewWrong   = "wrong"
	ReviewPartial = "partial"
	ReviewSkipped = "skip"
)

// ReviewOption is one option of a Choices question in the answer review.
type ReviewOption struct {
	Letter string
	// Text and Explanation are HTML, sanitised when the question was saved.
	Text        template.HTML
	Image       string
	Explanation template.HTML
	Correct     bool
	Picked      bool
}

// ReviewQuestion is one question of a candidate's paper, as they got it,
// with their answer and its mark.
type ReviewQuestion struct {
	SeqNo int
	// Question is HTML, sanitised when the question was saved; Summary is
	// its text, for the list.
	Question template.HTML
	Summary  string
	Image    string
	Type     string
	Multiple bool
	MaxMark  int
	Mark     float64
	State    string
	Options  []ReviewOption
	// Answer and Feedback are what the candidate wrote and what the
	// evaluator said, for a written question: plain text.
	Answer   string
	Feedback string
}

// ReviewView is the answer review page: a candidate's paper once their
// score is shown, each question with their answer and the correct one.
type ReviewView struct {
	SubmissionID   string
	ExamTitle      string
	CompletedAt    *time.Time
	Score          float64
	ExamTotalMarks int
	ResultStatus   string
	Questions      []ReviewQuestion
	Right          int
	Wrong          int
	Partial        int
	Skipped        int
}

// reviewRow is an answer with its question (query-review-answers).
type reviewRow struct {
	SeqNo             int     `db:"seq_no"`
	Answer            string  `db:"answer"`
	IsCorrect         bool    `db:"is_correct"`
	GotMark           float64 `db:"got_mark"`
	EvaluationStatus  string  `db:"evaluation_status"`
	EvaluatorResponse string  `db:"evaluator_response"`
	MaxMark           int     `db:"max_mark"`
	models.Question
}

// AnswerReview returns a candidate's paper for them to review: only once
// their score is shown on the result page, and only when the exam, or its
// schedule, lets candidates review their answers.
func (c *Core) AnswerReview(u *models.User, id string) (*ReviewView, error) {
	v, exam, err := c.result(u, id)
	if err != nil {
		return nil, err
	}
	if v.Type != ResultScorecard {
		return nil, Forbidden("Your answers can be reviewed once your score is shown.")
	}
	if !v.AnswerReview {
		return nil, Forbidden("This exam does not let candidates review their answers.")
	}
	rows := []reviewRow{}
	if err := c.q.QueryReviewAnswers.Select(&rows, v.Submission.ID); err != nil {
		return nil, err
	}
	out := &ReviewView{
		SubmissionID: v.Submission.ID, ExamTitle: exam.Title, CompletedAt: v.Submission.ExamSubmittedTime,
		Score: v.Submission.TotalMarks, ExamTotalMarks: exam.TotalMarks, ResultStatus: v.Submission.ResultStatus,
		Questions: make([]ReviewQuestion, 0, len(rows)),
	}
	for i := range rows {
		q := reviewQuestion(&rows[i])
		switch q.State {
		case ReviewRight:
			out.Right++
		case ReviewWrong:
			out.Wrong++
		case ReviewPartial:
			out.Partial++
		default:
			out.Skipped++
		}
		out.Questions = append(out.Questions, q)
	}
	return out, nil
}

func reviewQuestion(r *reviewRow) ReviewQuestion {
	q := ReviewQuestion{
		SeqNo: r.SeqNo, Question: template.HTML(r.Question.Question), Summary: shortText(r.Question.Question, 200),
		Image: r.DescriptionImage,
		Type:  r.Type, Multiple: r.Multiple, MaxMark: r.MaxMark, Mark: r.GotMark,
	}
	answer := strings.TrimSpace(r.Answer)
	if r.Type != models.TypeUserInput {
		picked := map[string]bool{}
		for _, p := range strings.Split(answer, ",") {
			picked[strings.TrimSpace(p)] = true
		}
		text, img, ok, why := r.Options(), r.OptionImages(), r.Correct(), r.Explanations()
		for i := range text {
			if text[i] == "" && img[i] == "" {
				continue
			}
			n := string(rune('1' + i))
			q.Options = append(q.Options, ReviewOption{
				Letter: string(rune('A' + i)), Text: template.HTML(text[i]), Image: img[i],
				Explanation: template.HTML(why[i]), Correct: ok[i], Picked: picked[n],
			})
		}
		switch {
		case answer == "":
			q.State = ReviewSkipped
		case r.IsCorrect:
			q.State = ReviewRight
		default:
			q.State = ReviewWrong
		}
		return q
	}
	q.Answer, q.Feedback = r.Answer, strings.TrimSpace(r.EvaluatorResponse)
	switch {
	case answer == "":
		q.State = ReviewSkipped
	case r.GotMark >= float64(r.MaxMark) && r.MaxMark > 0:
		q.State = ReviewRight
	case r.GotMark > 0:
		q.State = ReviewPartial
	default:
		q.State = ReviewWrong
	}
	return q
}
