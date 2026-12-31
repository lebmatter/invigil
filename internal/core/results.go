package core

import (
	"database/sql"
	"errors"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Kinds of result page.
const (
	ResultScorecard  = "scorecard"
	ResultPending    = "pending"
	ResultTerminated = "terminated"
)

// resultGrace delays "after schedule completion" results a little past the
// end, so the last papers are in and scored before anyone sees a result.
const resultGrace = 5 * time.Minute

// scoreVisible says whether a submitted paper's score may be shown to the
// candidate now, and if not, what to tell them. It is the one place the
// exam's show-result policy is applied (result page, dashboard,
// leaderboard).
func scoreVisible(exam *models.Exam, sub *models.Submission, s *models.Schedule, now time.Time) (bool, string) {
	if sub.Status != models.SubSubmitted {
		return false, "This exam submission is currently in progress or incomplete."
	}
	if sub.EvaluationStatus == models.EvalPending {
		return false, "Evaluation pending in your exam. Please check back later for your score!"
	}
	switch exam.ShowResult {
	case models.ShowNever:
		return false, "The score will not be displayed for this exam."
	case models.ShowAfterDate:
		if exam.ShowResultAfterDate == nil {
			return false, "The result has not been published yet."
		}
		if now.Before(exam.ShowResultAfterDate.Time) {
			return false, "Result will be published after " + exam.ShowResultAfterDate.In(now.Location()).Format("02 Jan 2006") + "."
		}
	case models.ShowAfterSubmission:
	default: // After Schedule Completion
		end := s.End().Add(time.Duration(sub.AdditionalTimeGiven) * time.Minute)
		if !now.After(end) {
			return false, "Result will be published after " + end.Add(resultGrace).In(now.Location()).Format("02 Jan 2006, 15:04:05") + "."
		}
	}
	if sub.ResultStatus == models.ResultNA {
		return false, "Your exam submission is incomplete or not evaluated yet. Please check back later."
	}
	return true, ""
}

// ResultView is what the result page shows for one submission.
type ResultView struct {
	Type           string
	Message        string
	Submission     *models.Submission
	ExamTitle      string
	ExamTotalMarks int
	// Certificate is the issued certificate's id, if there is one.
	Certificate       string
	LinkedinShareText string
	XShareText        string
	// AnswerReview: the candidate may open their paper (AnswerReview).
	AnswerReview bool
}

// answerReviewOn says whether a schedule's candidates may review their
// answers: as its exam says, unless the schedule overrides it. It is only
// ever offered with a score that is shown.
func answerReviewOn(exam *models.Exam, s *models.Schedule) bool {
	switch s.AnswerReview {
	case models.ReviewAllow:
		return true
	case models.ReviewDoNotAllow:
		return false
	}
	return exam.AllowAnswerReview
}

// Result returns a submission's result page for its candidate or staff.
// A terminated exam shows why; a score is shown only when the exam's
// policy allows it.
func (c *Core) Result(u *models.User, id string) (*ResultView, error) {
	v, _, err := c.result(u, id)
	return v, err
}

// result is Result, with the submission's exam.
func (c *Core) result(u *models.User, id string) (*ResultView, *models.Exam, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, nil, err
	}
	if rel := c.relation(u, sub); rel != asCandidate && rel != asStaff && !c.seesSubmissionResults(u, sub) {
		return nil, nil, Forbidden("You are not authorized to view this exam result.")
	}
	s, err := c.getSchedule(sub.ScheduleID)
	if err != nil {
		return nil, nil, err
	}
	// A candidate who comes back after time ran out sees the closed paper.
	if _, err := c.expire(sub, s); err != nil {
		return nil, nil, err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, nil, err
	}
	v := &ResultView{Submission: sub, ExamTitle: exam.Title, ExamTotalMarks: exam.TotalMarks, Type: ResultPending}

	switch sub.Status {
	case models.SubTerminated:
		v.Type = ResultTerminated
		v.Message = "The exam was terminated due to a violation of exam rules."
		var reason string
		err := c.q.GetTerminationNotice.Get(&reason, sub.ID)
		if err == nil {
			v.Message = reason
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, nil, err
		}
		return v, exam, nil
	case models.SubNotAttempted:
		v.Message = "You did not attempt this exam."
		return v, exam, nil
	case models.SubCancelled:
		v.Message = "Your registration for this exam was cancelled."
		return v, exam, nil
	}

	ok, why := scoreVisible(exam, sub, s, c.now().In(c.Location()))
	if !ok {
		v.Message = why
		return v, exam, nil
	}
	v.Type = ResultScorecard
	v.Certificate = c.submissionCertificate(sub.ID)
	settings, err := c.GetSettings()
	if err != nil {
		return nil, nil, err
	}
	v.LinkedinShareText, v.XShareText = settings.LinkedinShareText, settings.XShareText
	v.AnswerReview = answerReviewOn(exam, s)
	return v, exam, nil
}
