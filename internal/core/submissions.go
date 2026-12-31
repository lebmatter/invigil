package core

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// Realtime event names.
const (
	// EventSubmissionStatus tells a proctor that a candidate started,
	// submitted or was terminated.
	EventSubmissionStatus = "exam_submission_status"
	// EventMessage tells the other side of a chat that a message arrived.
	EventMessage = "exam_message"
)

// Limits on what the exam page may send.
const (
	maxAnswerLen        = 20000
	maxMessageLen       = 1000
	maxGazeBytes        = 64 << 10
	messagesPerMinute   = 60
	trackingPerMinute   = 30
	maxTrackingSeconds  = 600 // away/distracted seconds accepted per post
	maxTrackingFaceJump = 500
)

// submissionEnd returns when a submission's time runs out.
//
// On a Fixed schedule everyone ends together: schedule start + duration.
// On a Flexible one the clock runs from when the candidate started; until
// they start, the deadline is the end of the schedule's window. Additional
// time given to the candidate extends either.
func submissionEnd(sub *models.Submission, s *models.Schedule) time.Time {
	extra := time.Duration(sub.AdditionalTimeGiven) * time.Minute
	if s.ScheduleType == models.ScheduleFlexible {
		if sub.Status == models.SubStarted && sub.ExamStartedTime != nil {
			return sub.ExamStartedTime.Add(time.Duration(s.Duration)*time.Minute + extra)
		}
		return s.End().Add(extra)
	}
	return s.StartDateTime.Add(time.Duration(s.Duration)*time.Minute + extra)
}

func (c *Core) getSubmission(id string) (*models.Submission, error) {
	var sub models.Submission
	if err := c.q.GetSubmission.Get(&sub, id); err != nil {
		return nil, notFoundOr(err, "Exam submission")
	}
	return &sub, nil
}

// Who a user is to a submission.
const (
	asNobody = iota
	asCandidate
	asProctor
	asStaff
)

// relation says who a user is to a submission. Staff means an admin, or a
// manager in charge of the exam's team.
func (c *Core) relation(u *models.User, sub *models.Submission) int {
	switch {
	case u == nil:
		return asNobody
	case u.ID == sub.CandidateID:
		return asCandidate
	case sub.AssignedProctorID != nil && *sub.AssignedProctorID == u.ID:
		return asProctor
	case c.staffOfSubmission(u, sub):
		return asStaff
	}
	return asNobody
}

// staffOfSubmission reports whether u is staff in charge of a submission
// (whatever else they are to it).
func (c *Core) staffOfSubmission(u *models.User, sub *models.Submission) bool {
	if u == nil || !u.IsStaff() {
		return false
	}
	if u.HasRole(models.RoleAdmin) {
		return true
	}
	team, err := c.submissionTeam(sub.ID)
	return err == nil && staffOf(u, team)
}

// seesSubmissionResults reports whether u is staff who may read a
// submission's result: in charge of it, or of a team it is shared with.
func (c *Core) seesSubmissionResults(u *models.User, sub *models.Submission) bool {
	if u == nil || !u.IsStaff() {
		return false
	}
	if u.HasRole(models.RoleAdmin) {
		return true
	}
	team, err := c.submissionTeam(sub.ID)
	return err == nil && seesResultsOf(u, team)
}

// ownSubmission loads a submission and its schedule for the candidate who
// owns it. Anyone else gets a 403.
func (c *Core) ownSubmission(u *models.User, id string) (*models.Submission, *models.Schedule, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, nil, err
	}
	if c.relation(u, sub) != asCandidate {
		return nil, nil, Forbidden("You don't have access to this exam")
	}
	s, err := c.getSchedule(sub.ScheduleID)
	if err != nil {
		return nil, nil, err
	}
	return sub, s, nil
}

