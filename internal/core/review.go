package core

import (
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Staff operations of the admin page: looking through submissions, giving
// extra time, and schedule-wide actions. All of it is for admins and
// managers only.

func staffOnly(u *models.User) error {
	if u == nil || !u.IsStaff() {
		return Forbidden("")
	}
	return nil
}

// Operations is the part of the dashboard for the people who run exams:
// an admin sees the whole site, a manager their teams, a partner user
// what belongs to their partner.
type Operations struct {
	// Site is true when the numbers cover the whole site (admins).
	Site              bool `db:"-" json:"site"`
	InProgress        int  `db:"in_progress" json:"in_progress"`
	PendingEvaluation int  `db:"pending_evaluation" json:"pending_evaluation"`
	UpcomingSchedules int  `db:"upcoming_schedules" json:"upcoming_schedules"`
	// Users is the number of enabled accounts; admins only, else 0.
	Users int `db:"users" json:"users"`

	// Running are the schedules open right now.
	Running []RunningSchedule `db:"-" json:"running"`
	// Daily is the number of exams started on each of the last 14 days
	// (UTC), oldest first, days with none included. Staff only.
	Daily []DayCount `db:"-" json:"daily"`
	// Recent are the latest submissions. Admins only: they open in /admin.
	Recent []SubmissionRow `db:"-" json:"recent"`
}

// RunningSchedule is a schedule open right now and how far along it is.
type RunningSchedule struct {
	models.Schedule
	Sitting   int `json:"sitting"`
	Submitted int `json:"submitted"`
}

// DayCount is a count for one calendar day (UTC).
type DayCount struct {
	Day     string `db:"day" json:"day"`
	Started int    `db:"started" json:"started"`
}

// operationsDays is how far back the dashboard's daily chart goes.
const operationsDays = 14

// recentSubmissions is how many of the latest submissions an admin sees.
const recentSubmissions = 8

// DashboardOperations counts what is running and waiting in the caller's
// scope. It returns nil for a user who runs no exams: one who is neither
// staff nor a partner user linked to a partner.
func (c *Core) DashboardOperations(u *models.User) (*Operations, error) {
	sc, err := ScopeFor(u)
	if err != nil {
		return nil, nil
	}
	o := &Operations{Site: sc.All, Running: []RunningSchedule{}}
	narrow, teams := sc.teamFilter("")
	if err := c.q.GetDashboardCounts.Get(o, c.now(), sc.filter(), narrow, teams); err != nil {
		return nil, err
	}
	if !u.HasRole(models.RoleAdmin) {
		o.Users = 0
	}
	ongoing, err := c.OngoingSchedules(sc)
	if err != nil {
		return nil, err
	}
	for _, s := range ongoing {
		var counts []struct {
			Status string `db:"status"`
			Count  int    `db:"count"`
		}
		if err := c.q.CountScheduleStatuses.Select(&counts, s.ID); err != nil {
			return nil, err
		}
		r := RunningSchedule{Schedule: s}
		for _, n := range counts {
			switch n.Status {
			case models.SubStarted:
				r.Sitting = n.Count
			case models.SubSubmitted:
				r.Submitted = n.Count
			}
		}
		o.Running = append(o.Running, r)
	}
	if !sc.Staff() {
		return o, nil
	}
	if u.HasRole(models.RoleAdmin) {
		if o.Recent, _, err = c.QuerySubmissions(u, SubmissionFilter{Limit: recentSubmissions}); err != nil {
			return nil, err
		}
	}
	today := c.now().UTC().Truncate(24 * time.Hour)
	first := today.AddDate(0, 0, -(operationsDays - 1))
	var counted []DayCount
	if err := c.q.QueryExamsStartedPerDay.Select(&counted, first, narrow, teams); err != nil {
		return nil, err
	}
	byDay := map[string]int{}
	for _, d := range counted {
		byDay[d.Day] = d.Started
	}
	for d := first; !d.After(today); d = d.AddDate(0, 0, 1) {
		day := d.Format("2006-01-02")
		o.Daily = append(o.Daily, DayCount{Day: day, Started: byDay[day]})
	}
	return o, nil
}

// SubmissionRow is one line of the admin submissions list.
type SubmissionRow struct {
	ID                  string     `db:"id" json:"name"`
	Status              string     `db:"status" json:"status"`
	ResultStatus        string     `db:"result_status" json:"result_status"`
	EvaluationStatus    string     `db:"evaluation_status" json:"evaluation_status"`
	TotalMarks          float64    `db:"total_marks" json:"total_marks"`
	WarningCount        int        `db:"warning_count" json:"warning_count"`
	AttentionScore      int        `db:"attention_score" json:"attention_score"`
	AdditionalTimeGiven int        `db:"additional_time_given" json:"additional_time_given"`
	ExamStartedTime     *time.Time `db:"exam_started_time" json:"exam_started_time"`
	ExamSubmittedTime   *time.Time `db:"exam_submitted_time" json:"exam_submitted_time"`
	Candidate           string     `db:"candidate" json:"candidate"`
	CandidateName       string     `db:"candidate_name" json:"candidate_name"`
	ScheduleID          string     `db:"schedule_id" json:"exam_schedule"`
	ExamTitle           string     `db:"exam_title" json:"exam_title"`
	ExamTotalMarks      int        `db:"exam_total_marks" json:"exam_total_marks"`
	AssignedProctor     *string    `db:"assigned_proctor" json:"assigned_proctor"`
	AssignedEvaluator   *string    `db:"assigned_evaluator" json:"assigned_evaluator"`
	Total               int        `db:"total" json:"-"`
}

// SubmissionFilter narrows the admin submissions list.
type SubmissionFilter struct {
	Search   string
	Status   string
	Schedule string
	Sort     Sort
	Offset   int
	Limit    int
}

var submissionStatuses = []string{
	models.SubRegistered, models.SubStarted, models.SubSubmitted, models.SubTerminated,
	models.SubNotAttempted, models.SubCancelled,
}

// QuerySubmissions lists submissions for staff, newest first.
func (c *Core) QuerySubmissions(u *models.User, f SubmissionFilter) ([]SubmissionRow, int, error) {
	if err := staffOnly(u); err != nil {
		return nil, 0, err
	}
	if f.Status != "" {
		known := false
		for _, s := range submissionStatuses {
			known = known || s == f.Status
		}
		if !known {
			return nil, 0, Invalid("Unknown status: %s", f.Status)
		}
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	f.Offset = max(f.Offset, 0)
	out := []SubmissionRow{}
	by, dir := f.Sort.args("candidate", "exam", "schedule", "status", "result", "marks", "started")
	err := c.q.QueryAdminSubmissions.Select(&out, strings.TrimSpace(f.Search), f.Status, strings.TrimSpace(f.Schedule), f.Offset, f.Limit, by, dir)
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// SubmissionDetail is everything the admin page shows about one attempt.
type SubmissionDetail struct {
	Submission     *models.Submission `json:"submission"`
	ExamTitle      string             `json:"exam_title"`
	ExamTotalMarks int                `json:"exam_total_marks"`
	ScheduleStatus string             `json:"schedule_status"`
	ScheduleEnd    models.DateTime    `json:"schedule_end"`
	// Examiners of the schedule: who the attempt can be reassigned to.
	Examiners []models.Examiner `json:"examiners"`
}

// SubmissionDetail loads one submission for staff.
func (c *Core) SubmissionDetail(u *models.User, id string) (*SubmissionDetail, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	if !c.staffOfSubmission(u, sub) {
		return nil, Forbidden("")
	}
	s, err := c.getSchedule(sub.ScheduleID)
	if err != nil {
		return nil, err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, err
	}
	d := &SubmissionDetail{
		Submission: sub, ExamTitle: exam.Title, ExamTotalMarks: exam.TotalMarks,
		ScheduleStatus: s.StatusAt(c.now(), sub.AdditionalTimeGiven),
		ScheduleEnd:    models.DateTime{Time: s.End().Add(time.Duration(sub.AdditionalTimeGiven) * time.Minute)},
		Examiners:      []models.Examiner{},
	}
	if err := c.q.GetScheduleExaminers.Select(&d.Examiners, s.ID); err != nil {
		return nil, err
	}
	return d, nil
}

// MaxExtraMinutes caps the extra time one attempt can be given.
const MaxExtraMinutes = 600

// GrantExtraTime sets the extra minutes of an attempt that is registered
// or under way. The value replaces what was given before, so a mistake can
// be taken back; it cannot be changed once the attempt is closed.
func (c *Core) GrantExtraTime(u *models.User, id string, minutes int) (*models.Submission, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	if minutes < 0 || minutes > MaxExtraMinutes {
		return nil, Invalid("Extra time must be between 0 and %d minutes", MaxExtraMinutes)
	}
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	if !c.staffOfSubmission(u, sub) {
		return nil, Forbidden("")
	}
	res, err := c.q.SetSubmissionExtraTime.Exec(sub.ID, minutes)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, Conflict("This exam is already %s", strings.ToLower(sub.Status))
	}
	// The candidate's page and the proctor's tile pick up the new end time.
	ev := map[string]string{"exam_submission": sub.ID, "status": sub.Status}
	c.notify(&sub.CandidateID, EventSubmissionStatus, ev)
	c.notify(sub.AssignedProctorID, EventSubmissionStatus, ev)
	return c.getSubmission(id)
}

// --- schedule-wide operations ----------------------------------------------

// TerminateSchedule ends every attempt of a schedule that is still open.
// confirm must repeat the schedule's id: this cannot be undone.
func (c *Core) TerminateSchedule(u *models.User, schedule, confirm string) (int, error) {
	if err := staffOnly(u); err != nil {
		return 0, err
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return 0, err
	}
	if !staffOf(u, s.TeamID) {
		return 0, Forbidden("")
	}
	if strings.TrimSpace(confirm) != s.ID {
		return 0, Invalid("Type the schedule name to confirm")
	}
	var ids []string
	if err := c.q.QueryOpenSubmissionIDs.Select(&ids, s.ID); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		sub, err := c.getSubmission(id)
		if err != nil {
			return n, err
		}
		if !sub.Open() {
			continue
		}
		if err := c.terminate(sub, "Exam is terminated.", models.WarnOther); err != nil {
			return n, err
		}
		if sub.Status == models.SubTerminated {
			n++
		}
	}
	return n, nil
}

// RecomputeSchedule scores every submitted paper of a schedule again from
// its answers, for when an answer key or the pass mark was corrected. Marks
// an evaluator gave are answers' own and are kept.
func (c *Core) RecomputeSchedule(u *models.User, schedule string) (int, error) {
	if err := staffOnly(u); err != nil {
		return 0, err
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return 0, err
	}
	if !staffOf(u, s.TeamID) {
		return 0, Forbidden("")
	}
	exam, err := c.getExam(s.ExamID)
	if err != nil {
		return 0, err
	}
	var ids []string
	if err := c.q.QuerySubmittedSubIDs.Select(&ids, s.ID); err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		sub, err := c.getSubmission(id)
		if err != nil {
			return n, err
		}
		var answers []models.Answer
		if err := c.q.QueryAnswers.Select(&answers, sub.ID); err != nil {
			return n, err
		}
		score := ScoreAnswers(exam, answers)
		// A paper whose evaluation was finished stays finished.
		if score.EvaluationStatus == models.EvalNA && sub.EvaluationStatus == models.EvalFinished {
			score.EvaluationStatus = models.EvalFinished
		}
		if score.TotalMarks == sub.TotalMarks && score.ResultStatus == sub.ResultStatus && score.EvaluationStatus == sub.EvaluationStatus {
			continue
		}
		if _, err := c.q.SetSubmissionScore.Exec(sub.ID, score.TotalMarks, score.EvaluationStatus, score.ResultStatus); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// csvCell makes a value safe to open in a spreadsheet: one that would be
// read as a formula is quoted as text.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// ExportResults returns a schedule's results as rows for a CSV download,
// header first.
func (c *Core) ExportResults(u *models.User, schedule string) ([][]string, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return nil, err
	}
	if !seesResultsOf(u, s.TeamID) {
		return nil, Forbidden("")
	}
	if _, err := c.Sweep(1000); err != nil {
		return nil, err
	}
	rows := [][]string{{"Submission", "Candidate", "Email", "Status", "Marks", "Out of", "Result", "Evaluation",
		"Warnings", "Attention score", "Extra minutes", "Started", "Submitted", "Proctor", "Evaluator"}}
	const page = 200
	for offset := 0; ; offset += page {
		list, total, err := c.QuerySubmissions(u, SubmissionFilter{Schedule: s.ID, Offset: offset, Limit: page})
		if err != nil {
			return nil, err
		}
		for _, r := range list {
			rows = append(rows, []string{
				r.ID, csvCell(r.CandidateName), csvCell(r.Candidate), r.Status,
				strconv.FormatFloat(r.TotalMarks, 'f', -1, 64), strconv.Itoa(r.ExamTotalMarks), r.ResultStatus, r.EvaluationStatus,
				strconv.Itoa(r.WarningCount), strconv.Itoa(r.AttentionScore), strconv.Itoa(r.AdditionalTimeGiven),
				csvTime(r.ExamStartedTime), csvTime(r.ExamSubmittedTime), csvCell(deref(r.AssignedProctor)), csvCell(deref(r.AssignedEvaluator)),
			})
		}
		if offset+page >= total {
			break
		}
	}
	return rows, nil
}

// ExportAnswers returns every answer of a schedule's attempts as rows for a
// CSV download, header first: one row per candidate per question.
func (c *Core) ExportAnswers(u *models.User, schedule string) ([][]string, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return nil, err
	}
	if !staffOf(u, s.TeamID) {
		return nil, Forbidden("")
	}
	rows := [][]string{{"Submission", "Candidate", "Email", "Status", "No.", "Question ID", "Question", "Type",
		"Answer", "Correct", "Evaluation", "Mark", "Out of", "Evaluator response"}}
	const page = 1000
	for offset := 0; ; offset += page {
		var list []struct {
			Submission        string  `db:"submission"`
			Candidate         string  `db:"candidate"`
			CandidateName     string  `db:"candidate_name"`
			Status            string  `db:"status"`
			SeqNo             int     `db:"seq_no"`
			QuestionID        string  `db:"question_id"`
			Question          string  `db:"question"`
			QuestionType      string  `db:"question_type"`
			MaxMark           float64 `db:"max_mark"`
			Answer            string  `db:"answer"`
			IsCorrect         bool    `db:"is_correct"`
			EvaluationStatus  string  `db:"evaluation_status"`
			Mark              float64 `db:"mark"`
			EvaluatorResponse string  `db:"evaluator_response"`
		}
		if err := c.q.QueryScheduleAnswers.Select(&list, s.ID, page, offset); err != nil {
			return nil, err
		}
		for _, r := range list {
			correct := ""
			// Right or wrong is known only once the answer has been marked.
			if r.EvaluationStatus == "Auto" || r.EvaluationStatus == "Done" {
				correct = "No"
				if r.IsCorrect {
					correct = "Yes"
				}
			}
			rows = append(rows, []string{
				r.Submission, csvCell(r.CandidateName), csvCell(r.Candidate), r.Status, strconv.Itoa(r.SeqNo),
				r.QuestionID, csvCell(r.Question), r.QuestionType, csvCell(r.Answer), correct, r.EvaluationStatus,
				strconv.FormatFloat(r.Mark, 'f', -1, 64), strconv.FormatFloat(r.MaxMark, 'f', -1, 64), csvCell(r.EvaluatorResponse),
			})
		}
		if len(list) < page {
			break
		}
	}
	return rows, nil
}

