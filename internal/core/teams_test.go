package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// mkTeam creates a team with one manager and returns the manager.
func mkTeam(t *testing.T, c *core.Core, name string) *models.User {
	t.Helper()
	_, err := c.CreateTeam(core.TeamInput{Name: name})
	noErr(t, err)
	u := mkUser(t, c, name+"-mgr@example.com")
	noErr(t, c.AddTeamManager(name, u.ID))
	return mustUser(t, c, u.ID)
}

// scopeOf reloads a user, so that a change to the teams is seen.
func scopeOf(t *testing.T, c *core.Core, u *models.User) core.Scope {
	t.Helper()
	sc, err := core.ScopeFor(mustUser(t, c, u.ID))
	noErr(t, err)
	return sc
}

func TestTeamsCRUD(t *testing.T) {
	c := setup(t)
	_, err := c.CreateTeam(core.TeamInput{Name: "  "})
	wantCode(t, err, 400)
	_, err = c.CreateTeam(core.TeamInput{Name: "x", QuestionsVisibility: "everyone"})
	wantCode(t, err, 400)
	// "selected" needs teams, and the teams must exist.
	_, err = c.CreateTeam(core.TeamInput{Name: "x", ResultsVisibility: models.VisibleSelected})
	wantCode(t, err, 400)
	_, err = c.CreateTeam(core.TeamInput{Name: "x", ResultsVisibility: models.VisibleSelected, ResultsTeams: []string{"ghost"}})
	wantCode(t, err, 400)

	tm, err := c.CreateTeam(core.TeamInput{Name: " Risk ", Description: " d "})
	noErr(t, err)
	if tm.ID != "Risk" || tm.Description != "d" || tm.QuestionsVisibility != models.VisibleTeam || tm.ResultsVisibility != models.VisibleTeam {
		t.Fatalf("team: %+v", tm)
	}
	_, err = c.CreateTeam(core.TeamInput{Name: "Risk"})
	wantCode(t, err, 409)
	_, err = c.CreateTeam(core.TeamInput{Name: "Ops"})
	noErr(t, err)

	// A team is never listed as sharing with itself; the list only counts
	// when the visibility is "selected".
	tm, err = c.UpdateTeam("Risk", core.TeamInput{
		QuestionsVisibility: models.VisibleSelected, QuestionsTeams: []string{"Ops", "Risk", "Ops"},
		ResultsVisibility: models.VisibleAll, ResultsTeams: []string{"Ops"},
	})
	noErr(t, err)
	if len(tm.QuestionsTeams) != 1 || tm.QuestionsTeams[0] != "Ops" || len(tm.ResultsTeams) != 0 || tm.ResultsVisibility != models.VisibleAll {
		t.Fatalf("updated: %+v", tm)
	}
	_, err = c.UpdateTeam("nope", core.TeamInput{})
	wantCode(t, err, 404)

	// Managers: added by the admin, given the manager role, in many teams.
	u := mkUser(t, c, "m@example.com", models.RoleCandidate)
	noErr(t, c.AddTeamManager("Risk", u.ID))
	noErr(t, c.AddTeamManager("Ops", u.ID))
	wantCode(t, c.AddTeamManager("Risk", u.ID), 409)
	wantCode(t, c.AddTeamManager("nope", u.ID), 404)
	wantCode(t, c.AddTeamManager("Risk", 99999), 404)
	u = mustUser(t, c, u.ID)
	if !u.HasRole(models.RoleManager) || len(u.Teams) != 2 || u.Teams[0] != "Ops" {
		t.Fatalf("manager: roles %v teams %v", u.Roles, u.Teams)
	}
	ms, err := c.TeamManagers("Risk")
	noErr(t, err)
	if len(ms) != 1 || ms[0].Name != "m@example.com" {
		t.Fatalf("managers: %+v", ms)
	}
	list, err := c.QueryTeams()
	noErr(t, err)
	if len(list) != 2 || list[1].ID != "Risk" || list[1].ManagerCount != 1 {
		t.Fatalf("teams: %+v", list)
	}
	noErr(t, c.RemoveTeamManager("Ops", u.ID))
	wantCode(t, c.RemoveTeamManager("Ops", u.ID), 404)

	// A team that owns content stays; an empty one goes.
	_, err = c.CreateCategory(staff, "Risk cat", sp("Risk"))
	noErr(t, err)
	wantCode(t, c.DeleteTeam("Risk"), 409)
	noErr(t, c.DeleteTeam("Ops"))
	wantCode(t, c.DeleteTeam("Ops"), 404)
	// The team it shared with is gone from the list.
	tm, err = c.GetTeam("Risk")
	noErr(t, err)
	if len(tm.QuestionsTeams) != 0 || tm.CategoryCount != 1 {
		t.Fatalf("after delete: %+v", tm)
	}
}