// close moves an open submission to a final status. Submitting totals the
// paper. It reports false when the submission was already closed by someone
// else (the candidate, the sweeper and a proctor can all race here).
func (c *Core) close(sub *models.Submission, status string) (bool, error) {
	if c.closeFault != nil {
		if err := c.closeFault(sub.ID); err != nil {
			return false, err
		}
	}
	var from []string
	switch status {
	case models.SubSubmitted:
		from = []string{models.SubStarted}
	case models.SubNotAttempted:
		from = []string{models.SubRegistered}
	case models.SubTerminated:
		from = []string{models.SubRegistered, models.SubStarted}
	default:
		return false, fmt.Errorf("core: cannot close a submission as %q", status)
	}

	// The row stays locked from the scoring read to the close, and
	// save-answer waits on it, so no answer lands in between unscored.
	tx, err := c.db.Beginx()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var cur string
	if err := tx.Stmtx(c.q.LockSubmission).Get(&cur, sub.ID); err != nil {
		return false, notFoundOr(err, "Exam submission")
	}
	if !slices.Contains(from, cur) {
		return false, nil
	}

	score := Score{EvaluationStatus: models.EvalNA, ResultStatus: models.ResultNA}
	switch status {
	case models.SubSubmitted:
		exam, err := c.getExam(sub.ExamID)
		if err != nil {
			return false, err
		}
		var answers []models.Answer
		if err := tx.Stmtx(c.q.QueryAnswers).Select(&answers, sub.ID); err != nil {
			return false, err
		}
		score = ScoreAnswers(exam, answers)
		if c.afterScore != nil {
			c.afterScore(sub.ID)
		}
	case models.SubNotAttempted:
		score.ResultStatus = models.ResultFailed
	}

	now := c.now()
	res, err := tx.Stmtx(c.q.CloseSubmission).Exec(sub.ID, status, now, score.TotalMarks, score.EvaluationStatus,
		score.ResultStatus, pq.Array(from))
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}

	// The attention score covers the whole sitting once it is over.
	att, started := 0, cur == models.SubStarted && sub.ExamStartedTime != nil
	if started {
		att = AttentionScore(now.Sub(*sub.ExamStartedTime), sub.TotalAwayTime, sub.TotalDistractedTime, sub.FaceCountChanges)
		if _, err := tx.Stmtx(c.q.SetAttentionScore).Exec(sub.ID, att); err != nil {
			return false, err
		}
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	if started {
		sub.AttentionScore = att
	}

	sub.Status, sub.ExamSubmittedTime = status, &now
	sub.TotalMarks, sub.EvaluationStatus, sub.ResultStatus = score.TotalMarks, score.EvaluationStatus, score.ResultStatus
	c.limit.Reset("msg:" + sub.ID)
	c.notify(sub.AssignedProctorID, EventSubmissionStatus, map[string]string{"exam_submission": sub.ID, "status": status})
	return true, nil
}

// expire closes a submission whose time is up: a paper under way is
// submitted with its marks, a registration never used becomes Not
// Attempted. It reports whether the submission is (now) closed.
func (c *Core) expire(sub *models.Submission, s *models.Schedule) (bool, error) {
	if !sub.Open() {
		return true, nil
	}
	if c.now().Before(submissionEnd(sub, s)) {
		return false, nil
	}
	status := models.SubSubmitted
	if sub.Status == models.SubRegistered {
		status = models.SubNotAttempted
	}
	if _, err := c.close(sub, status); err != nil {
		return false, err
	}
	return true, nil
}

// Sweep closes submissions whose time is up, up to limit of them, in id
// order. A submission that fails to close is skipped, not retried in this
// call, so one bad row cannot hold up the rest; the failures come back
// together as the error, alongside how many were closed.
func (c *Core) Sweep(limit int) (int, error) {
	closed, failed, after := 0, 0, ""
	var first error
	for closed < limit {
		var ids []string
		if err := c.q.QueryDueSubmissionIDs.Select(&ids, c.now(), limit, after); err != nil {
			return closed, err
		}
		for _, id := range ids {
			after = id
			ok, err := c.sweepOne(id)
			if err != nil {
				if failed++; first == nil {
					first = fmt.Errorf("%s: %w", id, err)
				}
				continue
			}
			if ok {
				if closed++; closed == limit {
					break
				}
			}
		}
		if len(ids) < limit {
			break
		}
	}
	if failed > 0 {
		return closed, fmt.Errorf("core: %d submission(s) could not be closed, first %w", failed, first)
	}
	return closed, nil
}

// sweepOne closes one due submission and reports whether it did.
func (c *Core) sweepOne(id string) (bool, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return false, err
	}
	s, err := c.getSchedule(sub.ScheduleID)
	if err != nil {
		return false, err
	}
	was := sub.Open()
	done, err := c.expire(sub, s)
	if err != nil {
		return false, err
	}
	return was && done, nil
}

// sweepBeforeShowing closes due papers before a page lists a schedule. A
// paper that will not close is the background sweeper's to report; it does
// not stop this page.
func (c *Core) sweepBeforeShowing() {
	_, _ = c.Sweep(1000)
}

// prepareAnswers lays out the candidate's paper: one answer row per
// question drawn for them (drawPaper). Safe to call more than once and from
// concurrent requests: the submission's row is held while the paper is laid
// out, so the first layout is the only one.
func (c *Core) prepareAnswers(sub *models.Submission) error {
	var n int
	if err := c.q.CountAnswers.Get(&n, sub.ID); err != nil || n > 0 {
		return err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return err
	}
	var qs []models.ExamQuestion
	if err := c.q.GetExamQuestions.Select(&qs, sub.ExamID); err != nil {
		return err
	}
	if len(qs) == 0 {
		return Invalid("This exam has no questions yet")
	}
	tx, err := c.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	if err := tx.Stmtx(c.q.LockSubmission).Get(&status, sub.ID); err != nil {
		return err
	}
	if err := tx.Stmtx(c.q.CountAnswers).Get(&n, sub.ID); err != nil || n > 0 {
		return err
	}
	if _, err := tx.Stmtx(c.q.InsertAnswers).Exec(sub.ID, pq.Array(drawPaper(exam, qs))); err != nil {
		return err
	}
	return tx.Commit()
}

