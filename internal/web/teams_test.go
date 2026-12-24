package web_test

import (
	"strings"
	"testing"
)

func names(t *testing.T, v any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	for _, x := range arr(t, v) {
		m := obj(t, x)
		out[m["name"].(string)] = m
	}
	return out
}

// The admin sets teams up; managers then see their own team's exams and
// questions, and what another team shares with theirs.
func TestExamTeams(t *testing.T) {
	e := newAdminEnv(t)
	wantPage(t, "teams tab", e.admin.get("/admin/teams"), `tab: "teams"`, `href="/admin/teams"`)

	// Teams, with their visibility.
	tm := obj(t, must(t, e.admin.ad("save_team", map[string]any{"team_name": "Risk", "description": "Risk desk"})))
	if tm["name"] != "Risk" || tm["questions_visibility"] != "team" || tm["results_visibility"] != "team" {
		t.Fatalf("created: %v", tm)
	}
	must(t, e.admin.ad("save_team", map[string]any{"team_name": "Ops"}))
	for name, body := range map[string]map[string]any{
		"no name":         {"team_name": " "},
		"duplicate":       {"team_name": "Risk"},
		"bad visibility":  {"team_name": "X", "questions_visibility": "public"},
		"nobody selected": {"team_name": "X", "results_visibility": "selected"},
		"unknown shared":  {"team_name": "X", "results_visibility": "selected", "results_teams": []string{"Ghost"}},
		"unknown saved":   {"name": "Nope"},
	} {
		if r := e.admin.ad("save_team", body); r.code < 400 || r.code >= 500 {
			t.Errorf("save_team with %s: %d %s", name, r.code, r.body)
		}
	}
	if n := len(arr(t, must(t, e.admin.ad("get_teams", map[string]any{})))); n != 2 {
		t.Fatalf("teams: %d", n)
	}

	// Managers: adding grants the manager role.
	e.user("risk@example.com", pw)
	opsUser := e.user("ops@example.com", pw)
	must(t, e.admin.ad("add_team_manager", map[string]any{"team": "Risk", "email": "risk@example.com"}))
	must(t, e.admin.ad("add_team_manager", map[string]any{"team": "Ops", "email": "ops@example.com"}))
	if r := e.admin.ad("add_team_manager", map[string]any{"team": "Risk", "email": "risk@example.com"}); r.code != 409 {
		t.Fatalf("added twice: %d", r.code)
	}
	if r := e.admin.ad("add_team_manager", map[string]any{"team": "Risk", "email": "ghost@example.com"}); r.code != 404 {
		t.Fatalf("unknown manager: %d", r.code)
	}
	if r := e.admin.ad("get_team_managers", map[string]any{"team": "Nope"}); r.code != 404 {
		t.Fatalf("unknown team: %d", r.code)
	}
	ms := arr(t, must(t, e.admin.ad("get_team_managers", map[string]any{"team": "Risk"})))
	if len(ms) != 1 || obj(t, ms[0])["name"] != "risk@example.com" {
		t.Fatalf("managers: %v", ms)
	}
	risk, ops := e.login("risk@example.com", pw), e.login("ops@example.com", pw)
	r := risk.get("/studio/exams")
	wantPage(t, "team manager's studio", r, `"teams":["Risk"]`, `"isAdmin":false`)

	// What Risk creates is Risk's.
	seed(t, risk, "Risk bank", 2)
	payload := map[string]any{
		"title": "Risk exam", "duration": "30", "pass_percentage": 50, "question_type": "Choices", "description": "<p>d</p>",
		"select_questions": []map[string]any{{"question_category": "Risk bank", "no_of_questions": "2", "mark_per_question": 1}},
	}
	exam := obj(t, must(t, risk.st("save_exam", map[string]any{"data": jsonStr(payload)})))
	if exam["team"] != "Risk" {
		t.Fatalf("exam team: %v", exam["team"])
	}
	name := exam["name"].(string)
	start := clock.Now().Add(-30 * 24 * 60 * 60 * 1e9).Local().Format("2006-01-02 15:04:05")
	sched := obj(t, must(t, risk.st("save_schedule", map[string]any{"data": jsonStr(map[string]any{
		"exam": name, "schedule_name": "risk-run", "start_date_time": start, "schedule_type": "Fixed"})})))["name"].(string)

	// Ops sees none of it, in lists or by name.
	if got := names(t, must(t, ops.st("get_exams", map[string]any{}))); len(got) != 0 {
		t.Fatalf("ops lists exams: %v", got)
	}
	if strings.Contains(ops.get("/studio/questions").body, "Risk bank") {
		t.Fatal("ops's studio page carries Risk's category")
	}
	denied := map[string]resp{
		"exam detail":   ops.st("get_exam_detail", map[string]any{"name": name}),
		"schedules":     ops.st("get_exam_schedules", map[string]any{"exam": name}),
		"candidates":    ops.st("get_schedule_candidates", map[string]any{"schedule": sched}),
		"questions":     ops.st("get_category_questions", map[string]any{"category": "Risk bank"}),
		"delete exam":   ops.st("delete_exam", map[string]any{"name": name}),
		"delete sched":  ops.st("delete_schedule", map[string]any{"name": sched}),
		"delete cat":    ops.st("delete_category", map[string]any{"name": "Risk bank"}),
		"move cat":      ops.st("set_category_team", map[string]any{"name": "Risk bank", "team": "Ops"}),
		"new cat there": ops.st("create_category", map[string]any{"title": "Planted", "team": "Risk"}),
		"export exam":   ops.get("/api/studio/export_exam?name=" + name),
		"results csv":   ops.get("/api/studio/export_results?schedule=" + sched),
		"analytics":     ops.post("/api/analytics/get_exam_summary", map[string]any{"exam_name": name}),
	}
	for what, r := range denied {
		if r.code != 403 {
			t.Errorf("ops: %s: %d %s", what, r.code, r.body)
		}
	}
	// The admin sees everything, and can file under any team.
	if got := names(t, must(t, e.admin.st("get_exams", map[string]any{}))); got[name] == nil {
		t.Fatalf("admin lists %v", got)
	}
	wantPage(t, "admin's studio", e.admin.get("/studio/exams"), `"teams":["Ops","Risk"]`, `"isAdmin":true`)

	// Risk shares its results with Ops: Ops reads them, changes nothing.
	must(t, e.admin.ad("save_team", map[string]any{"name": "Risk", "description": "Risk desk",
		"results_visibility": "selected", "results_teams": []string{"Ops"}}))
	got := names(t, must(t, ops.st("get_exams", map[string]any{})))
	if got[name] == nil || got[name]["access"] != "view" {
		t.Fatalf("ops lists %v", got)
	}
	must(t, ops.st("get_exam_schedules", map[string]any{"exam": name}))
	must(t, ops.st("get_schedule_candidates", map[string]any{"schedule": sched}))
	must(t, ops.post("/api/analytics/get_exam_summary", map[string]any{"exam_name": name}))
	if r := ops.get("/api/studio/export_results?schedule=" + sched); r.code != 200 {
		t.Fatalf("shared results csv: %d %s", r.code, r.body)
	}
	if r := ops.get("/exam-analytics?exam=" + name); r.code != 200 || !strings.Contains(r.body, "Risk exam") {
		t.Fatalf("shared analytics page: %d", r.code)
	}
	for what, r := range map[string]resp{
		"exam detail": ops.st("get_exam_detail", map[string]any{"name": name}),
		"delete exam": ops.st("delete_exam", map[string]any{"name": name}),
		"questions":   ops.st("get_category_questions", map[string]any{"category": "Risk bank"}),
		"export exam": ops.get("/api/studio/export_exam?name=" + name),
	} {
		if r.code != 403 {
			t.Errorf("ops with results shared: %s: %d", what, r.code)
		}
	}

	// Risk shares its questions with every team: Ops reads and uses them.
	must(t, e.admin.ad("save_team", map[string]any{"name": "Risk", "questions_visibility": "all"}))
	if r := ops.st("get_exam_schedules", map[string]any{"exam": name}); r.code != 403 {
		t.Fatalf("results are no longer shared, yet: %d", r.code)
	}
	if n := len(arr(t, obj(t, must(t, ops.st("get_category_questions", map[string]any{"category": "Risk bank"})))["questions"])); n != 2 {
		t.Fatalf("ops reads %d shared questions", n)
	}
	if !strings.Contains(ops.get("/studio/questions").body, `"access":"view"`) {
		t.Fatal("the shared category is not marked read-only")
	}
	if r := ops.st("delete_category", map[string]any{"name": "Risk bank"}); r.code != 403 {
		t.Fatalf("ops deletes a shared category: %d", r.code)
	}
	payload["title"] = "Ops exam"
	mine := obj(t, must(t, ops.st("save_exam", map[string]any{"data": jsonStr(payload)})))
	if mine["team"] != "Ops" {
		t.Fatalf("ops exam team: %v", mine["team"])
	}

	// A team with content cannot be deleted; an emptied one can.
	if r := e.admin.ad("delete_team", map[string]any{"team": "Risk"}); r.code != 409 {
		t.Fatalf("deleted a team with content: %d", r.code)
	}
	must(t, e.admin.st("delete_exam", map[string]any{"name": mine["name"]}))
	must(t, e.admin.ad("remove_team_manager", map[string]any{"team": "Ops", "user": opsUser.ID}))
	must(t, e.admin.ad("delete_team", map[string]any{"team": "Ops"}))
	if r := e.admin.ad("delete_team", map[string]any{"team": "Ops"}); r.code != 404 {
		t.Fatalf("deleted twice: %d", r.code)
	}
}
