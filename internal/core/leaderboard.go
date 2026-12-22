package core

import (
	"fmt"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Leaderboard settings of an exam.
const (
	LeaderboardNone     = "No Leaderboard"
	LeaderboardExam     = "Exam Level"
	LeaderboardSchedule = "Schedule Level"
)

// LeaderRow is one ranked candidate. Only the name is shown: never an
// email address or anything else that identifies the account.
type LeaderRow struct {
	Rank          int
	CandidateName string
	TotalMarks    float64
	Percentage    float64
	// Time is how long the paper took, e.g. "12m 5s".
	Time string
	// Me marks the viewer's own row.
	Me bool
}

// Pill is the CSS class for the row's percentage.
func (r LeaderRow) Pill() string {
	switch {
	case r.Percentage >= 75:
		return "status-passed"
	case r.Percentage >= 60:
		return "status-pending"
	}
	return "status-failed"
}

// LeaderStats summarises every submitted paper the leaderboard covers.
type LeaderStats struct {
	Participants int
	Average      float64
	Highest      float64
	PassRate     float64
}

// Leaderboard is the leaderboard page of one submission.
type Leaderboard struct {
	// Unavailable is why there is nothing to show; the rest is then empty.
	Unavailable string

	ExamTitle       string
	ExamDescription string
	ExamTotalMarks  int
	// Mine is the viewer's own result.
	TotalMarks   float64
	Percentage   float64
	ResultStatus string
	// MyRank is the viewer's place among the rows shown, or 0.
	MyRank int
	Rows   []LeaderRow
	Stats  LeaderStats
}

func percent(marks float64, total int) float64 {
	if total <= 0 {
		return 0
	}
	return marks / float64(total) * 100
}

// Leaderboard returns the ranking a candidate may see from one of their own
// submissions: the exam must have a leaderboard and the candidate's score
// must be published. Staff may open any.
func (c *Core) Leaderboard(u *models.User, submission string) (*Leaderboard, error) {
	sub, err := c.getSubmission(submission)
	if err != nil {
		return nil, err
	}
	staff := c.seesSubmissionResults(u, sub)
	if u == nil || (u.ID != sub.CandidateID && !staff) {
		return nil, Forbidden("You don't have permission to view this leaderboard.")
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, err
	}
	s, err := c.getSchedule(sub.ScheduleID)
	if err != nil {
		return nil, err
	}
	if _, err := c.expire(sub, s); err != nil {
		return nil, err
	}
	lb := &Leaderboard{ExamTitle: exam.Title, ExamTotalMarks: exam.TotalMarks, Rows: []LeaderRow{}}
	if exam.Leaderboard == "" || exam.Leaderboard == LeaderboardNone {
		lb.Unavailable = "Leaderboard is not enabled for this exam."
		return lb, nil
	}
	if show, _ := scoreVisible(exam, sub, s, c.now().In(c.Location())); !show && !staff {
		lb.Unavailable = "Leaderboard is not available yet. Results will be published later."
		return lb, nil
	}
	lb.ExamDescription = shortText(exam.Description, 400)
	lb.TotalMarks, lb.ResultStatus = sub.TotalMarks, sub.ResultStatus
	lb.Percentage = percent(sub.TotalMarks, exam.TotalMarks)

	scope := ""
	if exam.Leaderboard == LeaderboardSchedule {
		scope = s.ID
	}
	rows := exam.LeaderboardRows
	if rows <= 0 || rows > 500 {
		rows = 10
	}
	var top []struct {
		CandidateID   int64      `db:"candidate_id"`
		CandidateName string     `db:"candidate_name"`
		TotalMarks    float64    `db:"total_marks"`
		Started       *time.Time `db:"exam_started_time"`
		Submitted     *time.Time `db:"exam_submitted_time"`
	}
	if err := c.q.QueryLeaderboard.Select(&top, exam.ID, scope, rows); err != nil {
		return nil, err
	}
	for i, r := range top {
		row := LeaderRow{
			Rank: i + 1, CandidateName: r.CandidateName, TotalMarks: r.TotalMarks,
			Percentage: percent(r.TotalMarks, exam.TotalMarks), Time: "N/A", Me: r.CandidateID == sub.CandidateID,
		}
		if r.Started != nil && r.Submitted != nil {
			secs := int(r.Submitted.Sub(*r.Started).Seconds())
			row.Time = fmt.Sprintf("%dm %ds", secs/60, secs%60)
		}
		if row.Me && lb.MyRank == 0 {
			lb.MyRank = row.Rank
		}
		lb.Rows = append(lb.Rows, row)
	}

	var st struct {
		Participants int     `db:"participants"`
		Average      float64 `db:"average"`
		Highest      float64 `db:"highest"`
		Passed       int     `db:"passed"`
	}
	if err := c.q.GetLeaderboardStats.Get(&st, exam.ID, scope); err != nil {
		return nil, err
	}
	lb.Stats = LeaderStats{
		Participants: st.Participants, Average: percent(st.Average, exam.TotalMarks), Highest: percent(st.Highest, exam.TotalMarks),
	}
	if st.Participants > 0 {
		lb.Stats.PassRate = float64(st.Passed) / float64(st.Participants) * 100
	}
	return lb, nil
}