// StartExam starts the candidate's clock and returns when their time ends.
// Calling it again while the exam is under way just returns the end time.
func (c *Core) StartExam(u *models.User, id string) (time.Time, error) {
	sub, s, err := c.ownSubmission(u, id)
	if err != nil {
		return time.Time{}, err
	}
	now := c.now()
	if sub.Archived && sub.Status == models.SubRegistered {
		return time.Time{}, errArchived()
	}
	switch sub.Status {
	case models.SubStarted, models.SubRegistered:
	case models.SubSubmitted:
		return time.Time{}, Invalid("Exam submitted!")
	case models.SubTerminated:
		return time.Time{}, Invalid("Exam is terminated.")
	default:
		return time.Time{}, Invalid("This exam is not open to you.")
	}
	if now.Before(s.StartDateTime.Time) {
		return time.Time{}, Invalid("This exam can be started only after %s", s.StartDateTime)
	}
	if done, err := c.expire(sub, s); err != nil {
		return time.Time{}, err
	} else if done {
		return time.Time{}, Invalid("This exam has ended.")
	}
	if sub.Status == models.SubStarted {
		return submissionEnd(sub, s), nil
	}

	if err := c.prepareAnswers(sub); err != nil {
		return time.Time{}, err
	}
	res, err := c.q.StartSubmission.Exec(sub.ID, now)
	if err != nil {
		return time.Time{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// A second tab got there first, or the exam was closed meanwhile.
		return c.StartExam(u, id)
	}
	sub.Status, sub.ExamStartedTime = models.SubStarted, &now
	c.notify(sub.AssignedProctorID, EventSubmissionStatus, map[string]string{"exam_submission": sub.ID, "status": models.SubStarted})
	return submissionEnd(sub, s), nil
}

// writable loads the candidate's own submission and checks that the exam
// is under way. A paper whose time is up is submitted there and then.
func (c *Core) writable(u *models.User, id string) (*models.Submission, *models.Schedule, error) {
	sub, s, err := c.ownSubmission(u, id)
	if err != nil {
		return nil, nil, err
	}
	if err := notOpenErr(sub.Status); err != nil {
		return nil, nil, err
	}
	end := submissionEnd(sub, s)
	if done, err := c.expire(sub, s); err != nil {
		return nil, nil, err
	} else if done {
		return nil, nil, Invalid("This exam has ended at %s", models.NewDateTime(end))
	}
	return sub, s, nil
}

// notOpenErr says why a paper in this status takes no answers, or nil
// while it is under way.
func notOpenErr(status string) error {
	switch status {
	case models.SubStarted:
		return nil
	case models.SubSubmitted:
		return Invalid("Exam submitted!")
	case models.SubTerminated:
		return Invalid("Exam is terminated.")
	}
	return Invalid("Exam is not started yet.")
}

// QuestionView is a question as the candidate sees it: no correct answers,
// no explanations, plus their own saved answer.
type QuestionView struct {
	Question         string `json:"question"`
	QsNo             int    `json:"qs_no"`
	Name             string `json:"name"`
	Type             string `json:"type"`
	DescriptionImage string `json:"description_image"`
	Option1          string `json:"option_1"`
	Option2          string `json:"option_2"`
	Option3          string `json:"option_3"`
	Option4          string `json:"option_4"`
	Option1Image     string `json:"option_1_image"`
	Option2Image     string `json:"option_2_image"`
	Option3Image     string `json:"option_3_image"`
	Option4Image     string `json:"option_4_image"`
	Multiple         bool   `json:"multiple"`
	MarkedForLater   bool   `json:"marked_for_later"`
	Answer           string `json:"answer"`

	HelpShow               string            `json:"help_show"`
	HelpType               string            `json:"help_type"`
	HelpMinimumReadingTime int               `json:"help_minimum_reading_time"`
	HelpText               string            `json:"help_text"`
	HelpEmbedURL           string            `json:"help_embed_url"`
	HelperTextImage        string            `json:"helper_text_image"`
	HelpQuiz               []models.HelpQuiz `json:"help_quiz"`
}

// helpEmbedURL turns a help link into the URL the page may put in an
// iframe: YouTube's no-cookie player or the Google Slides embed view.
func helpEmbedURL(q *models.Question) string {
	link := strings.TrimRight(strings.TrimSpace(q.HelpLink), "/")
	if link == "" {
		return ""
	}
	switch q.HelpType {
	case "YouTube Video":
		if id := YouTubeID(link); id != "" {
			return "https://www.youtube-nocookie.com/embed/" + id
		}
	case "Google Slides":
		if !strings.HasPrefix(link, "https://docs.google.com/presentation/") {
			return ""
		}
		if !strings.Contains(link, "/embed") {
			link = strings.NewReplacer("/edit", "", "/pub", "").Replace(link) + "/embed"
		}
		return link
	}
	return ""
}

// PaperQuestion returns question number seq of the candidate's paper.
func (c *Core) PaperQuestion(u *models.User, id string, seq int) (*QuestionView, error) {
	sub, _, err := c.writable(u, id)
	if err != nil {
		return nil, err
	}
	var a models.Answer
	if err := c.q.GetAnswer.Get(&a, sub.ID, seq); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, Invalid("Invalid question number requested: %d", seq)
		}
		return nil, err
	}
	q, err := c.getQuestion(a.QuestionID)
	if err != nil {
		return nil, err
	}

	v := &QuestionView{
		Question: q.Question, QsNo: a.SeqNo, Name: q.ID, Type: q.Type, DescriptionImage: q.DescriptionImage,
		Option1: q.Option1, Option2: q.Option2, Option3: q.Option3, Option4: q.Option4,
		Option1Image: q.Option1Image, Option2Image: q.Option2Image, Option3Image: q.Option3Image, Option4Image: q.Option4Image,
		Multiple: q.Multiple, MarkedForLater: a.MarkedForLater, Answer: a.Answer,
		HelpShow: q.HelpShow, HelpType: q.HelpType, HelpQuiz: []models.HelpQuiz{},
	}
	if q.HelpShow != "" && q.HelpShow != "Do not show" {
		v.HelpText, v.HelperTextImage, v.HelpEmbedURL = q.HelpText, q.HelperTextImage, helpEmbedURL(q)
		if q.HelpQuiz != nil {
			v.HelpQuiz = q.HelpQuiz
		}
		if cat, err := c.getCategory(q.CategoryID); err == nil {
			v.HelpMinimumReadingTime = cat.HelpMinimumReadingTime
		}
	}
	return v, nil
}

