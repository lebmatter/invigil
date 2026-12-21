package web_test

import (
	"os"
	"strings"
	"testing"
	"time"
)

func (b *browser) ev(fn string, body any) resp { return b.post("/api/evaluate/"+fn, body) }

// essayEnv is a submitted paper of two written answers (5 marks each, pass
// at 5 of 10) with an evaluator assigned.
type essayEnv struct {
	*studioEnv
	sched, sub string
	ev         *browser
	questions  []string
}

func newEssayEnv(t *testing.T) *essayEnv {
	t.Helper()
	e := &essayEnv{studioEnv: newStudioEnv(t)}
	must(t, e.mgr.st("create_category", map[string]any{"title": "Written"}))
	qs := []map[string]any{}
	for _, text := range []string{"Explain TCP", "Explain UDP"} {
		qs = append(qs, map[string]any{"question": "<p>" + text + "</p>", "category": "Written", "type": "User Input",
			"mark": 5, "difficulty": "Simple", "_existing": false, "possible_answers": []string{"an answer"}})
	}
	must(t, e.mgr.st("save_questions", map[string]any{"questions": jsonStr(qs)}))
	exam := obj(t, must(t, e.mgr.st("save_exam", map[string]any{"data": jsonStr(map[string]any{
		"title": "Essay", "exam_mode": "Exam", "duration": 30, "pass_percentage": 50, "question_type": "User Input",
		"show_result":      "After Exam Submission",
		"select_questions": []map[string]any{{"question_category": "Written", "no_of_questions": 2, "mark_per_question": 5}},
	})})))["name"].(string)
	e.sched = e.mkSchedule("Essay sitting", exam, 1)
	e.user("ev@example.com", pw)
	must(t, e.mgr.st("set_schedule_examiners", map[string]any{"schedule": e.sched,
		"examiners": []map[string]any{{"examiner": "ev@example.com", "can_proctor": false, "can_evaluate": true}}}))
	must(t, e.mgr.st("add_candidates_to_schedule", map[string]any{"schedule_name": e.sched, "emails": "cand@example.com"}))
	row := arr(t, must(t, e.mgr.st("get_schedule_candidates", map[string]any{"schedule": e.sched})))[0].(map[string]any)
	e.sub = row["name"].(string)
	e.ev = e.login("ev@example.com", pw)

	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": e.sub}
	must(t, e.cand.sub("start_exam", me))
	for seq := 1; seq <= 2; seq++ {
		q := obj(t, must(t, e.cand.sub("get_question", map[string]any{"exam_submission": e.sub, "qsno": seq})))
		e.questions = append(e.questions, q["name"].(string))
		must(t, e.cand.sub("submit_question_response", map[string]any{"exam_submission": e.sub, "qs_name": q["name"],
			"answer": `<img src=x onerror=alert(1)> my answer`, "markdflater": 0}))
	}
	must(t, e.cand.sub("end_exam", me))
	return e
}