func TestTeamQuestionIsolationAndSharing(t *testing.T) {
	c := setup(t)
	a := scopeOf(t, c, mkTeam(t, c, "A"))
	bUser := mkTeam(t, c, "B")
	b := scopeOf(t, c, bUser)
	loose := scopeOf(t, c, mkUser(t, c, "loose@example.com", models.RoleManager))

	// What a manager creates lands in their team.
	cat, err := c.CreateCategory(a, "A cat", nil)
	noErr(t, err)
	if cat.TeamID == nil || *cat.TeamID != "A" {
		t.Fatalf("category team: %v", cat.TeamID)
	}
	fill(t, c, a, "A cat", 2, 1)
	// A manager cannot file under a team they do not manage.
	_, err = c.CreateCategory(b, "Sneaky", sp("A"))
	wantCode(t, err, 403)
	// Content of no team is open to every manager.
	mkCategory(t, c, staff, "Common")
	fill(t, c, staff, "Common", 2, 1)

	names := func(sc core.Scope) map[string]string {
		list, err := c.QueryCategories(sc, "", 0, core.Live)
		noErr(t, err)
		out := map[string]string{}
		for _, x := range list {
			out[x.ID] = x.Access
		}
		return out
	}
	if got := names(a); got["A cat"] != models.AccessManage || got["Common"] != models.AccessManage {
		t.Fatalf("A sees %v", got)
	}
	for _, sc := range []core.Scope{b, loose} {
		if got := names(sc); len(got) != 1 || got["Common"] != models.AccessManage {
			t.Fatalf("outsider sees %v", got)
		}
		_, err = c.CategoryQuestions(sc, "A cat")
		wantCode(t, err, 403)
		_, err = c.SaveExam(sc, "", examIn("Stolen", row("A cat", 1, 1)))
		wantCode(t, err, 403)
		bd, err := c.QuestionBreakdown(sc)
		noErr(t, err)
		if len(bd) != 1 || bd[0].Category != "Common" {
			t.Fatalf("breakdown: %+v", bd)
		}
	}
	if got := names(staff); len(got) != 2 {
		t.Fatalf("admin sees %v", got)
	}

	// Shared with selected teams: B may read and use, not change.
	_, err = c.UpdateTeam("A", core.TeamInput{QuestionsVisibility: models.VisibleSelected, QuestionsTeams: []string{"B"}})
	noErr(t, err)
	b = scopeOf(t, c, bUser)
	if got := names(b); got["A cat"] != models.AccessView {
		t.Fatalf("B sees %v", got)
	}
	qs, err := c.CategoryQuestions(b, "A cat")
	noErr(t, err)
	if len(qs) != 2 {
		t.Fatalf("B reads %d questions", len(qs))
	}
	_, err = c.CreateQuestion(b, choiceQ("A cat", "intruder", 1))
	wantCode(t, err, 403)
	_, err = c.UpdateQuestion(b, qs[0].ID, core.QuestionInput{Question: sp("changed")})
	wantCode(t, err, 403)
	wantCode(t, c.DeleteQuestion(b, qs[0].ID), 403)
	wantCode(t, c.DeleteCategory(b, "A cat"), 403)
	_, err = c.SetCategoryTeam(b, "A cat", "B")
	wantCode(t, err, 403)
	e, err := c.SaveExam(b, "", examIn("Borrowed", row("A cat", 2, 1)))
	noErr(t, err)
	if e.TeamID == nil || *e.TeamID != "B" || e.TotalQuestions != 2 {
		t.Fatalf("exam: team %v, %d questions", e.TeamID, e.TotalQuestions)
	}
	// The team with no share still sees nothing.
	if got := names(loose); len(got) != 1 {
		t.Fatalf("loose sees %v", got)
	}

	// Shared with every team: managers of any team, but not one with none.
	_, err = c.UpdateTeam("A", core.TeamInput{QuestionsVisibility: models.VisibleAll})
	noErr(t, err)
	_, err = c.CreateTeam(core.TeamInput{Name: "C"})
	noErr(t, err)
	cu := mkUser(t, c, "c@example.com")
	noErr(t, c.AddTeamManager("C", cu.ID))
	if got := names(scopeOf(t, c, cu)); got["A cat"] != models.AccessView {
		t.Fatalf("C sees %v", got)
	}
	if got := names(loose); len(got) != 1 {
		t.Fatalf("loose sees %v", got)
	}

	// Back to the team only.
	_, err = c.UpdateTeam("A", core.TeamInput{})
	noErr(t, err)
	if got := names(scopeOf(t, c, bUser)); len(got) != 1 {
		t.Fatalf("B sees %v after unsharing", got)
	}

	// Moving a category: a manager within their teams, an admin anywhere.
	_, err = c.SetCategoryTeam(a, "A cat", "B")
	wantCode(t, err, 403)
	_, err = c.SetCategoryTeam(a, "A cat", "")
	wantCode(t, err, 403)
	_, err = c.SetCategoryTeam(staff, "A cat", "ghost")
	wantCode(t, err, 400)
	moved, err := c.SetCategoryTeam(staff, "A cat", "B")
	noErr(t, err)
	if *moved.TeamID != "B" {
		t.Fatalf("moved to %v", moved.TeamID)
	}
	_, err = c.CategoryQuestions(a, "A cat")
	wantCode(t, err, 403)
	// A manager may take an open category into their own team.
	moved, err = c.SetCategoryTeam(a, "Common", "A")
	noErr(t, err)
	if *moved.TeamID != "A" {
		t.Fatalf("claimed for %v", moved.TeamID)
	}
}