// AnswerResult is what the page gets back after saving an answer.
type AnswerResult struct {
	QsName string `json:"qs_name"`
	QsNo   int    `json:"qs_no"`
	// IsCorrect is 0 or 1, and present only for questions set to show help
	// after a wrong answer. Otherwise the page learns nothing about
	// correctness while the exam is on.
	IsCorrect *int `json:"is_correct,omitempty"`
}

// SubmitAnswer saves the candidate's answer to a question of their paper.
// Choices are graded at once; written answers wait for an evaluator.
// seq may be 0 when the page did not send a question number.
func (c *Core) SubmitAnswer(u *models.User, id, question string, seq int, answer string, markedForLater bool) (*AnswerResult, error) {
	sub, _, err := c.writable(u, id)
	if err != nil {
		return nil, err
	}

	var a models.Answer
	if seq > 0 {
		err = c.q.GetAnswer.Get(&a, sub.ID, seq)
	} else {
		err = c.q.GetAnswerByQuestion.Get(&a, sub.ID, question)
	}
	if errors.Is(err, sql.ErrNoRows) || err == nil && a.QuestionID != question {
		return nil, Invalid("Invalid question requested.")
	}
	if err != nil {
		return nil, err
	}
	q, err := c.getQuestion(a.QuestionID)
	if err != nil {
		return nil, err
	}

	res := &AnswerResult{QsName: q.ID, QsNo: a.SeqNo}
	status, correct, mark := models.AnswerPending, false, 0.0
	if q.Type == models.TypeChoices {
		if answer, err = NormalizeChoiceAnswer(q, answer); err != nil {
			return nil, err
		}
		status = models.AnswerAuto
		correct, mark = GradeChoice(q, answer)
		if q.HelpShow == "After wrong answer" {
			v := 0
			if correct {
				v = 1
			}
			res.IsCorrect = &v
		}
	} else {
		answer = strings.TrimSpace(answer)
		if len(answer) > maxAnswerLen {
			return nil, Invalid("Answer is too long (limit %d characters)", maxAnswerLen)
		}
	}
	r, err := c.q.SaveAnswer.Exec(a.ID, answer, markedForLater, correct, status, mark)
	if err != nil {
		return nil, err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		// Closed since writable looked: it was being closed meanwhile.
		now, err := c.getSubmission(sub.ID)
		if err != nil {
			return nil, err
		}
		if err := notOpenErr(now.Status); err != nil {
			return nil, err
		}
		return nil, Invalid("Exam submitted!")
	}
	return res, nil
}

// Overview is the question palette of a paper.
type Overview struct {
	ExamSubmission      string                 `json:"exam_submission"`
	Submitted           map[int]OverviewAnswer `json:"submitted"`
	TotalQuestions      int                    `json:"total_questions"`
	TotalAnswered       int                    `json:"total_answered"`
	TotalMarkedForLater int                    `json:"total_marked_for_later"`
	TotalNotAttempted   int                    `json:"total_not_attempted"`
}

// OverviewAnswer is one attempted question in an Overview.
type OverviewAnswer struct {
	Name           string `json:"name"`
	MarkedForLater bool   `json:"marked_for_later"`
	Answer         string `json:"answer"`
}

