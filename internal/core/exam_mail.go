package core

import (
	"fmt"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Exam emails: the one a candidate gets when they are registered for a
// schedule (TplExamAssignment), however that happens, and the reminder an
// hour before it starts (TplExamReminder), sent by a background job.

// ReminderLead is how long before a schedule starts its candidates are
// reminded.
const ReminderLead = time.Hour

// examMailData are the values of the exam emails: the exam, when it is in
// the site's time zone, how long it runs, and where to go.
func (c *Core) examMailData(s *models.Schedule, u *models.User) map[string]any {
	loc := c.Location()
	start := s.StartDateTime.Time.In(loc)
	data := map[string]any{
		"Name":      u.FullName,
		"ExamName":  s.ExamTitle,
		"ExamDate":  start.Format("Mon, 2 Jan 2006"),
		"ExamTime":  start.Format("15:04 MST"),
		"Duration":  durationText(s.Duration),
		"Flexible":  s.ScheduleType == models.ScheduleFlexible,
		"LoginLink": c.opt.RootURL + "/my-exams",
	}
	if s.ScheduleType == models.ScheduleFlexible {
		// The last moment an attempt can start, which still has the full
		// duration to run.
		data["ClosesAt"] = start.AddDate(0, 0, s.ScheduleExpireInDays).Format("Mon, 2 Jan 2006, 15:04 MST")
	}
	return data
}

// durationText writes minutes as "90 minutes" or "2 hours".
func durationText(minutes int) string {
	switch {
	case minutes == 60:
		return "1 hour"
	case minutes > 0 && minutes%60 == 0:
		return fmt.Sprintf("%d hours", minutes/60)
	case minutes == 1:
		return "1 minute"
	}
	return fmt.Sprintf("%d minutes", minutes)
}

// sendExamAssignment emails a candidate who was just registered for s.
// Registered within the reminder's hour, they get no reminder as well.
func (c *Core) sendExamAssignment(s *models.Schedule, userID int64) error {
	u, err := c.GetUser(userID)
	if err != nil {
		return err
	}
	now := c.now()
	if !s.StartDateTime.Time.After(now.Add(ReminderLead)) {
		if _, err := c.q.SkipExamReminder.Exec(s.ID, userID, now); err != nil {
			return err
		}
	}
	_, err = c.QueueTemplate(TplExamAssignment, u.Email, c.examMailData(s, u))
	return err
}

// SendExamReminders queues the reminder for up to limit candidates whose
// exam starts within the next hour, and returns how many it queued. Each is
// marked before its email is queued, so a reminder is never sent twice; one
// whose email cannot be queued is logged and not tried again.
func (c *Core) SendExamReminders(limit int) (int, error) {
	now := c.now()
	var due []struct {
		ID         string `db:"id"`
		ScheduleID string `db:"schedule_id"`
		Candidate  int64  `db:"candidate_id"`
	}
	if err := c.q.ClaimExamReminders.Select(&due, now, now.Add(ReminderLead), limit); err != nil {
		return 0, err
	}
	schedules := map[string]*models.Schedule{}
	sent := 0
	for _, d := range due {
		s, ok := schedules[d.ScheduleID]
		if !ok {
			var err error
			if s, err = c.getSchedule(d.ScheduleID); err != nil {
				return sent, err
			}
			schedules[d.ScheduleID] = s
		}
		u, err := c.GetUser(d.Candidate)
		if err == nil {
			_, err = c.QueueTemplate(TplExamReminder, u.Email, c.examMailData(s, u))
		}
		if err != nil {
			c.logf("core: exam reminder for submission %s: %v", d.ID, err)
			continue
		}
		sent++
	}
	return sent, nil
}