func TestTeamExamIsolationAndResultSharing(t *testing.T) {
	c := setup(t)
	aUser := mkTeam(t, c, "A")
	a := scopeOf(t, c, aUser)
	bUser := mkTeam(t, c, "B")
	b := scopeOf(t, c, bUser)

	mkCategory(t, c, a, "A bank")
	fill(t, c, a, "A bank", 2, 1)
	e, err := c.SaveExam(a, "", examIn("A exam", row("A bank", 2, 1)))
	noErr(t, err)
	if e.TeamID == nil || *e.TeamID != "A" {
		t.Fatalf("exam team: %v", e.TeamID)
	}
	s, err := c.SaveSchedule(a, core.ScheduleInput{ScheduleName: "a-run", Exam: e.ID, StartDateTime: sp(at(1))})
	noErr(t, err)
	clock.Advance(61 * time.Minute)
	cand, id := sit(t, c, s.ID, "cand@example.com")
	_, err = c.EndExam(cand, id)
	noErr(t, err)

	exams := func(sc core.Scope) map[string]string {
		list, err := c.QueryExams(sc, "", 0, core.Live)
		noErr(t, err)
		out := map[string]string{}
		for _, x := range list {
			out[x.ID] = x.Access
		}
		return out
	}
	if got := exams(a); got[e.ID] != models.AccessManage {
		t.Fatalf("A sees %v", got)
	}

	// The other team sees none of it.
	outsider := func(sc core.Scope, u *models.User) {
		t.Helper()
		_, err := c.GetExam(sc, e.ID)
		wantCode(t, err, 403)
		_, err = c.SaveExam(sc, e.ID, core.ExamInput{Title: sp("Mine now")})
		wantCode(t, err, 403)
		_, err = c.DuplicateExam(sc, e.ID)
		wantCode(t, err, 403)
		_, err = c.ExportExam(sc, e.ID)
		wantCode(t, err, 403)
		wantCode(t, c.DeleteExam(sc, e.ID), 403)
		_, err = c.GetSchedule(sc, s.ID)
		wantCode(t, err, 403)
		_, err = c.SaveSchedule(sc, core.ScheduleInput{ScheduleName: "b-run", Exam: e.ID, StartDateTime: sp(at(30))})
		wantCode(t, err, 403)
		wantCode(t, c.DeleteSchedule(sc, s.ID), 403)
		_, err = c.AddCandidates(sc, s.ID, []string{"x@example.com"}, "")
		wantCode(t, err, 403)
		_, err = c.IssueCertificates(sc, s.ID)
		wantCode(t, err, 403)
		_, err = c.Reassign(sc, id, "", "")
		wantCode(t, err, 403)
		// Staff operations on the schedule and its papers.
		_, err = c.TerminateSchedule(u, s.ID, s.ID)
		wantCode(t, err, 403)
		_, err = c.RecomputeSchedule(u, s.ID)
		wantCode(t, err, 403)
		_, err = c.ExportAnswers(u, s.ID)
		wantCode(t, err, 403)
		_, err = c.ScheduleBoard(u, s.ID)
		wantCode(t, err, 403)
		_, err = c.SubmissionDetail(u, id)
		wantCode(t, err, 403)
		_, err = c.GrantExtraTime(u, id, 5)
		wantCode(t, err, 403)
		_, err = c.EvaluationAnswers(u, id)
		wantCode(t, err, 403)
	}
	outsider(b, bUser)
	noResults := func(sc core.Scope, u *models.User) {
		t.Helper()
		if got := exams(sc); len(got) != 0 {
			t.Fatalf("outsider lists %v", got)
		}
		_, err := c.ViewExam(sc, e.ID)
		wantCode(t, err, 403)
		_, err = c.ScheduleCandidates(sc, s.ID)
		wantCode(t, err, 403)
		_, err = c.AnalyticsSummary(sc, e.ID, "")
		wantCode(t, err, 403)
		_, err = c.ExportResults(u, s.ID)
		wantCode(t, err, 403)
		_, err = c.Result(u, id)
		wantCode(t, err, 403)
		_, err = c.Leaderboard(u, id)
		wantCode(t, err, 403)
		list, err := c.ViewSchedules(sc, "")
		noErr(t, err)
		if len(list) != 0 {
			t.Fatalf("outsider lists %d schedules", len(list))
		}
		o, err := c.StudioOverview(u)
		noErr(t, err)
		if o.Upcoming != 0 || len(o.Live) != 0 || o.Exams != 0 {
			t.Fatalf("outsider overview: %+v", o)
		}
		for _, p := range o.Activity {
			if p.Held+p.Candidates+p.Done+p.BarsMax != 0 {
				t.Fatalf("outsider counts another team's exams: %+v", p)
			}
		}
	}
	noResults(b, bUser)

	// The team's own manager and the admin have all of it.
	_, err = c.ScheduleBoard(aUser, s.ID)
	noErr(t, err)
	_, err = c.SubmissionDetail(aUser, id)
	noErr(t, err)
	rows, err := c.ExportResults(aUser, s.ID)
	noErr(t, err)
	if len(rows) != 2 {
		t.Fatalf("own export: %v", rows)
	}
	o, err := c.StudioOverview(aUser)
	noErr(t, err)
	if all := period(t, o, "all"); all.Candidates != 1 || all.BarsMax != 1 {
		t.Fatalf("own overview counts %+v", all)
	}
	if got := exams(staff); got[e.ID] != models.AccessManage {
		t.Fatalf("admin sees %v", got)
	}

	// Results shared with B: B reads the results, and still changes nothing.
	_, err = c.UpdateTeam("A", core.TeamInput{ResultsVisibility: models.VisibleSelected, ResultsTeams: []string{"B"}})
	noErr(t, err)
	bUser = mustUser(t, c, bUser.ID)
	b = scopeOf(t, c, bUser)
	if got := exams(b); got[e.ID] != models.AccessView {
		t.Fatalf("B sees %v", got)
	}
	v, err := c.ViewExam(b, e.ID)
	noErr(t, err)
	if v.Access != models.AccessView {
		t.Fatalf("access: %q", v.Access)
	}
	list, err := c.ViewSchedules(b, e.ID)
	noErr(t, err)
	if len(list) != 1 {
		t.Fatalf("B lists %d schedules", len(list))
	}
	// Not in B's own lists (calendar, dashboard), which are for running exams.
	own, err := c.QuerySchedules(b, "")
	noErr(t, err)
	if len(own) != 0 {
		t.Fatalf("B's own schedules: %d", len(own))
	}
	cands, err := c.ScheduleCandidates(b, s.ID)
	noErr(t, err)
	if len(cands) != 1 {
		t.Fatalf("B reads %d candidates", len(cands))
	}
	sum, err := c.AnalyticsSummary(b, e.ID, "")
	noErr(t, err)
	if sum == nil {
		t.Fatal("no summary")
	}
	rows, err = c.ExportResults(bUser, s.ID)
	noErr(t, err)
	if len(rows) != 2 {
		t.Fatalf("shared export: %v", rows)
	}
	_, err = c.Result(bUser, id)
	noErr(t, err)
	// The questions were not shared: the question statistics stay empty.
	stats, err := c.AnalyticsQuestions(b, e.ID, "")
	noErr(t, err)
	if len(stats) != 0 {
		t.Fatalf("B reads %d question stats without the questions", len(stats))
	}
	own2, err := c.AnalyticsQuestions(a, e.ID, "")
	noErr(t, err)
	if len(own2) != 2 {
		t.Fatalf("A reads %d question stats", len(own2))
	}
	outsider(b, bUser)

	// Unshared again.
	_, err = c.UpdateTeam("A", core.TeamInput{})
	noErr(t, err)
	bUser = mustUser(t, c, bUser.ID)
	noResults(scopeOf(t, c, bUser), bUser)

	// Moving the exam: a manager only into a team of theirs.
	_, err = c.SaveExam(a, e.ID, core.ExamInput{Team: sp("B")})
	wantCode(t, err, 403)
	_, err = c.SaveExam(a, e.ID, core.ExamInput{Team: sp("")})
	wantCode(t, err, 403)
	_, err = c.SaveExam(staff, e.ID, core.ExamInput{Team: sp("ghost")})
	wantCode(t, err, 400)
	moved, err := c.SaveExam(staff, e.ID, core.ExamInput{Team: sp("B")})
	noErr(t, err)
	if *moved.TeamID != "B" {
		t.Fatalf("moved to %v", moved.TeamID)
	}
	_, err = c.GetExam(a, e.ID)
	wantCode(t, err, 403)
	_, err = c.GetExam(scopeOf(t, c, bUser), e.ID)
	noErr(t, err)
	// A copy stays in the team; the team cannot be deleted under its exams.
	dup, err := c.DuplicateExam(staff, e.ID)
	noErr(t, err)
	if dup.TeamID == nil || *dup.TeamID != "B" {
		t.Fatalf("copy team: %v", dup.TeamID)
	}
	wantCode(t, c.DeleteTeam("B"), 409)
}

