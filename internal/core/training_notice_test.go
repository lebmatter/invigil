package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

func subjects(t *testing.T, c *core.Core, to string) []string {
	t.Helper()
	var out []string
	for _, m := range outboxTo(t, c, to) {
		out = append(out, m.Subject)
	}
	return out
}

func sendNotices(t *testing.T, c *core.Core) int {
	t.Helper()
	n, err := c.SendTrainingNotices(100)
	noErr(t, err)
	return n
}

func TestTrainingNotices(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	ann := learner(t, c, "ann@example.com")
	learner(t, c, "bob@example.com")
	_, err := c.CreateBatch(staff, "Sales", "")
	noErr(t, err)
	_, err = c.AddBatchUsers(staff, "Sales", []string{"bob@example.com"})
	noErr(t, err)
	tr := mkTraining(t, c, red, "Onboarding", nil)

	// Clock: 15 Jan 2026. Due 20 Jan: the reminder window opens on the 17th.
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Batches: []string{"Sales"},
		Emails: []string{"ann@example.com"}, Due: "2026-01-20"})
	noErr(t, err)
	if n := sendNotices(t, c); n != 2 {
		t.Fatalf("claimed %d, want the two assigned emails", n)
	}
	got := outboxTo(t, c, "ann@example.com")
	if len(got) != 1 || got[0].Subject != "New training: Onboarding" || !strings.Contains(got[0].Body, "/training/"+tr.ShortUUID) ||
		!strings.Contains(got[0].Body, "Tue, 20 Jan 2026") {
		t.Fatalf("assigned email: %+v", got)
	}
	if n := sendNotices(t, c); n != 0 {
		t.Fatalf("sent again: %d", n)
	}

	// Ann completes it: no reminder for her, one for Bob.
	for _, s := range tr.Slides {
		e := core.TrainingEvent{Slide: s.ID, Kind: "beat"}
		record(t, c, ann, tr.ShortUUID, e)
		for _, q := range s.Quiz {
			record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "answer", Quiz: q.ID, Answer: []int{2}})
		}
		switch s.Kind {
		case core.SlideYouTube:
			record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "video"})
		case core.SlideAcknowledge:
			record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "ack"})
		}
	}
	view, err := c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Status != core.TrainingCompleted {
		t.Fatalf("ann: %s", view.Status)
	}
	clock.Set(time.Date(2026, 1, 18, 9, 0, 0, 0, time.UTC))
	if n := sendNotices(t, c); n != 1 {
		t.Fatalf("reminders: %d", n)
	}
	if s := subjects(t, c, "bob@example.com"); len(s) != 2 || s[0] != "Reminder: Onboarding is due Tue, 20 Jan 2026" {
		t.Fatalf("bob: %v", s)
	}
	if len(outboxTo(t, c, "ann@example.com")) != 1 {
		t.Fatal("ann was reminded")
	}

	// Overdue, once.
	clock.Set(time.Date(2026, 1, 21, 9, 0, 0, 0, time.UTC))
	sendNotices(t, c)
	sendNotices(t, c)
	if s := subjects(t, c, "bob@example.com"); len(s) != 3 || s[0] != "Overdue: Onboarding" {
		t.Fatalf("bob overdue: %v", s)
	}

	// A new due date brings a new reminder; a newcomer near the date gets
	// only the assigned email.
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Batches: []string{"Sales"}, Due: "2026-01-23"})
	noErr(t, err)
	learner(t, c, "cy@example.com")
	_, err = c.AddBatchUsers(staff, "Sales", []string{"cy@example.com"})
	noErr(t, err)
	sendNotices(t, c)
	if s := subjects(t, c, "bob@example.com"); len(s) != 4 || !strings.HasPrefix(s[0], "Reminder: Onboarding is due Fri, 23 Jan") {
		t.Fatalf("bob after the new date: %v", s)
	}
	if s := subjects(t, c, "cy@example.com"); len(s) != 1 || s[0] != "New training: Onboarding" {
		t.Fatalf("newcomer: %v", s)
	}

	// Archived: nothing more.
	clock.Set(time.Date(2026, 1, 24, 9, 0, 0, 0, time.UTC))
	noErr(t, c.SetArchived(red, core.KindTraining, tr.ID, true))
	if n := sendNotices(t, c); n != 0 {
		t.Fatalf("archived training: %d", n)
	}
}

func TestTrainingProgress(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	blue := scopeOf(t, c, mkTeam(t, c, "blue"))
	ann := learner(t, c, "ann@example.com")
	learner(t, c, "=bob@example.com")
	self := learner(t, c, "sam@example.com")
	_, err := c.CreateBatch(staff, "=Sales", "")
	noErr(t, err)
	_, err = c.AddBatchUsers(staff, "=Sales", []string{"=bob@example.com", "ann@example.com"})
	noErr(t, err)
	tr := mkTraining(t, c, red, "Onboarding", func(in *core.TrainingInput) { in.SelfEnroll = fb(true) })
	agree := tr.Slides[2]
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Batches: []string{"=Sales"}, Emails: []string{"ann@example.com"}, Due: "2026-01-20"})
	noErr(t, err)

	record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: tr.Slides[0].ID, Kind: "beat"})
	_, err = c.OpenTraining(self, tr.ShortUUID)
	noErr(t, err)
	// Sam is self enrolled, in no particular order: the statement is fine.
	_, err = c.SaveTraining(red, core.TrainingInput{Name: tr.ID, Sequential: fb(false)})
	noErr(t, err)
	ack := core.TrainingEvent{Slide: agree.ID, Kind: "ack", IP: "10.0.0.9"}
	record(t, c, self, tr.ShortUUID, ack)

	_, err = c.GetTrainingProgress(blue, tr.ID)
	wantCode(t, err, 404)
	clock.Set(time.Date(2026, 1, 21, 9, 0, 0, 0, time.UTC))
	p, err := c.GetTrainingProgress(red, tr.ID)
	noErr(t, err)
	if p.Counts["learners"] != 3 || p.Counts["overdue"] != 2 || p.Counts[core.TrainingInProgress] != 2 ||
		p.Counts[core.TrainingNotStarted] != 1 || len(p.Statements) != 1 {
		t.Fatalf("counts: %+v", p)
	}
	byEmail := map[string]core.TrainingLearner{}
	for _, l := range p.Learners {
		byEmail[l.Email] = l
	}
	if a := byEmail["ann@example.com"]; !a.Direct || len(a.Batches) != 1 || !a.Overdue || a.Status != core.TrainingInProgress {
		t.Fatalf("ann: %+v", a)
	}
	if s := byEmail["sam@example.com"]; s.Assigned || s.Overdue || s.Acknowledged[agree.ID].IP != "10.0.0.9" {
		t.Fatalf("sam: %+v", s)
	}

	var seen int
	noErr(t, tdb.Get(&seen, `SELECT COUNT(*) FROM audit_log WHERE kind = 'access' AND action = 'view_progress' AND entity_id = $1`, tr.ID))
	if seen != 1 {
		t.Fatalf("%d access records", seen)
	}
	rows, err := c.TrainingProgressRows(red, tr.ID)
	noErr(t, err)
	if len(rows) != 4 || rows[0][len(rows[0])-1] != "Agree IP" {
		t.Fatalf("csv head: %v", rows[0])
	}
	for _, r := range rows[1:] {
		if r[1] == "'=bob@example.com" && r[3] == "'=Sales" {
			return
		}
	}
	t.Fatalf("formula-like cells are not quoted: %v", rows)
}
