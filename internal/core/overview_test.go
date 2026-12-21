package core_test

import (
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// period returns one period of an overview's activity.
func period(t *testing.T, h *core.StudioHome, key string) core.ActivityPeriod {
	t.Helper()
	for _, p := range h.Activity {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no period %q in %+v", key, h.Activity)
	return core.ActivityPeriod{}
}

func overview(t *testing.T, c *core.Core, u *models.User) *core.StudioHome {
	t.Helper()
	h, err := c.StudioOverview(u)
	noErr(t, err)
	return h
}

// The overview shows each user only what they may see: the site for an
// admin, a manager's exams, a partner's own, a proctor's own candidates.
func TestStudioOverviewScopes(t *testing.T) {
	w := newWatched(t)
	c := w.c
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	mgr := boss(t, c)
	idle := mkUser(t, c, "idle@example.com", models.RoleProctor)
	ev := mkUser(t, c, "ev@example.com", models.RoleEvaluator)
	acmeScope := mkPartner(t, c, "Acme")
	acme, err := c.GetUserByEmail("acme-user@example.com")
	noErr(t, err)

	// Candidates and strangers have no overview.
	for name, u := range map[string]*models.User{"candidate": w.a, "nobody": nil} {
		_, err := c.StudioOverview(u)
		wantCode(t, err, 403)
		_ = name
	}

	// Acme has an exam of its own, open now, with one candidate.
	// (Partners do not make exams; staff make one for them.)
	mkCategory(t, c, acmeScope, "Acme cat")
	fill(t, c, acmeScope, "Acme cat", 2, 1)
	in := examIn("Acme exam", row("Acme cat", 2, 1))
	in.Partner = sp("Acme")
	acmeExam, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	acmeSched, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "acme", Exam: acmeExam.ID, StartDateTime: sp(at(1))})
	noErr(t, err)
	enrol(t, c, acmeSched.ID, "z@example.com")

	// Both schedules open; a (p1's) and b (p2's) start.
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(w.a, w.aID)
	noErr(t, err)
	_, err = c.StartExam(w.b, w.bID)
	noErr(t, err)

	live := func(h *core.StudioHome) map[string]core.LiveSchedule {
		out := map[string]core.LiveSchedule{}
		for _, l := range h.Live {
			out[l.ID] = l
		}
		return out
	}

	// Admin: every schedule and every section of theirs.
	h := overview(t, c, admin)
	if !h.Admin || !h.Authoring || h.Proctoring || h.Evaluation || h.Assigned || h.ScopeLabel != "" ||
		len(h.Live) != 2 || h.Exams != 2 {
		t.Fatalf("admin: %+v", h)
	}
	if l := live(h)[w.s.ID]; l.Registered != 3 || l.Sitting != 2 || l.NotStarted != 1 || l.ExamTitle != "Watched" {
		t.Fatalf("admin live: %+v", l)
	}
	if a := period(t, h, "24h"); a.Candidates != 2 || a.Held != 2 {
		t.Fatalf("admin 24h: %+v", a)
	}
	// Admin charts: the busiest exams, drop-off, partners and teams, the
	// days ahead, load and backlog; no proctor's or evaluator's own.
	if a := period(t, h, "24h"); len(a.TopExams) != 1 || a.TopExams[0].Title != "Watched" || a.TopExams[0].Candidates != 2 ||
		a.Funnel == nil || a.Groups == nil {
		t.Fatalf("admin 24h charts: %+v", a)
	}
	if len(h.Ahead) != 14 || len(h.Load) != 24 || h.Backlog == nil || h.ProctorStats != nil || h.EvalStats != nil {
		t.Fatalf("admin charts: %+v", h)
	}

	// Manager (of no team, so of every exam of no team). Team narrowing is
	// in the teams tests.
	h = overview(t, c, mgr)
	if h.Admin || !h.Authoring || len(h.Live) != 2 || h.Exams != 2 {
		t.Fatalf("manager: %+v", h)
	}

	// Partner: only Acme's schedule and its numbers.
	h = overview(t, c, acme)
	if h.Admin || !h.Authoring || h.ScopeLabel != "For Acme" || len(h.Live) != 1 || h.Exams != 1 {
		t.Fatalf("partner: %+v", h)
	}
	if l := live(h)[acmeSched.ID]; l.Registered != 1 || l.NotStarted != 1 || l.Sitting != 0 {
		t.Fatalf("partner live: %+v", l)
	}
	if a := period(t, h, "24h"); a.Candidates != 0 || a.Held != 1 || len(a.TopExams) != 0 || a.Funnel == nil || a.Groups != nil {
		t.Fatalf("partner 24h: %+v", a)
	}
	// Load is site-wide: admins only.
	if len(h.Ahead) != 14 || h.Load != nil || h.Backlog == nil {
		t.Fatalf("partner charts: %+v", h)
	}

	// A proctor: their own candidates only, no authoring, no counts of others.
	h = overview(t, c, w.p1)
	if h.Admin || h.Authoring || !h.Proctoring || !h.Assigned || h.ScopeLabel != "Your assigned candidates" ||
		h.Exams != 0 || len(h.Live) != 1 {
		t.Fatalf("proctor: %+v", h)
	}
	if l := h.Live[0]; l.ID != w.s.ID || l.Registered != 2 || l.Sitting != 1 || l.NotStarted != 1 {
		t.Fatalf("proctor live: %+v", l)
	}
	if a := period(t, h, "24h"); a.Candidates != 1 || a.Held != 1 {
		t.Fatalf("proctor 24h: %+v", a)
	}
	if len(h.ProctorCards) != 1 {
		t.Fatalf("proctor cards: %+v", h.ProctorCards)
	}
	// Their own record; none of the authoring charts.
	if h.ProctorStats == nil || h.EvalStats != nil || h.Ahead != nil || h.Load != nil || h.Backlog != nil ||
		period(t, h, "24h").TopExams != nil {
		t.Fatalf("proctor charts: %+v", h)
	}
	if l := overview(t, c, w.p2).Live; len(l) != 1 || l[0].Registered != 1 || l[0].Sitting != 1 {
		t.Fatalf("other proctor live: %+v", l)
	}

	// A proctor with nobody assigned sees nothing at all.
	h = overview(t, c, idle)
	if len(h.Live) != 0 || len(h.ProctorCards) != 0 {
		t.Fatalf("idle proctor: %+v", h)
	}
	for _, p := range h.Activity {
		if p.Held+p.Candidates+p.Done+p.BarsMax != 0 {
			t.Fatalf("idle proctor counts %+v", p)
		}
	}

	// An evaluator: their section, no live board, nothing of anyone else's.
	h = overview(t, c, ev)
	if !h.Evaluation || h.Proctoring || h.Authoring || len(h.Live) != 0 || h.Pending != 0 {
		t.Fatalf("evaluator: %+v", h)
	}
	if a := period(t, h, "all"); a.Candidates != 0 || a.Held != 0 {
		t.Fatalf("evaluator all: %+v", a)
	}
	if h.EvalStats == nil || len(h.EvalStats.Throughput) != 14 || h.ProctorStats != nil {
		t.Fatalf("evaluator charts: %+v", h)
	}

	// Two days on: gone from the last 24 hours, still in the week and the
	// chart of all time.
	_, err = c.EndExam(w.a, w.aID)
	noErr(t, err)
	clock.Advance(48 * time.Hour)
	h = overview(t, c, admin)
	if a := period(t, h, "24h"); a.Candidates != 0 || a.Done != 0 {
		t.Fatalf("24h later: %+v", a)
	}
	week := period(t, h, "7d")
	if week.Candidates != 2 || week.Done < 1 || len(week.Bars) != 7 {
		t.Fatalf("7d later: %+v", week)
	}
	all := period(t, h, "all")
	if len(all.Bars) != 12 || all.Bars[11].Started != 2 || all.BarsMax != 2 || len(period(t, h, "24h").Bars) != 24 {
		t.Fatalf("all later: %+v", all)
	}
}

// The sidebar's admin counters count the whole site, for admins only.
func TestAdminCounts(t *testing.T) {
	w := newWatched(t)
	c := w.c
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	for _, u := range []*models.User{nil, w.a, w.p1, boss(t, c)} {
		_, err := c.AdminCounts(u)
		wantCode(t, err, 403)
	}
	mkPartner(t, c, "Acme")
	n, err := c.AdminCounts(admin)
	noErr(t, err)
	// newWatched: one exam, one schedule in an hour; users: 3 candidates,
	// 2 proctors, the manager, the admin and Acme's member.
	if n.Exams != 1 || n.Upcoming != 1 || n.Pending != 0 || n.Partners != 1 || n.Teams != 0 || n.Users != 8 {
		t.Fatalf("counts: %+v", n)
	}
}
