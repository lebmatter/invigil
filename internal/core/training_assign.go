package core

import (
	"strings"
	"time"
)

// Assigning trainings. An assignment names a batch (its members now and
// later: membership is read when it is needed, never copied) or one person,
// with a due date or none. A learner assigned more than once is due by the
// earliest date.

// TrainingAssignment is one assignment of a training.
type TrainingAssignment struct {
	ID        int64      `db:"id" json:"id"`
	BatchID   *string    `db:"batch_id" json:"batch"`
	UserID    *int64     `db:"user_id" json:"user_id,omitempty"`
	UserName  string     `db:"user_name" json:"user_name,omitempty"`
	UserEmail string     `db:"user_email" json:"user_email,omitempty"`
	Members   int        `db:"members" json:"members"`
	DueAt     *time.Time `db:"due_at" json:"due_at"`
	CreatedAt time.Time  `db:"created_at" json:"created_at"`
}

// AssignInput assigns a training to batches and to people, by email.
type AssignInput struct {
	Training string
	Batches  []string
	Emails   []string
	// Due is a date ("2006-01-02"): the training is due by the end of that
	// day, in the site's time zone. "" is no date.
	Due string
}

// AssignResult says what an assignment did. Unknown are the emails of no
// account: people are never created by assigning.
type AssignResult struct {
	Assigned int      `json:"assigned"`
	Unknown  []string `json:"unknown"`
}

// maxAssignEmails bounds the people of one assignment.
const maxAssignEmails = 1000

// dueDate reads a due date as the end of that day in the site's zone.
func (c *Core) dueDate(s string) (*time.Time, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	d, err := time.ParseInLocation("2006-01-02", s, c.Location())
	if err != nil {
		return nil, Invalid("The due date must be a date (YYYY-MM-DD)")
	}
	end := d.AddDate(0, 0, 1).Add(-time.Second)
	if end.Before(c.now()) {
		return nil, Invalid("The due date has passed")
	}
	return &end, nil
}

// TrainingAssignments lists who a training is assigned to.
func (c *Core) TrainingAssignments(sc Scope, training string) ([]TrainingAssignment, error) {
	t, err := c.GetTraining(sc, training)
	if err != nil {
		return nil, err
	}
	out := []TrainingAssignment{}
	return out, c.q.QueryTrainingAssignments.Select(&out, t.ID)
}

// AssignTraining assigns a published training to batches and people. One
// already assigned gets the new due date.
func (c *Core) AssignTraining(sc Scope, in AssignInput) (*AssignResult, error) {
	t, err := c.GetTraining(sc, in.Training)
	if err != nil {
		return nil, err
	}
	if t.Status != TrainingPublished || t.Archived {
		return nil, Invalid("Publish the training before assigning it")
	}
	due, err := c.dueDate(in.Due)
	if err != nil {
		return nil, err
	}
	emails := dedupe(SplitEmails(strings.Join(in.Emails, "\n")))
	if len(emails) > maxAssignEmails {
		return nil, Invalid("Assign at most %d people at a time; use a batch for more", maxAssignEmails)
	}
	batches := dedupe(in.Batches)
	if len(batches) == 0 && len(emails) == 0 {
		return nil, Invalid("Choose a batch or people to assign it to")
	}
	for _, b := range batches {
		if _, err := c.GetBatch(sc, b); err != nil {
			return nil, err
		}
	}
	res := &AssignResult{Unknown: []string{}}
	var users []int64
	for _, e := range emails {
		u, err := c.GetUserByEmail(e)
		if err != nil {
			if ErrCode(err) == 404 {
				res.Unknown = append(res.Unknown, e)
				continue
			}
			return nil, err
		}
		users = append(users, u.ID)
	}
	var by *int64
	if sc.UserID != 0 {
		by = &sc.UserID
	}
	tr := c.track(KindTraining, "assign_training", t.ID)
	tr.always()
	for _, b := range batches {
		if _, err := c.q.AssignTrainingBatch.Exec(t.ID, b, due, by, c.now()); err != nil {
			return nil, err
		}
		res.Assigned++
	}
	for _, u := range users {
		if _, err := c.q.AssignTrainingUser.Exec(t.ID, u, due, by, c.now()); err != nil {
			return nil, err
		}
		res.Assigned++
	}
	tr.set("batches", batches)
	tr.set("people", len(users))
	if due != nil {
		tr.set("due", due.Format(time.RFC3339))
	}
	tr.done(nil)
	return res, nil
}

// UnassignTraining removes one assignment. What its learners have done is
// kept: they keep what they completed, and may finish what they started.
func (c *Core) UnassignTraining(sc Scope, training string, id int64) error {
	t, err := c.GetTraining(sc, training)
	if err != nil {
		return err
	}
	tr := c.track(KindTraining, "unassign_training", t.ID)
	tr.always()
	tr.set("assignment", id)
	err = execOne(c.q.DeleteTrainingAssignment, "Assignment", id, t.ID)
	tr.done(err)
	return err
}

// assignedTo reports whether a user is assigned a training, directly or by
// a batch, and by when (the earliest date; nil for none).
func (c *Core) assignedTo(training string, user int64) (bool, *time.Time, error) {
	var row struct {
		N   int        `db:"n"`
		Due *time.Time `db:"due_at"`
	}
	if err := c.q.TrainingAssignedTo.Get(&row, training, user); err != nil {
		return false, nil, err
	}
	return row.N > 0, row.Due, nil
}
