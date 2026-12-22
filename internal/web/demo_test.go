package web_test

import (
	"strings"
	"testing"
)

func TestAdminDemoExams(t *testing.T) {
	e := newAdminEnv(t)

	list := arr(t, must(t, e.admin.ad("get_demo_exams", nil)))
	if len(list) != 2 {
		t.Fatalf("%d demo exams", len(list))
	}
	first := obj(t, list[0])
	if first["key"] != "world_capitals_quiz" || first["imported"] != false || first["question_type"] != "Mixed" {
		t.Fatalf("first demo exam: %v", first)
	}

	r := obj(t, must(t, e.admin.ad("import_demo_exam", map[string]any{"key": "world_capitals_quiz"})))
	if r["created"] != true || r["title"] != "World Capitals Quiz" {
		t.Fatalf("import: %v", r)
	}
	// Clicking import again adds nothing.
	again := obj(t, must(t, e.admin.ad("import_demo_exam", map[string]any{"key": "world_capitals_quiz"})))
	if again["created"] != false || again["name"] != r["name"] {
		t.Fatalf("second import: %v", again)
	}
	exams := arr(t, must(t, e.admin.st("get_exams", map[string]any{})))
	n := 0
	for _, x := range exams {
		if strings.HasPrefix(obj(t, x)["title"].(string), "World Capitals Quiz") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d World Capitals exams after two imports", n)
	}
	first = obj(t, arr(t, must(t, e.admin.ad("get_demo_exams", nil)))[0])
	if first["imported"] != true || first["exam"] != r["name"] {
		t.Fatalf("not marked imported: %v", first)
	}

	if r := e.admin.ad("import_demo_exam", map[string]any{"key": "nope"}); r.code != 404 {
		t.Fatalf("unknown demo exam: %d", r.code)
	}
	quizzes := arr(t, must(t, e.admin.ad("get_demo_quizzes", nil)))
	if len(quizzes) != 2 || obj(t, quizzes[1])["quiz_mode"] != "Kahoot" {
		t.Fatalf("demo quizzes: %v", quizzes)
	}
	q := obj(t, must(t, e.admin.ad("import_demo_quiz", map[string]any{"key": "quiz_kahoot"})))
	if q["created"] != true || q["title"] != "World Capitals Live Quiz" {
		t.Fatalf("quiz import: %v", q)
	}
	if again := obj(t, must(t, e.admin.ad("import_demo_quiz", map[string]any{"key": "quiz_kahoot"}))); again["created"] != false || again["name"] != q["name"] {
		t.Fatalf("second quiz import: %v", again)
	}
	if r := e.admin.ad("import_demo_quiz", map[string]any{"key": "nope"}); r.code != 404 {
		t.Fatalf("unknown demo quiz: %d", r.code)
	}
	wantPage(t, "settings", e.admin.get("/admin/settings"), "Demo exams", "importDemoExam(d)",
		"Demo quick quizzes", "importDemoQuiz(d)")
}
