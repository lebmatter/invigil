package core

import (
	"math"
	"sort"
	"time"

	"github.com/lebmatter/invigil/models"
)

// The live monitor (/monitor): the schedules running now, and one
// schedule's figures as it runs. Admins, managers and partners see the
// schedules of their scope. Partners get no proctoring figures.

// MonitorLive lists the schedules in scope that are open now, with their
// counts.
func (c *Core) MonitorLive(sc Scope) ([]LiveSchedule, error) {
	return c.liveSchedules(sc, 0)
}

// MonitorCandidate is one attempt as the monitor lists it. The proctoring
// fields are left out for a caller who may not see them.
type MonitorCandidate struct {
	ID            string     `db:"id" json:"name"`
	Candidate     string     `db:"candidate" json:"candidate"`
	CandidateName string     `db:"candidate_name" json:"candidate_name"`
	Status        string     `db:"status" json:"status"`
	StartedAt     *time.Time `db:"exam_started_time" json:"started_at"`
	SubmittedAt   *time.Time `db:"exam_submitted_time" json:"submitted_at"`
	ExtraMinutes  int        `db:"additional_time_given" json:"extra_minutes"`
	Marks         float64    `db:"total_marks" json:"marks"`
	Result        string     `db:"result_status" json:"result"`
	Evaluation    string     `db:"evaluation_status" json:"evaluation"`
	Questions     int        `db:"questions" json:"questions"`
	Answered      int        `db:"answered" json:"answered"`
	// EndsAt is when a sitting candidate's time runs out.
	EndsAt *time.Time `db:"-" json:"ends_at,omitempty"`

	Warnings   int      `db:"warning_count" json:"warnings,omitempty"`
	Attention  *int     `db:"-" json:"attention,omitempty"`
	Away       *float64 `db:"-" json:"away_seconds,omitempty"`
	Distracted *float64 `db:"-" json:"distracted_seconds,omitempty"`

	// attention orders the sitting candidates; never sent.
	attention int
}

// monitorRow is a MonitorCandidate as the query reads it.
type monitorRow struct {
	MonitorCandidate
	AttentionScore int     `db:"attention_score"`
	AwayTime       float64 `db:"total_away_time"`
	DistractedTime float64 `db:"total_distracted_time"`
}

// MonitorCounts are a schedule's attempts by where they are.
type MonitorCounts struct {
	Registered int `json:"registered"`
	NotStarted int `json:"not_started"`
	Sitting    int `json:"sitting"`
	Submitted  int `json:"submitted"`
	Terminated int `json:"terminated"`
	Absent     int `json:"not_attempted"`
}

// MonitorProctoring are the proctoring figures of the candidates sitting
// now, and every warning raised so far, by kind.
type MonitorProctoring struct {
	Warnings          int            `json:"warnings"`
	WarningsByType    map[string]int `json:"warnings_by_type"`
	AvgAttention      float64        `json:"avg_attention"`
	AvgAwaySeconds    float64        `json:"avg_away_seconds"`
	AvgDistractedSecs float64        `json:"avg_distracted_seconds"`
	// Flagged counts sitting candidates with a warning or low attention.
	Flagged int `json:"flagged"`
}

// MonitorResults are the results of the papers in so far.
type MonitorResults struct {
	Scored   int     `json:"scored"`
	Passed   int     `json:"passed"`
	Failed   int     `json:"failed"`
	PassRate float64 `json:"pass_rate"`
	AvgScore float64 `json:"avg_score"`
	MaxScore float64 `json:"max_score"`
	MinScore float64 `json:"min_score"`
	// Distribution counts papers by percentage of the total marks:
	// 0–20, 21–40, 41–60, 61–80, 81–100.
	Distribution [5]int `json:"distribution"`
	// AwaitingEvaluation counts submitted papers still to be marked.
	AwaitingEvaluation int `json:"awaiting_evaluation"`
}

// Monitor is one schedule as the live monitor shows it.
type Monitor struct {
	Schedule *models.Schedule `json:"schedule"`
	Now      time.Time        `json:"now"`
	StartsAt time.Time        `json:"starts_at"`
	// EndsAt is when the schedule closes (time given to a candidate on top
	// can keep their paper open longer).
	EndsAt         time.Time          `json:"ends_at"`
	TotalMarks     int                `json:"total_marks"`
	PassPercentage float64            `json:"pass_percentage"`
	Counts         MonitorCounts      `json:"counts"`
	Proctoring     *MonitorProctoring `json:"proctoring,omitempty"`
	Results        MonitorResults     `json:"results"`
	Candidates     []MonitorCandidate `json:"candidates"`
	Truncated      bool               `json:"truncated"`
}

// monitorLimit caps the candidates sent: those sitting come first.
const monitorLimit = 500

// lowAttention is the attention score under which a sitting candidate is
// flagged.
const lowAttention = 60