// ExamOverview lists which questions of a paper have been attempted. The
// candidate, their proctor and staff may see it.
func (c *Core) ExamOverview(u *models.User, id string) (*Overview, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	if c.relation(u, sub) == asNobody {
		return nil, Forbidden("You don't have access to view this exam overview.")
	}
	var answers []models.Answer
	if err := c.q.QueryAnswers.Select(&answers, id); err != nil {
		return nil, err
	}
	o := &Overview{ExamSubmission: id, Submitted: map[int]OverviewAnswer{}, TotalQuestions: len(answers)}
	for _, a := range answers {
		if a.EvaluationStatus == models.AnswerNotAttempted {
			continue
		}
		o.Submitted[a.SeqNo] = OverviewAnswer{Name: a.QuestionID, MarkedForLater: a.MarkedForLater, Answer: a.Answer}
		switch {
		case a.MarkedForLater:
			o.TotalMarkedForLater++
		case a.Answer != "":
			o.TotalAnswered++
		}
	}
	o.TotalNotAttempted = o.TotalQuestions - o.TotalAnswered - o.TotalMarkedForLater
	return o, nil
}

// EndExam submits the candidate's paper. It reports whether the result may
// be shown straight away. Calling it on a paper already closed changes
// nothing.
func (c *Core) EndExam(u *models.User, id string) (showResult bool, err error) {
	sub, _, err := c.ownSubmission(u, id)
	if err != nil {
		return false, err
	}
	if sub.Status == models.SubStarted {
		if _, err := c.close(sub, models.SubSubmitted); err != nil {
			return false, err
		}
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return false, err
	}
	return sub.Status == models.SubSubmitted && exam.QuestionType == models.TypeChoices &&
		exam.ShowResult == models.ShowAfterSubmission, nil
}

// TerminateExam ends a candidate's exam for cause. Only the proctor
// assigned to the submission, or staff, may do it, and only while the
// submission is open: a submitted paper stays submitted.
func (c *Core) TerminateExam(u *models.User, id string) error {
	sub, err := c.getSubmission(id)
	if err != nil {
		return err
	}
	rel := c.relation(u, sub)
	if rel != asProctor && rel != asStaff {
		return Forbidden("No permission to terminate this exam.")
	}
	if !sub.Open() {
		return Conflict("This exam is already %s", strings.ToLower(sub.Status))
	}
	t := c.track("submission", "terminate_exam", sub.ID)
	err = c.terminate(sub, "Exam is terminated.", models.WarnOther)
	t.done(err)
	return err
}

// terminate closes the submission as Terminated and leaves a critical
// system message saying why.
func (c *Core) terminate(sub *models.Submission, reason, warningType string) error {
	ok, err := c.close(sub, models.SubTerminated)
	if err != nil || !ok {
		return err
	}
	_, err = c.q.InsertMessage.Exec(sub.ID, models.FromSystem, nil, reason, models.MsgCritical, warningType, c.now())
	if err != nil {
		return err
	}
	ev := map[string]string{"exam_submission": sub.ID}
	c.notify(&sub.CandidateID, EventMessage, ev)
	c.notify(sub.AssignedProctorID, EventMessage, ev)
	return nil
}

