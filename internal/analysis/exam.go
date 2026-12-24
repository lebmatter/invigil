package analysis

import (
	"time"
)

// Exam narrows the per-exam numbers: one exam, and within it one schedule
// ("" = every schedule of the exam). The caller checks that the exam may
// be read.
type Exam struct {
	Exam, Schedule string
}

// Statuses are an exam's attempts (registrations not cancelled) by where
// they got to and how they came out.
type Statuses struct {
	Registered int `json:"registered"`
	NotStarted int `json:"not_started"`
	Sitting    int `json:"sitting"`
	Submitted  int `json:"submitted"`
	Terminated int `json:"terminated"`
	Absent     int `json:"absent"`
	// Of the submitted papers: those passed, failed, and still to be
	// marked.
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Pending int `json:"pending"`
}

// Started is how many began the paper.
func (s Statuses) Started() int { return s.Sitting + s.Submitted + s.Terminated }

// Statuses counts the attempts of x.
func (a *Analysis) Statuses(x Exam) (*Statuses, error) {
	var rows []struct {
		Status string `db:"status"`
		Result string `db:"result_status"`
		Eval   string `db:"evaluation_status"`
		N      int    `db:"n"`
	}
	if err := a.sel(&rows, "exam-statuses", x.Exam, x.Schedule); err != nil {
		return nil, err
	}
	s := &Statuses{}
	for _, r := range rows {
		s.Registered += r.N
		switch r.Status {
		case "Registered":
			s.NotStarted += r.N
		case "Started":
			s.Sitting += r.N
		case "Terminated":
			s.Terminated += r.N
		case "Not Attempted":
			s.Absent += r.N
		case "Submitted":
			s.Submitted += r.N
			switch {
			case r.Eval == "Pending":
				s.Pending += r.N
			case r.Result == "Passed":
				s.Passed += r.N
			case r.Result == "Failed":
				s.Failed += r.N
			}
		}
	}
	return s, nil
}

// Attempt is one candidate's attempt and how it went.
type Attempt struct {
	ID           string     `db:"id" json:"id"`
	ScheduleID   string     `db:"schedule_id" json:"schedule"`
	Email        string     `db:"email" json:"email"`
	Name         string     `db:"name" json:"name"`
	Status       string     `db:"status" json:"status"`
	Result       string     `db:"result_status" json:"result"`
	Evaluation   string     `db:"evaluation_status" json:"evaluation"`
	Marks        float64    `db:"total_marks" json:"marks"`
	Started      *time.Time `db:"exam_started_time" json:"started"`
	Submitted    *time.Time `db:"exam_submitted_time" json:"submitted"`
	ExtraMinutes int        `db:"additional_time_given" json:"extra_minutes"`
	Warnings     int        `db:"warning_count" json:"warnings"`
	Attention    int        `db:"attention_score" json:"attention"`
	Away         float64    `db:"total_away_time" json:"away"`
	Distracted   float64    `db:"total_distracted_time" json:"distracted"`
	FaceChanges  int        `db:"face_count_changes" json:"face_changes"`
}

// Marked reports whether the attempt is a submitted paper with its marks.
func (t Attempt) Marked() bool { return t.Status == "Submitted" && t.Evaluation != "Pending" }

// Seconds is how long a submitted paper took (0 for any other).
func (t Attempt) Seconds() float64 {
	if t.Status != "Submitted" || t.Started == nil || t.Submitted == nil {
		return 0
	}
	return t.Submitted.Sub(*t.Started).Seconds()
}

// Attempts are up to n attempts of x, submitted papers first, best marks
// first.
func (a *Analysis) Attempts(x Exam, n int) ([]Attempt, error) {
	out := []Attempt{}
	return out, a.sel(&out, "exam-attempts", x.Exam, x.Schedule, n)
}

// Bucket is the warnings of one type in one bucket of time.
type Bucket struct {
	At   int    `db:"bucket" json:"at"`
	Type string `db:"type" json:"type"`
	N    int    `db:"n" json:"n"`
}

// WarningTimes are the warnings of x (of the attempt sub alone, if not
// "") raised from origin on, in buckets of step.
func (a *Analysis) WarningTimes(x Exam, sub string, origin time.Time, step time.Duration) ([]Bucket, error) {
	out := []Bucket{}
	return out, a.sel(&out, "exam-warning-times", x.Exam, x.Schedule, sub, origin, int(max(step/time.Second, 1)))
}

// Person is a proctor's or an evaluator's share of an exam's attempts.
// Name is "" for the attempts no one was assigned.
type Person struct {
	Name       string `db:"name" json:"name"`
	Candidates int    `db:"candidates" json:"candidates,omitempty"`
	Terminated int    `db:"terminated" json:"terminated,omitempty"`
	Warnings   int    `db:"warnings" json:"warnings,omitempty"`
	Marked     int    `db:"marked" json:"marked,omitempty"`
	Pending    int    `db:"pending" json:"pending,omitempty"`
}

// Proctors are x's candidates who started, by proctor.
func (a *Analysis) Proctors(x Exam) ([]Person, error) {
	out := []Person{}
	return out, a.sel(&out, "exam-proctors", x.Exam, x.Schedule)
}

// Evaluators are x's submitted papers, by evaluator.
func (a *Analysis) Evaluators(x Exam) ([]Person, error) {
	out := []Person{}
	return out, a.sel(&out, "exam-evaluators", x.Exam, x.Schedule)
}

// AttemptAnswer is one answer of an attempt.
type AttemptAnswer struct {
	Seq        int     `db:"seq_no" json:"seq"`
	QuestionID string  `db:"question_id" json:"question"`
	Correct    bool    `db:"is_correct" json:"-"`
	Evaluation string  `db:"evaluation_status" json:"-"`
	Mark       float64 `db:"mark" json:"mark"`
	Answered   bool    `db:"answered" json:"-"`
	MaxMark    float64 `db:"max_mark" json:"max"`
	Category   string  `db:"category_id" json:"category"`
	Difficulty string  `db:"difficulty" json:"difficulty"`
}

// Outcome is "right", "wrong", "skipped" or "pending".
func (x AttemptAnswer) Outcome() string {
	switch {
	case x.Evaluation == "Not Attempted" || (!x.Answered && x.Evaluation != "Done"):
		return "skipped"
	case x.Evaluation == "Pending":
		return "pending"
	case x.Correct || (x.Evaluation == "Done" && x.Mark > 0):
		return "right"
	}
	return "wrong"
}

// Answers are the answers of the attempt sub, in paper order.
func (a *Analysis) Answers(sub string) ([]AttemptAnswer, error) {
	out := []AttemptAnswer{}
	return out, a.sel(&out, "attempt-answers", sub)
}

// Messages counts the attempt sub's messages: chats by sender
// ("Candidate", "Proctor", "System"), "Warning" and "Critical".
func (a *Analysis) Messages(sub string) ([]Count, error) {
	out := []Count{}
	return out, a.sel(&out, "attempt-messages", sub)
}