// A manager of several teams picks the team; the first is the default.
func TestManagerOfSeveralTeams(t *testing.T) {
	c := setup(t)
	u := mkTeam(t, c, "A")
	_, err := c.CreateTeam(core.TeamInput{Name: "B"})
	noErr(t, err)
	noErr(t, c.AddTeamManager("B", u.ID))
	sc := scopeOf(t, c, u)

	first, err := c.CreateCategory(sc, "Default", nil)
	noErr(t, err)
	second, err := c.CreateCategory(sc, "Chosen", sp("B"))
	noErr(t, err)
	// "No team" is not theirs to choose: it falls back to the default.
	third, err := c.CreateCategory(sc, "Blank", sp(""))
	noErr(t, err)
	if *first.TeamID != "A" || *second.TeamID != "B" || *third.TeamID != "A" {
		t.Fatalf("teams: %v %v %v", *first.TeamID, *second.TeamID, *third.TeamID)
	}
	fill(t, c, sc, "Chosen", 1, 1)
	in := examIn("Theirs", row("Chosen", 1, 1))
	in.Team = sp("B")
	e, err := c.SaveExam(sc, "", in)
	noErr(t, err)
	e, err = c.SaveExam(sc, e.ID, core.ExamInput{Team: sp("A")})
	noErr(t, err)
	if *e.TeamID != "A" {
		t.Fatalf("exam team: %v", *e.TeamID)
	}
	// Saving without naming a team leaves it where it is.
	e, err = c.SaveExam(sc, e.ID, core.ExamInput{Title: sp("Renamed")})
	noErr(t, err)
	if *e.TeamID != "A" {
		t.Fatalf("exam team after edit: %v", *e.TeamID)
	}
	// An admin may file under any team or none.
	e, err = c.SaveExam(staff, e.ID, core.ExamInput{Team: sp("")})
	noErr(t, err)
	if e.TeamID != nil {
		t.Fatalf("exam team: %v", *e.TeamID)
	}
}