// PostMessage adds a chat message or warning to a submission.
//
// The candidate's own browser reports warnings (tab changes, lost webcam
// and so on). Some of them end the exam: too many tab changes, or a
// webcam, face or screen recording that stayed lost past its grace period.
func (c *Core) PostMessage(u *models.User, id, message, kind, warningType string) error {
	sub, err := c.getSubmission(id)
	if err != nil {
		return err
	}
	rel := c.relation(u, sub)
	sender := models.FromCandidate
	switch rel {
	case asCandidate:
	case asProctor:
		sender = models.FromProctor
	default:
		return Forbidden("You don't have access to post messages.")
	}

	message = strings.TrimSpace(message)
	if message == "" {
		return Invalid("Message is required")
	}
	if len(message) > maxMessageLen {
		return Invalid("Message is too long (limit %d characters)", maxMessageLen)
	}
	if kind == "" {
		kind = models.MsgGeneral
	}
	if !oneOf(kind, models.MsgGeneral, models.MsgWarning, models.MsgCritical) {
		return Invalid("Invalid message type")
	}
	if warningType == "" {
		warningType = models.WarnOther
	}
	if !oneOf(warningType, models.WarningTypes...) {
		return Invalid("Invalid warning type")
	}
	if !sub.Open() {
		return Conflict("This exam is closed")
	}
	if rel == asCandidate && !c.limit.Allow("msg:"+sub.ID, messagesPerMinute, time.Minute) {
		return TooMany()
	}

	if _, err := c.q.InsertMessage.Exec(sub.ID, sender, u.ID, message, kind, warningType, c.now()); err != nil {
		return err
	}
	if kind == models.MsgWarning {
		if _, err := c.q.BumpWarningCount.Exec(sub.ID); err != nil {
			return err
		}
	}
	ev := map[string]string{"exam_submission": sub.ID}
	if rel == asCandidate {
		c.notify(sub.AssignedProctorID, EventMessage, ev)
	} else {
		c.notify(&sub.CandidateID, EventMessage, ev)
	}

	// Automatic termination applies to what the candidate's browser
	// reports about an exam under way.
	if rel != asCandidate || sub.Status != models.SubStarted {
		return nil
	}
	// An attempt ended by its own warnings is ended by the system, not by
	// the candidate whose page reported them.
	auto := func(reason, warning string) error {
		sys := c.As(Actor{Channel: ChannelSystem, RequestID: c.actor.RequestID})
		t := sys.track("submission", "auto_terminate", sub.ID)
		t.set("reason", reason)
		err := c.terminate(sub, reason, warning)
		t.done(err)
		return err
	}
	switch warningType {
	case models.WarnNoScreenTimeout:
		return auto("Exam terminated because screen recording was not restored within 60 seconds.", warningType)
	case models.WarnTabChange, models.WarnMonitorChange, models.WarnFullscreenExit,
		models.WarnNoWebcamTimeout, models.WarnNoFaceTimeout:
	default:
		return nil
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return err
	}
	// reached says whether the attempt now has max warnings of this type.
	reached := func(max int) (bool, error) {
		var n int
		err := c.q.CountWarningsOfType.Get(&n, sub.ID, warningType)
		return n >= max, err
	}
	r := exam.ProctorRules
	switch warningType {
	case models.WarnTabChange:
		if ok, err := reached(exam.MaxWarningCount); err != nil || !ok {
			return err
		}
		return auto("Exam terminated due to excessive tab changes.", models.WarnOther)
	case models.WarnMonitorChange:
		if !r.MonitorChangeTerminate {
			return nil
		}
		if ok, err := reached(r.MaxMonitorChanges); err != nil || !ok {
			return err
		}
		return auto("Exam terminated because the monitors changed "+times(r.MaxMonitorChanges)+".", models.WarnOther)
	case models.WarnFullscreenExit:
		if !r.FullscreenExitTerminate {
			return nil
		}
		if ok, err := reached(r.MaxFullscreenExits); err != nil || !ok {
			return err
		}
		return auto("Exam terminated because fullscreen was left "+times(r.MaxFullscreenExits)+".", models.WarnOther)
	// The page sends a timeout only when its rule is on; the server checks
	// again, as the exam may have changed since the page was opened.
	case models.WarnNoWebcamTimeout:
		if !r.NoWebcamTerminate || !exam.EnableVideoProctoring {
			return nil
		}
		return auto(fmt.Sprintf("Exam terminated because the webcam was disconnected for %d seconds.", r.NoWebcamSeconds), warningType)
	case models.WarnNoFaceTimeout:
		if !r.NoFaceTerminate || !exam.EnableVideoProctoring {
			return nil
		}
		return auto(fmt.Sprintf("Exam terminated because no face was visible to the camera for %d seconds.", r.NoFaceSeconds), warningType)
	}
	return nil
}

// times says how many times: "once", "twice", "3 times".
func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}

// RecordingLevels are the webcam recording's levels, as the exam page has
// them (static/js/recordingQuality.js): frame width and frames a second.
// TestRecordingQualityMatchesThePage checks the two agree, and the reasons.
var RecordingLevels = []struct{ Width, FPS int }{{480, 10}, {360, 6}, {320, 4}}

// recordingQualityReasons are why the exam page may lower the recording,
// as the proctor reads them.
var recordingQualityReasons = map[string]string{
	"cpu":    "the computer reports heavy CPU load",
	"busy":   "the page is slow to respond",
	"frames": "camera frames are being missed",
	"upload": "uploads are falling behind",
	"small":  "the computer is small",
}

// recordingNotesPerMinute bounds the quality notes of one attempt; the page
// changes level at most every 20 seconds.
const recordingNotesPerMinute = 10

// PostRecordingQuality is the exam page saying that the candidate's webcam
// recording changed level: from a level to another, or (from < 0) started
// below the first, for the reasons given. It leaves a System note for the
// proctor, written here rather than by the page so a page cannot post
// arbitrary text as the system. The candidate never sees it (Messages),
// and it is not a warning.
func (c *Core) PostRecordingQuality(u *models.User, id string, level, from int, reasons []string) error {
	sub, err := c.getSubmission(id)
	if err != nil {
		return err
	}
	if c.relation(u, sub) != asCandidate {
		return Forbidden("Only the candidate's exam page reports its recording.")
	}
	if level < 0 || level >= len(RecordingLevels) || from >= len(RecordingLevels) || level == from {
		return Invalid("Invalid recording level")
	}
	if from < 0 && level == 0 {
		return Invalid("Invalid recording level")
	}
	why := make([]string, 0, len(reasons))
	for _, r := range reasons {
		text, ok := recordingQualityReasons[r]
		if !ok {
			return Invalid("Invalid reason")
		}
		why = append(why, text)
	}
	if sub.Status != models.SubStarted {
		return Conflict("This exam is not under way")
	}
	if !c.limit.Allow("recq:"+sub.ID, recordingNotesPerMinute, time.Minute) {
		return TooMany()
	}

	l := RecordingLevels[level]
	what := fmt.Sprintf("%d pixels wide, %d frames a second", l.Width, l.FPS)
	var note string
	if from >= 0 && level < from {
		note = "Recording quality raised to " + what + "."
	} else {
		note = "Recording quality lowered to " + what
		if len(why) > 0 {
			note += ": " + strings.Join(why, ", ")
		}
		note += "."
	}
	if _, err := c.q.InsertMessage.Exec(sub.ID, models.FromSystem, u.ID, note, models.MsgGeneral, models.WarnRecordingQuality, c.now()); err != nil {
		return err
	}
	c.notify(sub.AssignedProctorID, EventMessage, map[string]string{"exam_submission": sub.ID})
	return nil
}

