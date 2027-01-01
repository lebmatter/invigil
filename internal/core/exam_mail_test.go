package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// outboxTo is the mail queued for one address, newest first.
func outboxTo(t *testing.T, c *core.Core, to string) []core.OutboxMessage {
	t.Helper()
	list, _, err := c.QueryOutbox(core.OutboxFilter{Recipient: to}, 0, 0)
	noErr(t, err)
	out := []core.OutboxMessage{}
	for _, m := range list {
		full, err := c.GetOutboxMessage(m.ID)
		noErr(t, err)
		out = append(out, *full)
	}
	return out
}

// A candidate registered for a schedule is told, at bulk priority, with
// the exam's name, when it is in the site's time zone, how long it runs and
// where to go; registering again sends nothing more.
func TestExamAssignmentEmail(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	// Set, not left to the server's zone, which is UTC in CI.
	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{Timezone: "Asia/Kolkata"}}))
	e := mkExam(t, c, "Networking", "")
	s := mkSchedule(t, c, "sched", e.ID, 48)
	mkUser(t, c, "a@example.com", models.RoleCandidate)

	_, err := c.AddCandidates(staff, s.ID, []string{"a@example.com"}, "")
	noErr(t, err)
	mails := outboxTo(t, c, "a@example.com")
	if len(mails) != 1 {
		t.Fatalf("%d mails, want 1", len(mails))
	}
	m := mails[0]
	// The test clock is 2026-01-15 10:00 UTC; the site shows India time.
	if m.Priority != core.PriorityBulk || !strings.Contains(m.Subject, "Networking") {
		t.Fatalf("mail: %+v", m)
	}
	for _, want := range []string{"Sat, 17 Jan 2026", "15:30 IST", "Duration: 1 hour", "http://invigil.test/my-exams"} {
		if !strings.Contains(m.Body, want) {
			t.Errorf("body lacks %q: %s", want, m.Body)
		}
	}
	_, err = c.AddCandidates(staff, s.ID, []string{"a@example.com"}, "")
	noErr(t, err)
	if n := len(outboxTo(t, c, "a@example.com")); n != 1 {
		t.Fatalf("a second add sent %d mails", n)
	}

	// A flexible schedule says when it opens and by when to start.
	flex, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "flex", Exam: e.ID, StartDateTime: sp(at(24)),
		ScheduleType: sp(models.ScheduleFlexible), ScheduleExpireInDays: ip(3)})
	noErr(t, err)
	_, err = c.AddCandidates(staff, flex.ID, []string{"a@example.com"}, "")
	noErr(t, err)
	body := outboxTo(t, c, "a@example.com")[0].Body
	if !strings.Contains(body, "Opens: Fri, 16 Jan 2026, 15:30 IST") || !strings.Contains(body, "Start it by: Mon, 19 Jan 2026, 15:30 IST") {
		t.Fatalf("flexible body: %s", body)
	}
}

// remind runs the reminder job and returns who it reminded.
func remind(t *testing.T, c *core.Core) []string {
	t.Helper()
	before, _, err := c.QueryOutbox(core.OutboxFilter{}, 0, 200)
	noErr(t, err)
	n, err := c.SendExamReminders(100)
	noErr(t, err)
	after, _, err := c.QueryOutbox(core.OutboxFilter{}, 0, 200)
	noErr(t, err)
	out := []string{}
	for _, m := range after[:len(after)-len(before)] {
		if !strings.HasPrefix(m.Subject, "Reminder:") || m.Priority != core.PriorityUrgent {
			t.Fatalf("not a reminder: %+v", m)
		}
		out = append(out, m.Recipient)
	}
	if n != len(out) {
		t.Fatalf("reported %d reminders, queued %d", n, len(out))
	}
	return out
}

// Registered candidates are reminded once, about an hour before the start;
// not those who left, nor those who registered inside the hour, nor anyone
// on an archived schedule. A moved start reminds them again.
func TestExamReminders(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	e := mkExam(t, c, "Security", "")
	s := mkSchedule(t, c, "sched", e.ID, 3)
	for _, u := range []string{"stay@example.com", "gone@example.com", "late@example.com"} {
		mkUser(t, c, u, models.RoleCandidate)
	}
	_, err := c.AddCandidates(staff, s.ID, []string{"stay@example.com", "gone@example.com"}, "")
	noErr(t, err)
	_, err = tdb.Exec(`UPDATE submissions SET status = 'Registration Cancelled'
		WHERE schedule_id = $1 AND candidate_id = (SELECT id FROM users WHERE email = 'gone@example.com')`, s.ID)
	noErr(t, err)

	// Three hours out: nothing yet.
	if got := remind(t, c); len(got) != 0 {
		t.Fatalf("reminded 3 hours out: %v", got)
	}
	// 1h 55m before: within the hour? No; 59m before: yes.
	clock.Advance(65 * time.Minute)
	if got := remind(t, c); len(got) != 0 {
		t.Fatalf("reminded 1h55m out: %v", got)
	}
	clock.Advance(56 * time.Minute)
	// Registered now, inside the hour: the registration mail is enough.
	_, err = c.AddCandidates(staff, s.ID, []string{"late@example.com"}, "")
	noErr(t, err)
	if got := remind(t, c); strings.Join(got, " ") != "stay@example.com" {
		t.Fatalf("reminded: %v", got)
	}
	body := outboxTo(t, c, "stay@example.com")[0].Body
	if !strings.Contains(body, "starts in about an hour") || !strings.Contains(body, "Security") {
		t.Fatalf("reminder body: %s", body)
	}
	// Once only.
	if got := remind(t, c); len(got) != 0 {
		t.Fatalf("reminded twice: %v", got)
	}

	// Moved to tomorrow: reminded again an hour before the new start.
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, StartDateTime: sp(at(24))})
	noErr(t, err)
	if got := remind(t, c); len(got) != 0 {
		t.Fatalf("reminded a day out: %v", got)
	}
	clock.Advance(23*time.Hour + 30*time.Minute)
	got := remind(t, c)
	if strings.Join(got, ",") != "late@example.com,stay@example.com" && strings.Join(got, ",") != "stay@example.com,late@example.com" {
		t.Fatalf("after the move: %v", got)
	}

	// An archived schedule reminds nobody.
	s2 := mkSchedule(t, c, "sched2", e.ID, 0.5)
	clock.Advance(-time.Minute) // still before s2 starts
	_, err = c.AddCandidates(staff, s2.ID, []string{"stay@example.com"}, "")
	noErr(t, err)
	_, err = tdb.Exec(`UPDATE submissions SET reminder_sent_at = NULL WHERE schedule_id = $1`, s2.ID)
	noErr(t, err)
	_, err = tdb.Exec(`UPDATE schedules SET archived_at = NOW() WHERE id = $1`, s2.ID)
	noErr(t, err)
	if got := remind(t, c); len(got) != 0 {
		t.Fatalf("reminded on an archived schedule: %v", got)
	}
}