// An API token's scope is its team alone: no content of no team, no other
// team's shared content, whoever its user is.
func TestStrictTeamScope(t *testing.T) {
	c := setup(t)
	am := mkTeam(t, c, "A")
	a := scopeOf(t, c, am)
	b := scopeOf(t, c, mkTeam(t, c, "B"))
	// B shares its questions and results with everyone.
	_, err := c.UpdateTeam("B", core.TeamInput{QuestionsVisibility: models.VisibleAll, ResultsVisibility: models.VisibleAll})
	noErr(t, err)
	a = scopeOf(t, c, am)

	mkCategory(t, c, a, "A cat")
	fill(t, c, a, "A cat", 2, 1)
	mkCategory(t, c, b, "B cat")
	fill(t, c, b, "B cat", 2, 1)
	mkCategory(t, c, staff, "Common")
	fill(t, c, staff, "Common", 2, 1)
	_, err = c.SaveExam(a, "", examIn("A exam", row("A cat", 1, 1)))
	noErr(t, err)
	_, err = c.SaveExam(b, "", examIn("B exam", row("B cat", 1, 1)))
	noErr(t, err)
	_, err = c.SaveExam(staff, "", examIn("Common exam", row("Common", 1, 1)))
	noErr(t, err)

	cats := func(sc core.Scope) []string {
		list, err := c.QueryCategories(sc, "", 0, core.Live)
		noErr(t, err)
		var out []string
		for _, x := range list {
			out = append(out, x.ID)
		}
		return out
	}
	exams := func(sc core.Scope) []string {
		list, err := c.QueryExams(sc, "", 0, core.Live)
		noErr(t, err)
		var out []string
		for _, x := range list {
			out = append(out, x.Title)
		}
		return out
	}
	// The manager's own scope sees all three.
	if got := cats(a); len(got) != 3 {
		t.Fatalf("A's own scope sees %v", got)
	}

	// The token scope, for the manager and for an admin alike.
	for _, u := range []*models.User{am, mkUser(t, c, "admin@example.com", models.RoleAdmin)} {
		s := core.TeamScope("A", u.ID)
		got := strings.Join(cats(s), ",")
		if !strings.Contains(got, "A cat") || strings.Contains(got, "B cat") || strings.Contains(got, "Common") {
			t.Fatalf("strict scope sees categories %v", got)
		}
		if got := exams(s); len(got) != 1 || got[0] != "A exam" {
			t.Fatalf("strict scope sees exams %v", got)
		}
		bd, err := c.QuestionBreakdown(s)
		noErr(t, err)
		for _, x := range bd {
			if x.Category != "A cat" {
				t.Fatalf("breakdown: %+v", bd)
			}
		}
		for _, cat := range []string{"B cat", "Common"} {
			_, err = c.CategoryQuestions(s, cat)
			wantCode(t, err, 403)
			_, err = c.CreateQuestion(s, choiceQ(cat, "intruder", 1))
			wantCode(t, err, 403)
		}
		_, err = c.SaveExam(s, "", examIn("Borrowed", row("B cat", 1, 1)))
		wantCode(t, err, 403)
		// New content lands in the team; it cannot leave it.
		cat, err := c.CreateCategory(s, "New "+u.Email, nil)
		noErr(t, err)
		if cat.TeamID == nil || *cat.TeamID != "A" {
			t.Fatalf("new category team %v", cat.TeamID)
		}
		_, err = c.CreateCategory(s, "Teamless "+u.Email, sp(""))
		noErr(t, err)
		_, err = c.SetCategoryTeam(s, cat.ID, "")
		wantCode(t, err, 403)
		_, err = c.SetCategoryTeam(s, cat.ID, "B")
		wantCode(t, err, 403)
	}
}
