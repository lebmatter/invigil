package web_test

import (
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
