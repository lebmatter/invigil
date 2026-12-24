package core_test

import (
	"encoding/json"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func analyse(t *testing.T, c *core.Core, u *models.User, q core.AnalyseQuery) *core.Analysed {
	t.Helper()
	a, err := c.Analyse(u, q)
	noErr(t, err)
	return a
}

func kinds(a *core.Analysed) []string {
	out := []string{}
	for _, c := range a.Cards {
		out = append(out, c.Kind)
	}
	return out
}

// card returns a card's data as the page reads it (JSON).
func card(t *testing.T, a *core.Analysed, kind string) map[string]any {
	t.Helper()
	for _, c := range a.Cards {
		if c.Kind == kind {
			b, err := json.Marshal(c.Data)
			noErr(t, err)
			var m map[string]any
			noErr(t, json.Unmarshal(b, &m))
			return m
		}
	}
	t.Fatalf("no %s card in %v", kind, kinds(a))
	return nil
}

func cardList(t *testing.T, a *core.Analysed, kind string) []any {
	t.Helper()
	for _, c := range a.Cards {
		if c.Kind == kind {
			b, err := json.Marshal(c.Data)
			noErr(t, err)
			var l []any
			noErr(t, json.Unmarshal(b, &l))
			return l
		}
	}
	t.Fatalf("no %s card in %v", kind, kinds(a))
	return nil
}

func sameKinds(t *testing.T, who string, a *core.Analysed, want ...string) {
	t.Helper()
	got := kinds(a)
	if len(got) != len(want) {
		t.Fatalf("%s cards: %v, want %v", who, got, want)
	}
	for i := range got {
		if got[i] != want[i] {
			t.Fatalf("%s cards: %v, want %v", who, got, want)
		}
	}
}

// The cards of each level, for each role.
func TestAnalyseLevels(t *testing.T) {
	c, e, s1, _ := newAnalysed(t)
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	mgr := boss(t, c)
	mkPartner(t, c, "Acme")
	acme, err := c.GetUserByEmail("acme-user@example.com")
	noErr(t, err)

	// Every exam.
	a := analyse(t, c, admin, core.AnalyseQuery{})
	if a.Level != core.LevelAll || a.Period != "30d" || len(a.Exams) != 1 || a.Exams[0].ID != e.ID || len(a.Schedules) != 0 {
		t.Fatalf("admin, every exam: %+v", a)
	}
	sameKinds(t, "admin L0", a, "stats", "outcome", "funnel", "busiest", "rates", "ahead", "backlog", "alerts", "noisy", "load", "groups")
	if st := card(t, a, "stats"); st["candidates"] != float64(4) || st["passed"] != float64(3) || st["failed"] != float64(1) {
		t.Fatalf("stats: %v", st)
	}
	if b := cardList(t, a, "busiest"); len(b) != 1 || b[0].(map[string]any)["id"] != e.ID {
		t.Fatalf("busiest: %v", b)
	}
	// Four papers with a result is under the five a pass rate needs.
	if r := card(t, a, "rates"); len(r["hardest"].([]any)) != 0 || r["min"] != float64(5) {
		t.Fatalf("rates: %v", r)
	}
	if al := cardList(t, a, "alerts"); len(al) != 2 {
		t.Fatalf("alerts: %v", al)
	}
	if a := analyse(t, c, admin, core.AnalyseQuery{Period: "24h"}); a.Period != "24h" {
		t.Fatalf("period: %s", a.Period)
	}
	if a := analyse(t, c, admin, core.AnalyseQuery{Period: "1y"}); a.Period != "30d" {
		t.Fatalf("unknown period: %s", a.Period)
	}
	// A manager: no site-wide cards. A partner: no proctoring either.
	sameKinds(t, "manager L0", analyse(t, c, mgr, core.AnalyseQuery{}),
		"stats", "outcome", "funnel", "busiest", "rates", "ahead", "backlog", "alerts", "noisy")
	a = analyse(t, c, acme, core.AnalyseQuery{})
	sameKinds(t, "partner L0", a, "stats", "outcome", "funnel", "busiest", "rates", "ahead", "backlog")
	if len(a.Exams) != 0 || card(t, a, "stats")["candidates"] != float64(0) {
		t.Fatalf("partner sees another's exam: %+v", a)
	}

	// One exam.
	a = analyse(t, c, admin, core.AnalyseQuery{Exam: e.ID})
	if a.Level != core.LevelExam || a.ExamTitle != "Ranked" || len(a.Schedules) != 2 || a.TotalMarks != 2 {
		t.Fatalf("one exam: %+v", a)
	}
	sameKinds(t, "admin L1", a, "summary", "results", "funnel", "scores", "schedules", "durations",
		"hardest", "review", "questions", "categories", "difficulty", "alerts", "flagged", "attention")
	sum := card(t, a, "summary")
	if sum["submitted"] != float64(4) || sum["passed"] != float64(3) || sum["pass_rate"] != float64(75) ||
		sum["avg_score"] != 1.25 || sum["marked"] != float64(4) {
		t.Fatalf("summary: %v", sum)
	}
	// 0%, 50% and two at 100% (in the top tenth).
	if sc := card(t, a, "scores"); sc["marked"] != float64(4) || sc["bins"].([]any)[0] != float64(1) ||
		sc["bins"].([]any)[5] != float64(1) || sc["bins"].([]any)[9] != float64(2) {
		t.Fatalf("scores: %v", sc)
	}
	if f := cardList(t, a, "flagged"); len(f) != 1 || f[0].(map[string]any)["total"] != float64(3) ||
		f[0].(map[string]any)["schedule_id"] != s1.ID {
		t.Fatalf("flagged: %v", f)
	}
	if cats := cardList(t, a, "categories"); len(cats) != 1 {
		t.Fatalf("categories: %v", cats)
	}
	if p := card(t, a, "attention")["points"].([]any); len(p) != 4 {
		t.Fatalf("attention: %v", p)
	}
	sameKinds(t, "partner-less manager L1", analyse(t, c, mgr, core.AnalyseQuery{Exam: e.ID}), kinds(a)...)

	// One schedule.
	a = analyse(t, c, admin, core.AnalyseQuery{Exam: e.ID, Schedule: s1.ID})
	if a.Level != core.LevelSchedule || len(a.Candidates) != 3 {
		t.Fatalf("one schedule: %+v", a)
	}
	sameKinds(t, "admin L2", a, "summary", "results", "funnel", "scores", "ranking", "spread",
		"hardest", "review", "questions", "timeline", "alerts", "proctors", "evaluators", "attention")
	rank := cardList(t, a, "ranking")
	if len(rank) != 3 || rank[0].(map[string]any)["marks"] != float64(2) || rank[0].(map[string]any)["warnings"] == nil {
		t.Fatalf("ranking: %v", rank)
	}
	if tl := card(t, a, "timeline"); len(tl["detail"].([]any)) != 2 {
		t.Fatalf("timeline: %v", tl)
	}
	if sp := card(t, a, "spread"); len(sp["started"].([]any)) != 12 {
		t.Fatalf("spread: %v", sp)
	}

	// One candidate: mid, one right of two, with three warnings.
	var mid string
	for _, o := range a.Candidates {
		if o.Label == "Test User (mid@example.com)" {
			mid = o.ID
		}
	}
	if mid == "" {
		t.Fatalf("no mid in %+v", a.Candidates)
	}
	a = analyse(t, c, admin, core.AnalyseQuery{Exam: e.ID, Schedule: s1.ID, Candidate: mid})
	if a.Level != core.LevelCandidate || a.CandidateLabel != "Test User" {
		t.Fatalf("one candidate: %+v", a)
	}
	sameKinds(t, "admin L3", a, "result", "scores", "answers", "cohort", "timing", "timeline", "attention1", "gaze", "log")
	res := card(t, a, "result")
	// Of 2, 1 and 0: second, above one of three.
	if res["rank"] != float64(2) || res["of"] != float64(3) || res["percentile"] != 33.3 || res["percent"] != float64(50) {
		t.Fatalf("result: %v", res)
	}
	if m := card(t, a, "scores")["mark"]; m != float64(50) {
		t.Fatalf("mark: %v", m)
	}
	ans := cardList(t, a, "answers")
	if len(ans) != 2 || ans[0].(map[string]any)["outcome"] != "right" || ans[1].(map[string]any)["outcome"] != "skipped" {
		t.Fatalf("answers: %v", ans)
	}
	if co := cardList(t, a, "cohort"); len(co) != 1 || co[0].(map[string]any)["you"] != float64(100) {
		t.Fatalf("cohort: %v", co)
	}
	if lg := card(t, a, "log"); len(lg["counts"].([]any)) == 0 {
		t.Fatalf("log: %v", lg)
	}
	if tl := card(t, a, "timeline"); tl["totals"].([]any)[0] != float64(3) {
		t.Fatalf("candidate timeline: %v", tl)
	}
}

// A partner sees only their own exams, and no proctoring figures there.
func TestAnalysePartner(t *testing.T) {
	c := setup(t)
	acmeScope := mkPartner(t, c, "Acme")
	acme, err := c.GetUserByEmail("acme-user@example.com")
	noErr(t, err)
	other := mkPartner(t, c, "Other")
	_ = other
	mkCategory(t, c, acmeScope, "Acme cat")
	fill(t, c, acmeScope, "Acme cat", 2, 1)
	in := examIn("Acme exam", row("Acme cat", 2, 1))
	in.Partner = sp("Acme")
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	s := mkSchedule(t, c, "acme", e.ID, 1)
	_, id := enrol(t, c, s.ID, "z@example.com")
	theirs := paper(t, c, "Site exam", nil)

	a := analyse(t, c, acme, core.AnalyseQuery{})
	if len(a.Exams) != 1 || a.Exams[0].ID != e.ID {
		t.Fatalf("partner's exams: %+v", a.Exams)
	}
	a = analyse(t, c, acme, core.AnalyseQuery{Exam: e.ID, Schedule: s.ID})
	sameKinds(t, "partner L2", a, "summary", "results", "funnel", "scores", "ranking", "spread", "hardest", "review", "questions")
	if r := cardList(t, a, "ranking"); len(r) != 1 || r[0].(map[string]any)["warnings"] != nil || r[0].(map[string]any)["attention"] != nil {
		t.Fatalf("partner ranking: %v", r)
	}
	a = analyse(t, c, acme, core.AnalyseQuery{Exam: e.ID, Schedule: s.ID, Candidate: id})
	sameKinds(t, "partner L3", a, "result", "scores", "answers", "cohort", "timing")

	// Someone else's exam, a schedule of another exam, a candidate of
	// another schedule.
	_, err = c.Analyse(acme, core.AnalyseQuery{Exam: theirs.ID})
	wantCode(t, err, 403)
	_, err = c.Analyse(acme, core.AnalyseQuery{Exam: "nope"})
	wantCode(t, err, 404)
	other2 := mkSchedule(t, c, "site", theirs.ID, 1)
	_, err = c.Analyse(staffUser(t, c), core.AnalyseQuery{Exam: e.ID, Schedule: other2.ID})
	wantCode(t, err, 404)
	_, otherID := enrol(t, c, other2.ID, "y@example.com")
	_, err = c.Analyse(acme, core.AnalyseQuery{Exam: e.ID, Schedule: s.ID, Candidate: otherID})
	wantCode(t, err, 404)

	// Proctors, evaluators, candidates and strangers have no analysis.
	for _, u := range []*models.User{nil, mkUser(t, c, "p@example.com", models.RoleProctor),
		mkUser(t, c, "ev@example.com", models.RoleEvaluator), mustUser(t, c, sub(t, c, id).CandidateID)} {
		_, err := c.Analyse(u, core.AnalyseQuery{})
		wantCode(t, err, 403)
	}
}

func staffUser(t *testing.T, c *core.Core) *models.User {
	t.Helper()
	u, err := c.GetUserByEmail("root@example.com")
	if err != nil {
		u = mkUser(t, c, "root@example.com", models.RoleAdmin)
	}
	return u
}

// A team that shares only its results: the question cards stay out.
func TestAnalyseSharedResults(t *testing.T) {
	c := setup(t)
	aUser := mkTeam(t, c, "A")
	bUser := mkTeam(t, c, "B")
	e := paper(t, c, "Team A exam", func(in *core.ExamInput) { in.Team = sp("A") })
	s := mkSchedule(t, c, "a-run", e.ID, 1)

	_, err := c.Analyse(bUser, core.AnalyseQuery{Exam: e.ID})
	wantCode(t, err, 403)
	if a := analyse(t, c, bUser, core.AnalyseQuery{}); len(a.Exams) != 0 {
		t.Fatalf("B lists %+v", a.Exams)
	}
	sameKinds(t, "A L2", analyse(t, c, aUser, core.AnalyseQuery{Exam: e.ID, Schedule: s.ID}),
		"summary", "results", "funnel", "scores", "ranking", "spread", "hardest", "review", "questions",
		"timeline", "alerts", "proctors", "evaluators", "attention")

	_, err = c.UpdateTeam("A", core.TeamInput{ResultsVisibility: models.VisibleSelected, ResultsTeams: []string{"B"}})
	noErr(t, err)
	bUser = mustUser(t, c, bUser.ID)
	a := analyse(t, c, bUser, core.AnalyseQuery{Exam: e.ID, Schedule: s.ID})
	sameKinds(t, "B L2", a, "summary", "results", "funnel", "scores", "ranking", "spread",
		"timeline", "alerts", "proctors", "evaluators", "attention")
	if len(analyse(t, c, bUser, core.AnalyseQuery{}).Exams) != 1 {
		t.Fatal("B does not list the shared exam")
	}
}