// Messages returns a submission's chat and warnings, oldest first, for the
// candidate, their proctor or staff. The candidate does not get the notes
// on their recording's quality, which are for the proctor.
func (c *Core) Messages(u *models.User, id string) ([]models.Message, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	rel := c.relation(u, sub)
	if rel == asNobody {
		return nil, Forbidden("You don't have access to view messages.")
	}
	out := []models.Message{}
	if err := c.q.QueryMessages.Select(&out, id); err != nil {
		return nil, err
	}
	if rel == asCandidate {
		keep := out[:0]
		for _, m := range out {
			if m.WarningType != models.WarnRecordingQuality {
				keep = append(keep, m)
			}
		}
		out = keep
	}
	return out, nil
}

// TrackingInfo is one batch of proctoring measurements from the exam page.
type TrackingInfo struct {
	ExamSubmission      string          `json:"exam_submission"`
	FaceCountChanges    FlexInt         `json:"faceCountChanges"`
	TotalAwayTime       FlexFloat       `json:"totalAwayTime"`
	TotalDistractedTime FlexFloat       `json:"totalDistractedTime"`
	RetinaLocations     json.RawMessage `json:"retinaLocations"`
}

func clamp(v, max float64) float64 {
	if v < 0 || v != v {
		return 0
	}
	if v > max {
		return max
	}
	return v
}

// PostTracking adds a batch of proctoring measurements to the candidate's
// own submission and refreshes its attention score. Batches for an exam
// that is not under way are dropped.
func (c *Core) PostTracking(u *models.User, in TrackingInfo) error {
	sub, err := c.getSubmission(in.ExamSubmission)
	if err != nil {
		return err
	}
	if c.relation(u, sub) != asCandidate {
		return Forbidden("You don't have access to post tracking data for this exam.")
	}
	if sub.Status != models.SubStarted || sub.ExamStartedTime == nil {
		return nil
	}
	if !c.limit.Allow("track:"+sub.ID, trackingPerMinute, time.Minute) {
		return TooMany()
	}

	faces := int(clamp(float64(in.FaceCountChanges), maxTrackingFaceJump))
	away := clamp(float64(in.TotalAwayTime), maxTrackingSeconds)
	distracted := clamp(float64(in.TotalDistractedTime), maxTrackingSeconds)
	score := AttentionScore(c.now().Sub(*sub.ExamStartedTime), sub.TotalAwayTime+away,
		sub.TotalDistractedTime+distracted, sub.FaceCountChanges+faces)

	if _, err := c.q.AddTracking.Exec(sub.ID, faces, away, distracted, score); err != nil {
		return err
	}

	if len(in.RetinaLocations) > maxGazeBytes {
		return Invalid("Too much gaze data in one request")
	}
	var points []json.RawMessage
	if len(in.RetinaLocations) > 0 {
		if err := json.Unmarshal(in.RetinaLocations, &points); err != nil {
			return Invalid("retinaLocations must be a list")
		}
	}
	if len(points) > 0 {
		if _, err := c.q.InsertGazeSamples.Exec(sub.ID, []byte(in.RetinaLocations)); err != nil {
			return err
		}
	}
	return nil
}

