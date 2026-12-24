package core

import (
	"encoding/json"
	"math"
	"sort"
	"strconv"

	"github.com/lebmatter/invigil/models"
)

// Exam analytics: how an exam went, question by question and schedule by
// schedule. Every call goes through the caller's Scope, so a partner sees
// only their own exams.

func round(f float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(f*p) / p
}

// ExamMeta is the header of the analytics page.
type ExamMeta struct {
	Name           string  `json:"name"`
	Title          string  `json:"title"`
	TotalMarks     int     `json:"total_marks"`
	PassPercentage float64 `json:"pass_percentage"`
	Duration       int     `json:"duration"`
	QuestionType   string  `json:"question_type"`
}

// AnalyticsMeta returns the exam's header data.
func (c *Core) AnalyticsMeta(sc Scope, exam string) (*ExamMeta, error) {
	e, err := c.ViewExam(sc, exam)
	if err != nil {
		return nil, err
	}
	return &ExamMeta{Name: e.ID, Title: e.Title, TotalMarks: e.TotalMarks, PassPercentage: e.PassPercentage,
		Duration: e.Duration, QuestionType: e.QuestionType}, nil
}

// AnalyticsSchedule is a schedule in the page's scope picker.
type AnalyticsSchedule struct {
	Name          string          `json:"name"`
	StartDateTime models.DateTime `json:"start_date_time"`
	ScheduleType  string          `json:"schedule_type"`
	Badge         string          `json:"badge"`
	Status        string          `json:"status"`
}

// AnalyticsSchedules lists the exam's schedules, newest first.
func (c *Core) AnalyticsSchedules(sc Scope, exam string) ([]AnalyticsSchedule, error) {
	if _, err := c.ViewExam(sc, exam); err != nil {
		return nil, err
	}
	list, err := c.ViewSchedules(sc, exam)
	if err != nil {
		return nil, err
	}
	out := []AnalyticsSchedule{}
	for i := len(list) - 1; i >= 0; i-- {
		s := list[i]
		out = append(out, AnalyticsSchedule{Name: s.ID, StartDateTime: s.StartDateTime, ScheduleType: s.ScheduleType,
			Badge: s.Badge, Status: s.Status})
	}
	return out, nil
}

// ExamSummary is the headline numbers over submitted papers.
type ExamSummary struct {
	TotalSubmissions  int     `db:"total_submissions" json:"total_submissions"`
	Passed            int     `db:"passed" json:"passed"`
	Failed            int     `db:"failed" json:"failed"`
	PendingEval       int     `db:"pending_eval" json:"pending_eval"`
	PassRate          float64 `db:"-" json:"pass_rate"`
	AvgScore          float64 `db:"avg_score" json:"avg_score"`
	MaxScore          float64 `db:"max_score" json:"max_score"`
	MinScore          float64 `db:"min_score" json:"min_score"`
	AvgCompletionSecs float64 `db:"avg_completion_seconds" json:"-"`
	// AvgCompletionTime is in minutes.
	AvgCompletionTime float64 `db:"-" json:"avg_completion_time"`
	// ScoreDistribution counts papers scoring 0-20%, 20-40% ... 80-100%.
	ScoreDistribution [5]int `db:"-" json:"score_distribution"`
}

// AnalyticsSummary computes the summary for an exam, or one schedule of it.
func (c *Core) AnalyticsSummary(sc Scope, exam, schedule string) (*ExamSummary, error) {
	e, err := c.ViewExam(sc, exam)
	if err != nil {
		return nil, err
	}
	var s ExamSummary
	if err := c.q.GetAnalyticsSummary.Get(&s, e.ID, schedule); err != nil {
		return nil, err
	}
	if s.TotalSubmissions > 0 {
		s.PassRate = round(float64(s.Passed)/float64(s.TotalSubmissions)*100, 1)
	}
	s.AvgScore, s.MaxScore, s.MinScore = round(s.AvgScore, 2), round(s.MaxScore, 2), round(s.MinScore, 2)
	s.AvgCompletionTime = round(s.AvgCompletionSecs/60, 1)

	var scores []float64
	if err := c.q.QueryAnalyticsScores.Select(&scores, e.ID, schedule); err != nil {
		return nil, err
	}
	total := float64(max(e.TotalMarks, 1))
	for _, m := range scores {
		idx := int(m / total * 100 / 20)
		s.ScoreDistribution[min(max(idx, 0), 4)]++
	}
	return &s, nil
}