// MonitorSchedule returns a schedule's live figures. The caller must be
// able to read the schedule's results.
func (c *Core) MonitorSchedule(sc Scope, schedule string) (*Monitor, error) {
	s, err := c.ViewSchedule(sc, schedule)
	if err != nil {
		return nil, err
	}
	exam, err := c.getExam(s.ExamID)
	if err != nil {
		return nil, err
	}
	// Attempts whose time ran out show as closed, not as still running.
	c.sweepBeforeShowing()
	var rows []monitorRow
	if err := c.q.QueryMonitorCandidates.Select(&rows, s.ID); err != nil {
		return nil, err
	}
	now := c.now()
	m := &Monitor{Schedule: s, Now: now, StartsAt: s.StartDateTime.Time, EndsAt: s.End(), TotalMarks: exam.TotalMarks, PassPercentage: exam.PassPercentage,
		Candidates: make([]MonitorCandidate, 0, len(rows))}
	proctoring := sc.Staff()
	var p MonitorProctoring
	var scores []float64
	for _, r := range rows {
		cd := r.MonitorCandidate
		m.Counts.Registered++
		switch cd.Status {
		case models.SubRegistered:
			m.Counts.NotStarted++
		case models.SubStarted:
			m.Counts.Sitting++
			sub := models.Submission{Status: cd.Status, ExamStartedTime: cd.StartedAt, AdditionalTimeGiven: cd.ExtraMinutes}
			end := submissionEnd(&sub, s)
			cd.EndsAt = &end
			p.AvgAttention += float64(r.AttentionScore)
			p.AvgAwaySeconds += r.AwayTime
			p.AvgDistractedSecs += r.DistractedTime
			if r.Warnings > 0 || r.AttentionScore < lowAttention {
				p.Flagged++
			}
		case models.SubSubmitted:
			m.Counts.Submitted++
		case models.SubTerminated:
			m.Counts.Terminated++
		case models.SubNotAttempted:
			m.Counts.Absent++
		}
		p.Warnings += cd.Warnings
		if cd.Status == models.SubSubmitted {
			if cd.Evaluation == models.EvalPending {
				m.Results.AwaitingEvaluation++
			} else {
				scores = append(scores, cd.Marks)
				switch cd.Result {
				case models.ResultPassed:
					m.Results.Passed++
				case models.ResultFailed:
					m.Results.Failed++
				}
			}
		}
		if proctoring && cd.Status != models.SubRegistered {
			att, away, dist := r.AttentionScore, r.AwayTime, r.DistractedTime
			cd.Attention, cd.Away, cd.Distracted = &att, &away, &dist
		}
		if !proctoring {
			cd.Warnings = 0
		}
		cd.attention = r.AttentionScore
		m.Candidates = append(m.Candidates, cd)
	}
	if m.Counts.Sitting > 0 {
		n := float64(m.Counts.Sitting)
		p.AvgAttention = round1(p.AvgAttention / n)
		p.AvgAwaySeconds = round1(p.AvgAwaySeconds / n)
		p.AvgDistractedSecs = round1(p.AvgDistractedSecs / n)
	}
	if proctoring {
		var byType []struct {
			Type  string `db:"warning_type"`
			Count int    `db:"count"`
		}
		if err := c.q.QueryMonitorWarnings.Select(&byType, s.ID); err != nil {
			return nil, err
		}
		p.WarningsByType = map[string]int{}
		for _, t := range byType {
			p.WarningsByType[incidentKey(t.Type)] += t.Count
		}
		m.Proctoring = &p
	}
	m.Results.fill(scores, exam.TotalMarks)

	// Those sitting first, the most warned and least attentive at the top;
	// then the rest as listed.
	rank := func(cd MonitorCandidate) int {
		switch cd.Status {
		case models.SubStarted:
			return 0
		case models.SubRegistered:
			return 2
		}
		return 1
	}
	sort.SliceStable(m.Candidates, func(i, j int) bool {
		a, b := m.Candidates[i], m.Candidates[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		if proctoring && rank(a) == 0 {
			if a.Warnings != b.Warnings {
				return a.Warnings > b.Warnings
			}
			return a.attention < b.attention
		}
		return false
	})
	if len(m.Candidates) > monitorLimit {
		m.Candidates, m.Truncated = m.Candidates[:monitorLimit], true
	}
	return m, nil
}

// fill works out the results from the scores of the marked papers.
func (r *MonitorResults) fill(scores []float64, total int) {
	r.Scored = len(scores)
	if decided := r.Passed + r.Failed; decided > 0 {
		r.PassRate = round1(float64(r.Passed) / float64(decided) * 100)
	}
	if len(scores) == 0 {
		return
	}
	sum := 0.0
	r.MinScore, r.MaxScore = scores[0], scores[0]
	for _, v := range scores {
		sum += v
		r.MinScore, r.MaxScore = math.Min(r.MinScore, v), math.Max(r.MaxScore, v)
		pct := 0.0
		if total > 0 {
			pct = v / float64(total) * 100
		}
		bin := int(math.Ceil(pct/20)) - 1
		if bin < 0 {
			bin = 0
		}
		if bin > 4 {
			bin = 4
		}
		r.Distribution[bin]++
	}
	r.AvgScore = round1(sum / float64(len(scores)))
}

func round1(v float64) float64 { return round(v, 1) }
