package core_test

import (
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestMonitor(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	e := paper(t, c, "Watched", func(in *core.ExamInput) { in.Partner = sp("Acme") })
	s := mkSchedule(t, c, "Morning, live", e.ID, 1)

	// Nothing is live before it opens.
	live, err := c.MonitorLive(staff)
	noErr(t, err)
	if len(live) != 0 {
		t.Fatalf("live before opening: %+v", live)
	}
	clock.Advance(61 * time.Minute)

	// One passes, one fails, one sits with warnings, one has not started.
	answerAll(t, c, s.ID, "top@example.com", 2)
	answerAll(t, c, s.ID, "low@example.com", 0)
	mid, midID := enrol(t, c, s.ID, "mid@example.com")
	_, err = c.StartExam(mid, midID)
	noErr(t, err)
	for _, w := range []string{models.WarnTabChange, models.WarnTabChange, models.WarnNoFace} {
		noErr(t, c.PostMessage(mid, midID, "warning", models.MsgWarning, w))
	}
	q, err := c.PaperQuestion(mid, midID, 1)
	noErr(t, err)
	_, err = c.SubmitAnswer(mid, midID, q.Name, 1, "1", false)
	noErr(t, err)
	enrol(t, c, s.ID, "absent@example.com")

	// The schedule is live for staff and its partner, not for another.
	for name, sc := range map[string]core.Scope{"staff": staff, "acme": acme} {
		live, err := c.MonitorLive(sc)
		noErr(t, err)
		if len(live) != 1 || live[0].ID != s.ID || live[0].Sitting != 1 || live[0].Submitted != 2 || live[0].Warnings != 3 {
			t.Fatalf("%s live: %+v", name, live)
		}
	}
	if live, _ := c.MonitorLive(beta); len(live) != 0 {
		t.Fatalf("another partner's live: %+v", live)
	}

	m, err := c.MonitorSchedule(staff, s.ID)
	noErr(t, err)
	if m.Counts != (core.MonitorCounts{Registered: 4, NotStarted: 1, Sitting: 1, Submitted: 2}) {
		t.Fatalf("counts: %+v", m.Counts)
	}
	r := m.Results
	if r.Scored != 2 || r.Passed != 1 || r.Failed != 1 || r.PassRate != 50 || r.AvgScore != 1 || r.MaxScore != 2 || r.MinScore != 0 ||
		r.Distribution != [5]int{1, 0, 0, 0, 1} || r.AwaitingEvaluation != 0 {
		t.Fatalf("results: %+v", r)
	}
	if m.TotalMarks != 2 || m.PassPercentage != 50 || m.Schedule.Status != models.StatusOngoing {
		t.Fatalf("header: %d %v %s", m.TotalMarks, m.PassPercentage, m.Schedule.Status)
	}
	p := m.Proctoring
	if p == nil || p.Warnings != 3 || p.WarningsByType[models.WarnTabChange] != 2 || p.WarningsByType[models.WarnNoFace] != 1 || p.Flagged != 1 {
		t.Fatalf("proctoring: %+v", p)
	}
	// Those sitting come first, with their progress and time left.
	first := m.Candidates[0]
	if len(m.Candidates) != 4 || first.ID != midID || first.Answered != 1 || first.Questions != 2 || first.EndsAt == nil ||
		first.Warnings != 3 || first.Attention == nil || first.Away == nil {
		t.Fatalf("first candidate: %+v", first)
	}
	if want := s.StartDateTime.Add(60 * time.Minute); !first.EndsAt.Equal(want) {
		t.Fatalf("ends at %v, want %v", first.EndsAt, want)
	}
	if last := m.Candidates[3]; last.Status != models.SubRegistered || last.Attention != nil {
		t.Fatalf("last candidate: %+v", last)
	}

	// The partner sees the schedule without its proctoring figures.
	m, err = c.MonitorSchedule(acme, s.ID)
	noErr(t, err)
	if m.Proctoring != nil || m.Counts.Sitting != 1 || m.Results.Passed != 1 {
		t.Fatalf("partner's monitor: %+v", m)
	}
	for _, cd := range m.Candidates {
		if cd.Warnings != 0 || cd.Attention != nil || cd.Away != nil || cd.Distracted != nil {
			t.Fatalf("partner sees proctoring of %s: %+v", cd.Candidate, cd)
		}
	}

	_, err = c.MonitorSchedule(beta, s.ID)
	wantCode(t, err, 403)
	_, err = c.MonitorSchedule(staff, "nope")
	wantCode(t, err, 404)
}