func TestEvaluatePage(t *testing.T) {
	e := newEssayEnv(t)
	id := map[string]any{"submission_id": e.sub}

	// Evaluators and staff only.
	if r := e.guest.get("/evaluate"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	for name, b := range map[string]*browser{"candidate": e.cand, "partner": e.acme} {
		if r := b.get("/evaluate"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("%s opens /evaluate: %d", name, r.code)
		}
		for _, fn := range []string{"get_submission_details", "save_marks", "finish_evaluation"} {
			body := map[string]any{"submission_id": e.sub, "question_id": e.questions[0], "marks": 5}
			if r := b.ev(fn, body); r.code != 403 {
				t.Errorf("%s calls evaluate.%s: %d", name, fn, r.code)
			}
		}
	}

	// The candidate's own result waits for the evaluation.
	wantPage(t, "result before evaluation", e.cand.get("/exam/"+e.sub), "Result Pending", "Evaluation pending")

	r := e.ev.get("/evaluate")
	wantPage(t, "evaluate", r, `"submission_id":"`+e.sub+`"`, `"title":"Essay"`, `"candidate_name":"Candidate 1"`,
		"/static/js/evaluate.js", "/static/js/api-utils.js", "/static/css/evaluate-page.css")
	// Blind marking: the page does not name the candidate.
	wantNot(t, "evaluate", r, "cand@example.com", "No evaluations pending")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("evaluate page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}
	// The overview's queue: the paper, waiting under a day, reaches the
	// page as data; candidates are not named.
	r = e.ev.get("/studio")
	wantPage(t, "overview queue", r, `id="evaluation"`, `id="evalQueue"`, `<span class="count">1</span>`, `"fresh":1,"mid":0,"old":0`)
	wantNot(t, "overview queue", r, "cand@example.com")
	// The admin's sidebar counts the paper as work waiting.
	wantPage(t, "admin sidebar", e.adm().get("/studio"), `Submissions<span class="nav-count due" title="Awaiting evaluation">1</span>`)

	d := obj(t, must(t, e.ev.ev("get_submission_details", id)))
	answers := arr(t, d["answers"])
	if d["success"] != true || len(answers) != 2 {
		t.Fatalf("details: %v", d)
	}
	a := answers[0].(map[string]any)
	if a["question_type"] != "User Input" || a["max_marks"] != float64(5) || a["evaluation_status"] != "Pending" ||
		a["exam_question"] != e.questions[0] || a["question"] != "<p>Explain TCP</p>" && a["question"] != "<p>Explain UDP</p>" {
		t.Fatalf("answer: %v", a)
	}

	// Bad input, as the page could send it.
	for name, body := range map[string]map[string]any{
		"no submission":  {"question_id": e.questions[0], "marks": 1},
		"no marks":       {"submission_id": e.sub, "question_id": e.questions[0]},
		"empty marks":    {"submission_id": e.sub, "question_id": e.questions[0], "marks": ""},
		"text for marks": {"submission_id": e.sub, "question_id": e.questions[0], "marks": "lots"},
		"too many marks": {"submission_id": e.sub, "question_id": e.questions[0], "marks": "5.5"},
		"negative marks": {"submission_id": e.sub, "question_id": e.questions[0], "marks": -1},
		"wrong question": {"submission_id": e.sub, "question_id": "nope", "marks": 1},
	} {
		if r := e.ev.ev("save_marks", body); r.code != 400 {
			t.Errorf("save_marks with %s: %d %s", name, r.code, r.body)
		}
	}
	if r := e.ev.ev("finish_evaluation", id); r.code != 400 {
		t.Fatalf("finishing with answers pending: %d", r.code)
	}
	if r := e.ev.ev("get_submission_details", map[string]any{"submission_id": "nope"}); r.code != 404 {
		t.Fatalf("unknown submission: %d", r.code)
	}

	// Marks arrive as strings from the page's select; zero is a mark.
	m := obj(t, must(t, e.ev.ev("save_marks", map[string]any{"submission_id": e.sub, "question_id": e.questions[0], "marks": "4.5", "feedback": "Good"})))
	if m["success"] != true || m["total_marks"] != 4.5 || m["evaluation_status"] != "Pending" {
		t.Fatalf("first mark: %v", m)
	}
	m = obj(t, must(t, e.ev.ev("save_marks", map[string]any{"submission_id": e.sub, "question_id": e.questions[1], "marks": "0.0", "feedback": ""})))
	if m["total_marks"] != 4.5 || m["evaluation_status"] != "Finished" {
		t.Fatalf("second mark: %v", m)
	}
	must(t, e.ev.ev("save_marks", map[string]any{"submission_id": e.sub, "question_id": e.questions[1], "marks": 1}))
	must(t, e.ev.ev("finish_evaluation", id))

	// Evaluated: 5.5 of 10 passes, the candidate sees it, the list is empty.
	wantPage(t, "result", e.cand.get("/exam/"+e.sub), "Score Card", `<span class="score-value">5.5</span>`, "status-passed")
	wantPage(t, "nothing left", e.ev.get("/evaluate"), "No evaluations pending")

	// Staff can open the page; they have nothing assigned.
	wantPage(t, "manager", e.mgr.get("/evaluate"), "No evaluations pending")
}

// The evaluator page inserts question text as HTML and must treat what the
// candidate typed as text: the page is an Alpine template, and the script
// builds no markup.
func TestEvaluatePageEscapesAnswers(t *testing.T) {
	e := newEnv(t)
	page := e.browser().get("/static/js/evaluate.js").body
	for _, bad := range []string{"innerHTML", "x-html", "${answer", "exampro.www", "/api/method/"} {
		if strings.Contains(page, bad) {
			t.Errorf("evaluate.js: contains %q", bad)
		}
	}
	b, err := os.ReadFile("../../templates/pages/evaluate.html")
	if err != nil {
		t.Fatal(err)
	}
	tpl := string(b)
	for _, want := range []string{`x-html="current.question"`, `x-text="current.answer"`, `x-model="form.feedback"`} {
		if !strings.Contains(tpl, want) {
			t.Errorf("evaluate.html: missing %q", want)
		}
	}
	if n := strings.Count(tpl, "x-html"); n != 1 {
		t.Errorf("evaluate.html: %d x-html bindings, want only the question", n)
	}
}
