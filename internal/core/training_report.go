package core

import (
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"
)

// The progress of a training's learners, for the staff who may change it:
// everyone it is assigned to and everyone who has started it, where each
// stands, and the statements they acknowledged (when, and from where).

// TrainingLearner is a learner's standing in a training.
type TrainingLearner struct {
	UserID      int64          `db:"user_id" json:"user_id"`
	FullName    string         `db:"full_name" json:"full_name"`
	Email       string         `db:"email" json:"email"`
	Assigned    bool           `db:"assigned" json:"assigned"`
	Direct      bool           `db:"direct" json:"direct"`
	Batches     pq.StringArray `db:"batches" json:"batches"`
	DueAt       *time.Time     `db:"due_at" json:"due_at"`
	Status      string         `db:"status" json:"status"`
	Attempt     int            `db:"attempt" json:"attempt"`
	StartedAt   *time.Time     `db:"started_at" json:"started_at"`
	CompletedAt *time.Time     `db:"completed_at" json:"completed_at"`
	ExpiresAt   *time.Time     `db:"expires_at" json:"expires_at"`
	LastActive  *time.Time     `db:"last_active" json:"last_active"`
	SlidesDone  int            `db:"slides_done" json:"slides_done"`
	Seconds     int            `db:"seconds" json:"seconds"`
	Overdue     bool           `db:"-" json:"overdue"`
	Expired     bool           `db:"-" json:"expired"`
	// Acknowledged is when each statement slide was acknowledged, by slide.
	Acknowledged map[string]Acknowledgement `db:"-" json:"acknowledged"`
}

// Acknowledgement is when and from where a learner acknowledged a
// statement.
type Acknowledgement struct {
	At time.Time `db:"acknowledged_at" json:"at"`
	IP string    `db:"acknowledged_ip" json:"ip"`
}

// TrainingProgress is where a training's learners stand.
type TrainingProgress struct {
	Name       string            `json:"name"`
	Title      string            `json:"title"`
	Total      int               `json:"total"`
	Statements []StatementSlide  `json:"statements"`
	Counts     map[string]int    `json:"counts"`
	Learners   []TrainingLearner `json:"learners"`
}

// StatementSlide is a slide learners acknowledge.
type StatementSlide struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// GetTrainingProgress is where the learners of a training stand.
func (c *Core) GetTrainingProgress(sc Scope, name string) (out *TrainingProgress, err error) {
	defer func() { c.accessed(err, KindTraining, "view_progress", name) }()
	t, err := c.GetTraining(sc, name)
	if err != nil {
		return nil, err
	}
	out = &TrainingProgress{Name: t.ID, Title: t.Title, Total: t.TotalSlides, Statements: []StatementSlide{},
		Learners: []TrainingLearner{},
		Counts:   map[string]int{"learners": 0, TrainingCompleted: 0, TrainingInProgress: 0, TrainingNotStarted: 0, "overdue": 0}}
	for i, s := range t.Slides {
		if s.Kind == SlideAcknowledge {
			title := s.Title
			if title == "" {
				title = "Slide " + strconv.Itoa(i+1)
			}
			out.Statements = append(out.Statements, StatementSlide{ID: s.ID, Title: title})
		}
	}
	if err := c.q.QueryTrainingProgress.Select(&out.Learners, t.ID); err != nil {
		return nil, err
	}
	var acks []struct {
		UserID  int64  `db:"user_id"`
		SlideID string `db:"slide_id"`
		Acknowledgement
	}
	if err := c.q.TrainingAcknowledgements.Select(&acks, t.ID); err != nil {
		return nil, err
	}
	byUser := map[int64]map[string]Acknowledgement{}
	for _, a := range acks {
		if byUser[a.UserID] == nil {
			byUser[a.UserID] = map[string]Acknowledgement{}
		}
		byUser[a.UserID][a.SlideID] = a.Acknowledgement
	}
	now := c.now()
	for i := range out.Learners {
		l := &out.Learners[i]
		l.Acknowledged = byUser[l.UserID]
		if l.Acknowledged == nil {
			l.Acknowledged = map[string]Acknowledgement{}
		}
		if l.Status == "" {
			l.Status = TrainingNotStarted
		}
		if l.Status == TrainingCompleted && l.ExpiresAt != nil && !l.ExpiresAt.After(now) {
			l.Status, l.Expired = TrainingNotStarted, true
		}
		l.Overdue = l.DueAt != nil && l.DueAt.Before(now) && l.Status != TrainingCompleted && !l.Expired && l.Attempt <= 1
		out.Counts["learners"]++
		out.Counts[l.Status]++
		if l.Overdue {
			out.Counts["overdue"]++
		}
	}
	return out, nil
}

// TrainingProgressRows is the progress of a training as rows for a CSV
// download, header first.
func (c *Core) TrainingProgressRows(sc Scope, name string) ([][]string, error) {
	p, err := c.GetTrainingProgress(sc, name)
	if err != nil {
		return nil, err
	}
	head := []string{"Name", "Email", "Assigned", "Batches", "Due", "Status", "Overdue", "Attempt",
		"Slides done", "Slides", "Minutes spent", "Started", "Completed", "Valid until"}
	for _, s := range p.Statements {
		head = append(head, csvCell(s.Title)+" acknowledged", csvCell(s.Title)+" IP")
	}
	rows := [][]string{head}
	yes := func(b bool) string {
		if b {
			return "Yes"
		}
		return "No"
	}
	for _, l := range p.Learners {
		row := []string{csvCell(l.FullName), csvCell(l.Email), yes(l.Assigned), csvCell(strings.Join(l.Batches, "; ")), csvTime(l.DueAt),
			l.Status, yes(l.Overdue), strconv.Itoa(l.Attempt), strconv.Itoa(l.SlidesDone), strconv.Itoa(p.Total),
			strconv.Itoa((l.Seconds + 59) / 60), csvTime(l.StartedAt), csvTime(l.CompletedAt), csvTime(l.ExpiresAt)}
		for _, s := range p.Statements {
			if a, ok := l.Acknowledged[s.ID]; ok {
				row = append(row, csvTime(&a.At), csvCell(a.IP))
			} else {
				row = append(row, "", "")
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}