// QuestionStat says how one question fared.
type QuestionStat struct {
	ExamQuestion  string  `json:"exam_question"`
	Question      string  `json:"question"`
	Category      string  `json:"category"`
	Difficulty    string  `json:"difficulty"`
	QuestionType  string  `json:"question_type"`
	MaxMark       float64 `json:"max_mark"`
	TotalAttempts int     `json:"total_attempts"`
	CorrectCount  int     `json:"correct_count"`
	// SuccessRate is the share of attempts that were right, in percent;
	// nil when nobody attempted the question.
	SuccessRate *float64 `json:"success_rate"`
	// DIndex is the discrimination index: how much more often the top 27%
	// of papers got it right than the bottom 27%. Nil without both groups.
	DIndex *float64 `json:"d_index"`
}

// AnalyticsQuestions computes per-question statistics over finished papers.
func (c *Core) AnalyticsQuestions(sc Scope, exam, schedule string) ([]QuestionStat, error) {
	e, err := c.ViewExam(sc, exam)
	if err != nil {
		return nil, err
	}
	// The question texts are questions, not results: a team that shares
	// only its results keeps them to itself.
	if !sc.sees(kindQuestions, e.PartnerID, e.TeamID) {
		return []QuestionStat{}, nil
	}
	var rows []struct {
		QuestionID      string  `db:"question_id"`
		IsCorrect       bool    `db:"is_correct"`
		EvalStatus      string  `db:"evaluation_status"`
		Mark            float64 `db:"mark"`
		Submission      string  `db:"submission"`
		SubmissionScore float64 `db:"submission_score"`
		Question        string  `db:"question"`
		MaxMark         int     `db:"max_mark"`
		Category        string  `db:"category_id"`
		Difficulty      string  `db:"difficulty"`
		QuestionType    string  `db:"question_type"`
	}
	if err := c.q.QueryAnalyticsAnswers.Select(&rows, e.ID, schedule); err != nil {
		return nil, err
	}

	type tally struct {
		stat             *QuestionStat
		attempted, right map[string]bool
	}
	byQ := map[string]*tally{}
	order := []string{}
	scores := map[string]float64{}
	for _, r := range rows {
		scores[r.Submission] = r.SubmissionScore
		t := byQ[r.QuestionID]
		if t == nil {
			t = &tally{attempted: map[string]bool{}, right: map[string]bool{}, stat: &QuestionStat{
				ExamQuestion: r.QuestionID, Question: shortText(r.Question, 120), Category: r.Category,
				Difficulty: r.Difficulty, QuestionType: r.QuestionType, MaxMark: float64(r.MaxMark),
			}}
			byQ[r.QuestionID] = t
			order = append(order, r.QuestionID)
		}
		if r.EvalStatus == models.AnswerNotAttempted {
			continue
		}
		t.attempted[r.Submission] = true
		if r.IsCorrect || (r.EvalStatus == models.AnswerDone && r.Mark > 0) {
			t.right[r.Submission] = true
		}
	}

	// The top and bottom 27% of papers by score.
	subs := make([]string, 0, len(scores))
	for id := range scores {
		subs = append(subs, id)
	}
	sort.Slice(subs, func(i, j int) bool {
		if scores[subs[i]] != scores[subs[j]] {
			return scores[subs[i]] < scores[subs[j]]
		}
		return subs[i] < subs[j]
	})
	k := max(1, int(math.Ceil(float64(len(subs))*0.27)))
	bottom, top := map[string]bool{}, map[string]bool{}
	for i, id := range subs {
		if i < k {
			bottom[id] = true
		}
		if i >= len(subs)-k {
			top[id] = true
		}
	}

	out := []QuestionStat{}
	for _, id := range order {
		t := byQ[id]
		st := t.stat
		st.TotalAttempts, st.CorrectCount = len(t.attempted), len(t.right)
		if st.TotalAttempts > 0 {
			r := round(float64(st.CorrectCount)/float64(st.TotalAttempts)*100, 1)
			st.SuccessRate = &r
		}
		var topAtt, botAtt, topRight, botRight int
		for sub := range t.attempted {
			if top[sub] {
				topAtt++
				if t.right[sub] {
					topRight++
				}
			}
			if bottom[sub] {
				botAtt++
				if t.right[sub] {
					botRight++
				}
			}
		}
		if topAtt > 0 && botAtt > 0 {
			d := round(float64(topRight)/float64(topAtt)-float64(botRight)/float64(botAtt), 2)
			st.DIndex = &d
		}
		out = append(out, *st)
	}
	return out, nil
}

