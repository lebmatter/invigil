package web_test

import (
	"fmt"
	"strings"
	"testing"
)

func TestStudioImportQuestions(t *testing.T) {
	s := newStudioEnv(t)
	must(t, s.mgr.st("create_category", map[string]any{"title": "Basics"}))

	csv := "question,option_1,option_2,correct\nQ1,a,b,1\nQ2,a,b,2\n"
	res := obj(t, must(t, s.mgr.st("import_questions", map[string]any{"category": "Basics", "csv": csv})))
	if res["created"].(float64) != 2 || res["failed"].(float64) != 0 {
		t.Fatalf("import: %v", res)
	}
	qs := arr(t, obj(t, must(t, s.mgr.st("get_category_questions", map[string]any{"category": "Basics"})))["questions"])
	if len(qs) != 2 {
		t.Fatalf("questions: %d", len(qs))
	}

	// A bad row is reported by line and nothing is saved.
	res = obj(t, must(t, s.mgr.st("import_questions", map[string]any{"category": "Basics", "csv": "question,option_1,option_2,correct\nQ3,a,b,1\nQ4,a,b,\n"})))
	fails := arr(t, res["failures"])
	if res["created"].(float64) != 0 || len(fails) != 1 || obj(t, fails[0])["line"].(float64) != 3 {
		t.Fatalf("bad import: %v", res)
	}

	// Another tenant cannot import into the category, nor can a candidate.
	if r := s.acme.st("import_questions", map[string]any{"category": "Basics", "csv": csv}); r.code != 403 {
		t.Errorf("partner: %d %s", r.code, r.body)
	}
	if r := s.cand.st("import_questions", map[string]any{"category": "Basics", "csv": csv}); r.code < 400 {
		t.Errorf("candidate: %d %s", r.code, r.body)
	}
}

// Every import modal links to a template the server serves.
func TestImportTemplatesServed(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	for path, want := range map[string]string{
		"/static/templates/questions.csv":   "question,type,mark",
		"/static/templates/users.csv":       "email,first_name,last_name,roles",
		"/static/templates/batch_users.csv": "email,first_name,last_name",
		"/static/templates/exam.json":       `"format_version"`,
	} {
		r := b.get(path)
		if r.code != 200 || !strings.Contains(r.body, want) {
			t.Errorf("%s: %d %.80s", path, r.code, r.body)
		}
	}
}

// The import history page: in the sidebar of those who import, with the
// dialogs each may open, and its API scoped to the caller.
func TestImportHistoryPage(t *testing.T) {
	s := newStudioEnv(t)
	must(t, s.mgr.st("create_category", map[string]any{"title": "Basics"}))
	must(t, s.mgr.st("import_questions", map[string]any{"category": "Basics", "csv": "question,option_1,option_2,correct\nQ,a,b,1\n", "filename": "q.csv"}))

	adm := s.adm()
	page := adm.get("/imports")
	wantPage(t, "imports (admin)", page, `data-app="imports"`, `href="/imports"`, "Bulk imports",
		`id="adminImportModal"`, `id="batchImportModal"`, `id="questionImportModal"`, `id="examImportModal"`, "#file-upload")

	page = s.mgr.get("/imports")
	wantPage(t, "imports (manager)", page, `href="/imports"`, `id="questionImportModal"`, `id="examImportModal"`)
	if strings.Contains(page.body, `id="adminImportModal"`) {
		t.Error("a manager is offered the admin's user import")
	}
	page = s.acme.get("/imports")
	wantPage(t, "imports (partner)", page, `id="batchImportModal"`)
	if strings.Contains(page.body, `id="examImportModal"`) || strings.Contains(page.body, `id="adminImportModal"`) {
		t.Error("a partner is offered staff imports")
	}
	if r := s.cand.get("/imports"); r.code == 200 && strings.Contains(r.body, "Bulk imports") {
		t.Error("a candidate sees the import page")
	}
	if strings.Contains(s.cand.get("/my-exams").body, `href="/imports"`) {
		t.Error("a candidate's sidebar links the import page")
	}

	// The manager sees their import; the partner sees none; the admin all.
	rows := arr(t, must(t, s.mgr.post("/api/imports/get_imports", map[string]any{})))
	if len(rows) != 1 || obj(t, rows[0])["filename"] != "q.csv" || obj(t, rows[0])["kind"] != "questions" {
		t.Fatalf("manager's history: %v", rows)
	}
	id := obj(t, rows[0])["id"]
	if got := arr(t, must(t, s.acme.post("/api/imports/get_imports", map[string]any{}))); len(got) != 0 {
		t.Errorf("partner's history: %v", got)
	}
	if got := arr(t, must(t, adm.post("/api/imports/get_imports", map[string]any{"kind": "questions"}))); len(got) != 1 {
		t.Errorf("admin's history: %v", got)
	}
	one := obj(t, must(t, s.mgr.post("/api/imports/get_import", map[string]any{"id": id})))
	if one["created"].(float64) != 1 || one["created_by_email"] != "mgr@example.com" {
		t.Errorf("detail: %v", one)
	}
	if r := s.acme.post("/api/imports/get_import", map[string]any{"id": id}); r.code != 404 {
		t.Errorf("partner reads the manager's import: %d", r.code)
	}
	// One import has an address of its own, on a tab; anything else is the
	// list, or the import's first tab.
	wantPage(t, "an import's failures", s.mgr.get(fmt.Sprintf("/imports/%v/failures", id)), `"item":"`, `"view":"failures"`, `id="import-page"`)
	for path, to := range map[string]string{
		"/imports/x":                         "/imports",
		"/imports/0":                         "/imports",
		fmt.Sprintf("/imports/%v/nope", id): fmt.Sprintf("/imports/%v", id),
	} {
		if r := s.mgr.get(path); r.code != 302 || r.hdr.Get("Location") != to {
			t.Errorf("%s: %d %q, want %q", path, r.code, r.hdr.Get("Location"), to)
		}
	}
	if r := s.guest.post("/api/imports/get_imports", map[string]any{}); r.code < 400 {
		t.Errorf("guest: %d", r.code)
	}
}
