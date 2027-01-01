package core

import (
	"fmt"
	"time"
)

// Training emails: one when a training is assigned to a learner (directly
// or by a batch, a newcomer to the batch included), a reminder when it is
// due within TrainingReminderLead and one when it is overdue, none once the
// learner has completed it; and one when their completion runs out, to
// take it again. A background job sends them.

// TrainingReminderLead is how long before a training is due its learners
// who have not completed it are reminded.
const TrainingReminderLead = 3 * 24 * time.Hour

// trainingNotice is an email claimed for sending.
type trainingNotice struct {
	TrainingID string    `db:"training_id"`
	UserID     int64     `db:"user_id"`
	Kind       string    `db:"kind"`
	DueAt      time.Time `db:"due_at"`
}

var noticeTemplates = map[string]string{
	"Assigned":  TplTrainingAssigned,
	"Reminder":  TplTrainingReminder,
	"Overdue":   TplTrainingOverdue,
	"Due again": TplTrainingDueAgain,
}

// SendTrainingNotices queues up to limit training emails that are due and
// returns how many it claimed. Each is recorded before it is queued, so it
// is never sent twice; one that cannot be queued is logged and not tried
// again. A learner who gets the assigned email in the same pass as a
// reminder or an overdue notice (a newcomer to a batch near or past the due
// date) gets only the assigned one, which says when it is due.
func (c *Core) SendTrainingNotices(limit int) (int, error) {
	now := c.now()
	var due []trainingNotice
	if err := c.q.ClaimTrainingNotices.Select(&due, now, now.Add(TrainingReminderLead), limit); err != nil {
		return 0, err
	}
	assigned := map[string]bool{}
	for _, n := range due {
		if n.Kind == "Assigned" {
			assigned[fmt.Sprint(n.TrainingID, "/", n.UserID)] = true
		}
	}
	trainings := map[string]*Training{}
	for _, n := range due {
		if n.Kind != "Assigned" && assigned[fmt.Sprint(n.TrainingID, "/", n.UserID)] {
			continue
		}
		if err := c.sendTrainingNotice(trainings, n); err != nil {
			c.logf("core: training %s: %s email to user %d: %v", n.TrainingID, n.Kind, n.UserID, err)
		}
	}
	return len(due), nil
}

func (c *Core) sendTrainingNotice(trainings map[string]*Training, n trainingNotice) error {
	t, ok := trainings[n.TrainingID]
	if !ok {
		var err error
		if t, err = c.getTraining(n.TrainingID); err != nil {
			return err
		}
		trainings[n.TrainingID] = t
	}
	u, err := c.GetUser(n.UserID)
	if err != nil {
		return err
	}
	_, dueAt, err := c.assignedTo(t.ID, u.ID)
	if err != nil {
		return err
	}
	slides := fmt.Sprintf("%d slides", t.TotalSlides)
	if t.TotalSlides == 1 {
		slides = "1 slide"
	}
	data := map[string]any{
		"Name":         u.FullName,
		"TrainingName": t.Title,
		"Slides":       slides,
		"Minutes":      t.EstimatedMinutes,
		"Link":         c.opt.RootURL + "/training/" + t.ShortUUID,
		"DueDate":      "",
		"Done":         "",
		"ExpiredOn":    n.DueAt.In(c.Location()).Format("Mon, 2 Jan 2006"),
	}
	if dueAt != nil && n.Kind != "Due again" {
		data["DueDate"] = dueAt.In(c.Location()).Format("Mon, 2 Jan 2006")
	}
	if e, err := c.latestEnrolment(t.ID, u.ID); err != nil {
		return err
	} else if e != nil && e.Status != TrainingCompleted {
		var done int
		if err := c.q.CountDoneSlides.Get(&done, e.ID); err != nil {
			return err
		}
		if done > 0 {
			data["Done"] = fmt.Sprintf("%d of %d slides", done, t.TotalSlides)
		}
	}
	_, err = c.QueueTemplate(noticeTemplates[n.Kind], u.Email, data)
	return err
}