// LiveExam is the exam the candidate should be looking at on /exam.
type LiveExam struct {
	ExamSubmission        string     `json:"exam_submission"`
	Exam                  string     `json:"exam"`
	Name                  string     `json:"name"`
	Title                 string     `json:"title"`
	Instructions          string     `json:"instructions"`
	ExamSchedule          string     `json:"exam_schedule"`
	StartTime             time.Time  `json:"start_time"`
	EndTime               *time.Time `json:"end_time"`
	AdditionalTimeGiven   int        `json:"additional_time_given"`
	SubmissionStatus      string     `json:"submission_status"`
	Duration              int        `json:"duration"`
	IsLive                bool       `json:"is_live"`
	EnableCalculator      bool       `json:"enable_calculator"`
	EnableVideoProctoring bool       `json:"enable_video_proctoring"`
	EnableScreenRecording bool       `json:"enable_screen_recording"`
	EnableChat            bool       `json:"enable_chat"`
	// RequireSEB: the exam is sat in Safe Exam Browser. InSEB is set by the
	// web layer when this page is open in SEB, verified.
	RequireSEB       bool   `json:"require_seb"`
	InSEB            bool   `json:"in_seb"`
	DisableCopyPaste bool   `json:"disable_copy_paste"`
	ExamMode         string `json:"exam_mode"`
	ScheduleStatus   string `json:"schedule_status"`
	ScheduleType     string `json:"schedule_type"`
	CurrentQs        int    `json:"current_qs"`
	// NoRecording: the page shows the camera but records nothing.
	NoRecording bool `json:"no_recording,omitempty"`
	// The page times a lost webcam or face by these rules, and reports it.
	models.ProctorRules
}

// LiveExam picks the exam to show a candidate, or nil when they have none.
//
// An exam already under way always wins. Otherwise it is a registration
// whose schedule is open now (the most recently opened, if several), and
// failing that the next upcoming one, returned with IsLive false.
// Submissions whose time has run out are closed on the way.
func (c *Core) LiveExam(u *models.User) (*LiveExam, error) {
	var subs []models.Submission
	err := c.q.QueryCandidateSubmissions.Select(&subs, u.ID, pq.Array([]string{models.SubRegistered, models.SubStarted}))
	if err != nil {
		return nil, err
	}

	type cand struct {
		sub *models.Submission
		s   *models.Schedule
	}
	var started, open, upcoming *cand
	now := c.now()
	for i := range subs {
		sub := &subs[i]
		s, err := c.getSchedule(sub.ScheduleID)
		if err != nil {
			return nil, err
		}
		if done, err := c.expire(sub, s); err != nil {
			return nil, err
		} else if done {
			continue
		}
		cur := &cand{sub, s}
		switch {
		case sub.Status == models.SubStarted:
			// Fixed sittings before Flexible ones, then the earliest.
			if started == nil || rank(cur.s) < rank(started.s) ||
				rank(cur.s) == rank(started.s) && s.StartDateTime.Before(started.s.StartDateTime.Time) {
				started = cur
			}
		case !now.Before(s.StartDateTime.Time):
			if open == nil || s.StartDateTime.After(open.s.StartDateTime.Time) {
				open = cur
			}
		default:
			if upcoming == nil || s.StartDateTime.Before(upcoming.s.StartDateTime.Time) {
				upcoming = cur
			}
		}
	}

	pick, live := started, true
	if pick == nil {
		pick = open
	}
	if pick == nil {
		pick, live = upcoming, false
	}
	if pick == nil {
		return nil, nil
	}

	exam, err := c.getExam(pick.sub.ExamID)
	if err != nil {
		return nil, err
	}
	le := &LiveExam{
		ExamSubmission: pick.sub.ID, Exam: exam.ID, Name: exam.ID, Title: exam.Title, Instructions: exam.Instructions,
		ExamSchedule: pick.s.ID, StartTime: pick.s.StartDateTime.Time, AdditionalTimeGiven: pick.sub.AdditionalTimeGiven,
		SubmissionStatus: pick.sub.Status, Duration: pick.s.Duration, IsLive: live,
		EnableCalculator: exam.EnableCalculator, EnableVideoProctoring: exam.EnableVideoProctoring,
		EnableScreenRecording: exam.EnableScreenRecording, EnableChat: exam.EnableChat,
		DisableCopyPaste: exam.DisableCopyPaste, ExamMode: exam.ExamMode, RequireSEB: exam.RequireSEB,
		ScheduleStatus: pick.s.StatusAt(now, pick.sub.AdditionalTimeGiven), ScheduleType: pick.s.ScheduleType,
		CurrentQs: 1, NoRecording: c.opt.NoRecording, ProctorRules: exam.ProctorRules,
	}
	if le.NoRecording {
		le.EnableScreenRecording = false
	}
	if pick.sub.Status == models.SubStarted {
		end := submissionEnd(pick.sub, pick.s)
		le.EndTime = &end
		var last int
		if err := c.q.LastAttemptedSeq.Get(&last, pick.sub.ID); err != nil {
			return nil, err
		}
		if last > 0 {
			le.CurrentQs = last
		}
	} else if live {
		// Lay the paper out before the candidate presses Start, so starting
		// is a single cheap update even when a whole hall starts at once.
		if err := c.prepareAnswers(pick.sub); err != nil {
			return nil, err
		}
	}
	return le, nil
}

func rank(s *models.Schedule) int {
	if s.ScheduleType == models.ScheduleFixed {
		return 0
	}
	return 1
}

// Submission returns a submission to its candidate, its proctor or staff.
func (c *Core) Submission(u *models.User, id string) (*models.Submission, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	if c.relation(u, sub) == asNobody {
		return nil, Forbidden("You don't have access to this exam")
	}
	return sub, nil
}