// incidentTypes are the kinds of warning the page has columns for. The two
// screen-recording warnings are counted under "other".
var incidentTypes = []string{
	models.WarnTabChange, models.WarnMonitorChange, models.WarnNoWebcam, models.WarnNoFace,
	models.WarnNoFaceTimeout, models.WarnNoWebcamTimeout, models.WarnFullscreenExit, models.WarnOther,
}

func incidentKey(warningType string) string {
	for _, t := range incidentTypes {
		if t == warningType {
			return t
		}
	}
	return models.WarnOther
}

// IncidentCandidate is one candidate's warnings, counted by kind.
type IncidentCandidate struct {
	Submission     string         `json:"submission"`
	ScheduleID     string         `json:"schedule_id"`
	Candidate      string         `json:"candidate"`
	CandidateName  string         `json:"candidate_name"`
	Schedule       string         `json:"schedule"`
	AttentionScore int            `json:"attention_score"`
	WarningCount   int            `json:"warning_count"`
	Counts         map[string]int `json:"-"`
	Total          int            `json:"total"`
}

// MarshalJSON puts the per-kind counts next to the other fields, which is
// the shape the page reads.
func (ic IncidentCandidate) MarshalJSON() ([]byte, error) {
	m := map[string]any{
		"submission": ic.Submission, "schedule_id": ic.ScheduleID,
		"candidate": ic.Candidate, "candidate_name": ic.CandidateName, "schedule": ic.Schedule,
		"attention_score": ic.AttentionScore, "warning_count": ic.WarningCount, "total": ic.Total,
	}
	for _, t := range incidentTypes {
		m[t] = ic.Counts[t]
	}
	return json.Marshal(m)
}

// IncidentStats is the proctoring-incident view of an exam.
type IncidentStats struct {
	Summary struct {
		TotalIncidents     int            `json:"total_incidents"`
		CandidatesAffected int            `json:"candidates_affected"`
		ByType             map[string]int `json:"by_type"`
		MostCommon         string         `json:"most_common"`
	} `json:"summary"`
	Candidates []IncidentCandidate `json:"candidates"`
}

// AnalyticsIncidents counts the warnings raised during an exam.
func (c *Core) AnalyticsIncidents(sc Scope, exam, schedule string) (*IncidentStats, error) {
	e, err := c.ViewExam(sc, exam)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		Submission     string `db:"submission"`
		Candidate      string `db:"candidate"`
		CandidateName  string `db:"candidate_name"`
		ScheduleID     string `db:"schedule_id"`
		Badge          string `db:"badge"`
		AttentionScore int    `db:"attention_score"`
		WarningCount   int    `db:"warning_count"`
		WarningType    string `db:"warning_type"`
		Count          int    `db:"cnt"`
	}
	if err := c.q.QueryAnalyticsIncidents.Select(&rows, e.ID, schedule); err != nil {
		return nil, err
	}
	st := &IncidentStats{Candidates: []IncidentCandidate{}}
	st.Summary.ByType = map[string]int{}
	for _, t := range incidentTypes {
		st.Summary.ByType[t] = 0
	}
	index := map[string]int{}
	for _, r := range rows {
		key := incidentKey(r.WarningType)
		st.Summary.ByType[key] += r.Count
		st.Summary.TotalIncidents += r.Count
		i, seen := index[r.Submission]
		if !seen {
			name, sched := r.CandidateName, r.Badge
			if name == "" {
				name = r.Candidate
			}
			if sched == "" {
				sched = r.ScheduleID
			}
			st.Candidates = append(st.Candidates, IncidentCandidate{Submission: r.Submission, ScheduleID: r.ScheduleID, Candidate: r.Candidate, CandidateName: name, Schedule: sched,
				AttentionScore: r.AttentionScore, WarningCount: r.WarningCount, Counts: map[string]int{}})
			i = len(st.Candidates) - 1
			index[r.Submission] = i
		}
		st.Candidates[i].Counts[key] += r.Count
		st.Candidates[i].Total += r.Count
	}
	st.Summary.CandidatesAffected = len(st.Candidates)
	best := 0
	for _, t := range incidentTypes {
		if st.Summary.ByType[t] > best {
			best, st.Summary.MostCommon = st.Summary.ByType[t], t
		}
	}
	return st, nil
}

