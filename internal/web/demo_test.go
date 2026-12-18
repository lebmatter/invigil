package web_test

import (
	"strings"
	"testing"
	"time"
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
	wantPage(t, "settings", e.admin.get("/admin/settings"), "Demo exams", "importDemoExam(d)", `href="/practice"`,
		"Demo quick quizzes", "importDemoQuiz(d)")
}

func TestPracticePage(t *testing.T) {
	s := newStudioEnv(t)

	if r := s.guest.get("/practice"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d %s", r.code, r.hdr.Get("Location"))
	}

	// Before the start: instructions, the permissions dialog and Start.
	r := s.cand.get("/practice")
	wantPage(t, "practice", r, "Practice: World Capitals Quiz", "This is a practice run", "practiceNote",
		"/static/js/practice.js", "var practicePaper =", `"practice":true`, `"submission_status":"Registered"`,
		`"enable_chat":true`, `"enable_video_proctoring":true`, "preExamModal", "quiz-btn",
		`id="chat-input"`, `id="webcam-stream"`, `"correct":`)
	wantNot(t, "practice", r, "screenCapture.js")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("practice page is cacheable")
	}

	// Under way: the exam page proper.
	r = s.cand.get("/practice?started=1")
	wantPage(t, "practice started", r, `"submission_status":"Started"`, "exam-timer", "/static/js/practice.js",
		`id="chat-input"`, `id="webcam-stream"`)
	wantNot(t, "practice started", r, "preExamModal")

	wantPage(t, "practice done", s.cand.get("/practice?done=1"), "Practice complete", `href="/practice"`)

	// The public exams page has it as a card, not as a link of its header.
	r = s.guest.get("/open-exams")
	wantPage(t, "open exams", r, `class="tile tile-practice"`, "<h3>Practice exam</h3>", `href="/practice">Log in to practise</a>`)
	wantNot(t, "open exams", r, `<a href="/practice">Practice exam</a>`)
	wantPage(t, "open exams, signed in", s.cand.get("/open-exams"), `href="/practice">Start practice</a>`)

	// Nothing was stored by opening the practice page.
	if n := len(arr(t, must(t, s.mgr.st("get_exams", map[string]any{})))); n != 0 {
		t.Fatalf("%d exams after the practice page", n)
	}

	// A real exam page never gets the practice script.
	sit := newSitting(t)
	clock.Advance(61 * time.Minute)
	r = sit.cand.get("/exam")
	wantPage(t, "exam", r, "examform.js")
	wantNot(t, "exam", r, "practice.js", "practicePaper", "practiceNote", `"practice":true`)
}