func csvTime(t *time.Time) string {
	if t == nil {
		return ""
	}
	return t.UTC().Format("2006-01-02 15:04:05")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ScheduleBoard is a schedule with its attempts and a count per status, for
// the admin live view.
type ScheduleBoard struct {
	Schedule    *models.Schedule `json:"schedule"`
	InviteLink  string           `json:"invite_link"`
	Counts      map[string]int   `json:"counts"`
	Submissions []SubmissionRow  `json:"submissions"`
	// Truncated says the list was cut at the page size.
	Truncated bool `json:"truncated"`
}

// ScheduleBoard loads a schedule's live view for staff.
func (c *Core) ScheduleBoard(u *models.User, schedule string) (*ScheduleBoard, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return nil, err
	}
	if !staffOf(u, s.TeamID) {
		return nil, Forbidden("")
	}
	// Attempts whose time ran out show as closed, not as still running.
	if _, err := c.Sweep(1000); err != nil {
		return nil, err
	}
	const limit = 200
	list, total, err := c.QuerySubmissions(u, SubmissionFilter{Schedule: s.ID, Limit: limit})
	if err != nil {
		return nil, err
	}
	b := &ScheduleBoard{Schedule: s, InviteLink: c.InviteLink(s), Counts: map[string]int{}, Submissions: list, Truncated: total > limit}
	var counts []struct {
		Status string `db:"status"`
		Count  int    `db:"count"`
	}
	if err := c.q.CountScheduleStatuses.Select(&counts, s.ID); err != nil {
		return nil, err
	}
	for _, r := range counts {
		b.Counts[r.Status] = r.Count
	}
	return b, nil
}