var incidentLabels = map[string]string{
	models.WarnTabChange: "Tab Changes", models.WarnMonitorChange: "Monitor Changes", models.WarnNoWebcam: "No Webcam",
	models.WarnNoFace: "No Face", models.WarnNoFaceTimeout: "No Face Timeout", models.WarnNoWebcamTimeout: "No Webcam Timeout",
	models.WarnFullscreenExit: "Fullscreen Exit", models.WarnOther: "Other",
}

// ExportIncidents returns the incidents table as rows for a CSV download.
func (c *Core) ExportIncidents(sc Scope, exam, schedule string) (out [][]string, err error) {
	defer func() {
		if schedule != "" {
			c.accessed(err, "schedule", "export_incidents", schedule)
		} else {
			c.accessed(err, "exam", "export_incidents", exam)
		}
	}()
	st, err := c.AnalyticsIncidents(sc, exam, schedule)
	if err != nil {
		return nil, err
	}
	head := []string{"Candidate Name", "Email", "Schedule", "Attention Score", "Warning Count"}
	for _, t := range incidentTypes {
		head = append(head, incidentLabels[t])
	}
	rows := [][]string{append(head, "Total Incidents")}
	for _, ic := range st.Candidates {
		row := []string{csvCell(ic.CandidateName), csvCell(ic.Candidate), csvCell(ic.Schedule),
			strconv.Itoa(ic.AttentionScore), strconv.Itoa(ic.WarningCount)}
		for _, t := range incidentTypes {
			row = append(row, strconv.Itoa(ic.Counts[t]))
		}
		rows = append(rows, append(row, strconv.Itoa(ic.Total)))
	}
	return rows, nil
}

// ScheduleComparison is one schedule's results next to the others.
type ScheduleComparison struct {
	ScheduleName      string          `db:"schedule_id" json:"schedule_name"`
	StartDateTime     models.DateTime `db:"start_date_time" json:"start_date_time"`
	Badge             string          `db:"badge" json:"badge"`
	CandidateCount    int             `db:"candidate_count" json:"candidate_count"`
	Passed            int             `db:"passed" json:"passed"`
	PassRate          float64         `db:"-" json:"pass_rate"`
	AvgScore          float64         `db:"avg_score" json:"avg_score"`
	AvgCompletionSecs float64         `db:"avg_completion_seconds" json:"-"`
	AvgCompletionTime float64         `db:"-" json:"avg_completion_time"`
}

// AnalyticsScheduleComparison compares the exam's schedules.
func (c *Core) AnalyticsScheduleComparison(sc Scope, exam string) ([]ScheduleComparison, error) {
	e, err := c.ViewExam(sc, exam)
	if err != nil {
		return nil, err
	}
	out := []ScheduleComparison{}
	if err := c.q.QueryAnalyticsSchedules.Select(&out, e.ID); err != nil {
		return nil, err
	}
	for i := range out {
		r := &out[i]
		if r.CandidateCount > 0 {
			r.PassRate = round(float64(r.Passed)/float64(r.CandidateCount)*100, 1)
		}
		r.AvgScore = round(r.AvgScore, 2)
		r.AvgCompletionTime = round(r.AvgCompletionSecs/60, 1)
	}
	return out, nil
}
