package web_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

// studioEnv is a server with a manager, two partner members, a candidate
// and one piece of content per tenant.
type studioEnv struct {
	*env
	mgr, acme, beta, cand, guest *browser
	admBrowser                   *browser
}

// adm is an admin's browser, for the admin page and its API. The account
// (root@example.com) is made on first use, so tests that never need it keep
// their user counts.
func (s *studioEnv) adm() *browser {
	if s.admBrowser == nil {
		if _, err := s.core.GetUserByEmail("root@example.com"); err != nil {
			s.user("root@example.com", pw, models.RoleAdmin)
		}
		s.admBrowser = s.login("root@example.com", pw)
	}
	return s.admBrowser
}

func newStudioEnv(t *testing.T) *studioEnv {
	t.Helper()
	e := newEnv(t)
	e.user("mgr@example.com", pw, models.RoleManager)
	e.user("cand@example.com", pw, models.RoleCandidate)
	for _, p := range []string{"Acme", "Beta"} {
		if _, err := e.core.CreatePartner(core.PartnerInput{Name: p}); err != nil {
			t.Fatal(err)
		}
		u := e.user(strings.ToLower(p)+"@example.com", pw)
		if err := e.core.AddPartnerUser(p, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	return &studioEnv{
		env:   e,
		mgr:   e.login("mgr@example.com", pw),
		acme:  e.login("acme@example.com", pw),
		beta:  e.login("beta@example.com", pw),
		cand:  e.login("cand@example.com", pw),
		guest: e.browser(),
	}
}

func (b *browser) st(fn string, body any) resp { return b.post("/api/studio/"+fn, body) }

// must fails the test unless the call succeeded, and returns its message.
func must(t *testing.T, r resp) any {
	t.Helper()
	if r.code != 200 {
		t.Fatalf("call failed: %d %s", r.code, r.body)
	}
	return r.msg
}

func obj(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected an object, got %T: %v", v, v)
	}
	return m
}

func arr(t *testing.T, v any) []any {
	t.Helper()
	l, ok := v.([]any)
	if !ok {
		t.Fatalf("expected a list, got %T: %v", v, v)
	}
	return l
}

func jsonStr(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

// seed creates a category with n choice questions as the given browser.
func seed(t *testing.T, b *browser, category string, n int) {
	t.Helper()
	must(t, b.st("create_category", map[string]any{"title": category}))
	qs := []map[string]any{}
	for i := 0; i < n; i++ {
		qs = append(qs, map[string]any{
			"question": fmt.Sprintf("<p>%s question %d</p>", category, i), "category": category, "type": "Choices",
			"mark": 1, "difficulty": "Simple", "_existing": false,
			"options": []map[string]any{{"text": "right", "is_correct": true, "explanation": "why"}, {"text": "wrong", "is_correct": false}},
		})
	}
	// The page sends the list as a JSON string.
	res := obj(t, must(t, b.st("save_questions", map[string]any{"questions": jsonStr(qs)})))
	if int(res["created"].(float64)) != n {
		t.Fatalf("seed: %v", res)
	}
}

// mkExam creates an exam as the manager and returns its name.
func (s *studioEnv) mkExam(title, category, partner string) string {
	s.t.Helper()
	payload := map[string]any{
		"title": title, "exam_mode": "Exam", "duration": "30", "pass_percentage": 50, "question_type": "Choices",
		"description": "<p>About</p>", "instructions": "", "randomize_questions": 1,
		"select_questions":     []map[string]any{{"question_category": category, "no_of_questions": "2", "mark_per_question": 1}},
		"enable_certification": false, "expiry": "", "certificate_template": "", "partner": partner,
		"partner_manages_questions": false, "is_public": false, "enable_payment": false, "price": "",
		"enable_video_proctoring": true, "enable_screen_recording": false, "enable_chat": true,
		"enable_calculator": true, "max_warning_count": 3,
	}
	m := obj(s.t, must(s.t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(payload)})))
	return m["name"].(string)
}

func (s *studioEnv) mkSchedule(name, exam string, inHours int) string {
	s.t.Helper()
	start := clock.Now().Add(time.Duration(inHours) * time.Hour).Local().Format("2006-01-02 15:04:05")
	payload := map[string]any{"exam": exam, "schedule_name": name, "start_date_time": start, "schedule_type": "Fixed", "badge": ""}
	m := obj(s.t, must(s.t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(payload)})))
	return m["name"].(string)
}

func TestStudioPage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)
	seed(t, s.acme, "Acme Security", 1)
	s.mkExam("Net Basics", "Networking", "")

	if r := s.guest.get("/studio"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d %s", r.code, r.hdr.Get("Location"))
	}
	// A candidate is sent to their dashboard, which is My exams.
	for _, p := range []string{"/studio", "/studio/questions", "/calendar"} {
		if r := s.cand.get(p); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Fatalf("candidate %s: %d %s", p, r.code, r.hdr.Get("Location"))
		}
	}

	r := s.mgr.get("/studio/exams")
	if r.code != 200 {
		t.Fatalf("manager: %d %s", r.code, r.body)
	}
	for _, want := range []string{
		`x-data="examStudioApp()"`, `section === 'exams'`, `section === 'questions'`, `section === 'batches'`,
		`/static/js/exam-studio.js`, `/static/css/console.css`, `/static/vendor/oat-1.1.0.min.css`, `window.examStudioData`,
		`"aiConfigured":true`, `"currentPartner":""`, `"section":"exams"`, `Net Basics`, `Networking`, `Acme Security`,
		`data-app="studio"`, `href="/studio/questions"`, `<a href="/studio" data-home data-studio`, `/static/vendor/tabler-icons-3.59.0.svg?v=`, `#clipboard-list"`,
	} {
		if !strings.Contains(r.body, want) {
			t.Errorf("manager page is missing %q", want)
		}
	}
	// The Admin section of the sidebar is for admins only, and the page no
	// longer loads Bootstrap.
	for _, gone := range []string{"/app/", "/api/method/", "{%", "frappe-web.bundle", `href="/admin/`, "bootstrap", "frappe-website.css", "data-bs-"} {
		if strings.Contains(r.body, gone) {
			t.Errorf("page still contains %q", gone)
		}
	}
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("studio page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}

	// Each section has its own address; an unknown one goes back to the first.
	// The calendar is a page of its own, linked from the sidebar under the
	// studio; its old address as a studio section leads there.
	if strings.Contains(r.body, `href="/studio/calendar"`) || strings.Contains(r.body, `section === 'calendar'`) {
		t.Error("the studio still has a calendar section")
	}
	wantPage(t, "sidebar", r, `href="/studio" data-home data-studio`, `<a href="/calendar"`)
	if r := s.mgr.get("/studio/calendar"); r.code != 302 || r.hdr.Get("Location") != "/calendar" {
		t.Errorf("old calendar address: %d %s", r.code, r.hdr.Get("Location"))
	}
	r = s.mgr.get("/calendar")
	wantPage(t, "calendar", r, `data-app="calendar"`, `x-data="calendarApp()"`, `/static/js/calendar.js`, "<h1>Calendar</h1>",
		`:aria-current="$store.nav.app === 'calendar' && 'page'"`)
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("calendar page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}
	wantNot(t, "candidate header", s.cand.get("/my-exams"), `href="/calendar"`, `href="/studio`, `href="/dashboard"`)
	if r := s.mgr.get("/studio/nope"); r.code != 302 || r.hdr.Get("Location") != "/studio" {
		t.Errorf("unknown section: %d %s", r.code, r.hdr.Get("Location"))
	}
	wantPage(t, "admin in the studio", s.adm().get("/studio/exams"), `href="/admin/users"`, `href="/admin/partners"`)

	// A partner sees only its own content and no AI or partner list.
	r = s.acme.get("/studio/exams")
	if r.code != 200 {
		t.Fatalf("partner: %d", r.code)
	}
	if !strings.Contains(r.body, `"currentPartner":"Acme"`) || !strings.Contains(r.body, "Acme Security") || !strings.Contains(r.body, `"aiConfigured":false`) {
		t.Error("partner page is missing its own data")
	}
	for _, leak := range []string{"Networking", "Net Basics", `"partner_name":"Beta"`} {
		if strings.Contains(r.body, leak) {
			t.Errorf("partner page leaks %q", leak)
		}
	}

	// The scripts no longer call Frappe.
	for _, f := range []string{"/static/js/exam-studio.js", "/static/js/users-studio.js"} {
		js := s.mgr.get(f).body
		if strings.Contains(js, "exampro.exam_pro") || strings.Contains(js, "/api/method/") || strings.Contains(js, "X-Frappe-CSRF-Token") {
			t.Errorf("%s still references the Frappe API", f)
		}
	}
}

func TestStudioAccessMatrix(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Shared", 3)
	seed(t, s.beta, "Beta Cat", 3)
	exam := s.mkExam("Beta Exam", "Beta Cat", "Beta")
	sched := s.mkSchedule("beta-sched", exam, 2)
	must(t, s.beta.st("create_batch", map[string]any{"batch_name": "Beta Batch"}))
	bq := arr(t, obj(t, must(t, s.beta.st("get_category_questions", map[string]any{"category": "Beta Cat"})))["questions"])[0].(map[string]any)["name"].(string)

	type call struct {
		fn   string
		body map[string]any
	}
	// Calls that touch Beta's data. Acme (another tenant) must be refused.
	crossTenant := []call{
		{"get_category_questions", map[string]any{"category": "Beta Cat"}},
		{"save_questions", nil}, // filled below
		{"update_question", map[string]any{"name": bq, "data": `{"question":"defaced"}`}},
		{"delete_question", map[string]any{"name": bq}},
		{"delete_category", map[string]any{"name": "Beta Cat"}},
		{"get_exam_detail", map[string]any{"name": exam}},
		{"get_exam_schedules", map[string]any{"exam": exam}},
		{"get_schedule_candidates", map[string]any{"schedule": sched}},
		{"add_candidates_to_schedule", map[string]any{"schedule_name": sched, "emails": "cand@example.com"}},
		{"get_schedule_examiners", map[string]any{"schedule": sched}},
		{"get_schedule_batches", map[string]any{"schedule": sched}},
		{"get_batch_users", map[string]any{"batch_name": "Beta Batch"}},
		{"add_users_to_batch", map[string]any{"batch_name": "Beta Batch", "emails": "cand@example.com"}},
		{"create_users_and_add_to_batch", map[string]any{"batch_name": "Beta Batch", "users_data": `[{"email":"n@example.com","first_name":"N"}]`}},
		{"import_batch_users", map[string]any{"batch_name": "Beta Batch", "csv": "email,first_name\nn@example.com,N\n"}},
		{"get_batch_import", map[string]any{"batch_name": "Beta Batch"}},
		{"remove_user_from_batch", map[string]any{"batch_name": "Beta Batch", "email": "cand@example.com"}},
		{"delete_batch", map[string]any{"batch_name": "Beta Batch"}},
	}
	for _, c := range crossTenant {
		if c.fn == "save_questions" {
			continue
		}
		if r := s.acme.st(c.fn, c.body); r.code != 403 {
			t.Errorf("another tenant calling %s: %d %s, want 403", c.fn, r.code, r.body)
		}
	}
	// Bulk save reports the refusal per question instead of failing the call.
	q := []map[string]any{{"question": "intruder", "category": "Beta Cat", "type": "Choices", "mark": 1,
		"options": []map[string]any{{"text": "a", "is_correct": true}, {"text": "b"}}}}
	res := obj(t, must(t, s.acme.st("save_questions", map[string]any{"questions": q})))
	if res["created"].(float64) != 0 || len(arr(t, res["failed"])) != 1 {
		t.Errorf("cross-tenant save_questions: %v", res)
	}

	// Staff-only calls: partners are refused even on their own content.
	staffOnly := []call{
		{"save_exam", map[string]any{"data": `{"title":"Sneaky","duration":30}`}},
		{"save_exam", map[string]any{"data": fmt.Sprintf(`{"name":%q,"title":"Renamed"}`, exam)}},
		{"duplicate_exam", map[string]any{"name": exam}},
		{"delete_exam", map[string]any{"name": exam}},
		{"import_exam", map[string]any{"json_text": `{"format_version":"1.0","exam":{"title":"T","duration":30}}`}},
		{"save_schedule", map[string]any{"data": fmt.Sprintf(`{"exam":%q,"schedule_name":"x","start_date_time":"2026-02-01 10:00:00"}`, exam)}},
		{"save_schedule", map[string]any{"data": fmt.Sprintf(`{"name":%q,"badge":"x"}`, sched)}},
		{"delete_schedule", map[string]any{"name": sched}},
		{"set_schedule_examiners", map[string]any{"schedule": sched, "examiners": []any{}}},
		{"set_schedule_batches", map[string]any{"schedule": sched, "batches": []any{}}},
		{"search_examiners", map[string]any{"query": "mgr"}},
		{"generate_questions", map[string]any{"category": "Beta Cat", "count": 1, "difficulty": "Simple", "question_type": "Choices", "prompt": "x"}},
		{"generate_help_text", map[string]any{"question": "q"}},
		{"generate_image", map[string]any{"prompt": "p", "style": "cartoon"}},
	}
	for _, c := range staffOnly {
		if r := s.beta.st(c.fn, c.body); r.code != 403 {
			t.Errorf("partner calling %s: %d %s, want 403", c.fn, r.code, r.body)
		}
	}
	if r := s.beta.get("/api/studio/export_exam?name=" + exam); r.code != 403 {
		t.Errorf("partner export: %d", r.code)
	}
	if s.aiCalls != 0 {
		t.Errorf("a partner's AI calls reached the provider %d times", s.aiCalls)
	}

	// Every endpoint refuses candidates and guests, and needs the CSRF token.
	all := append(append([]call{}, crossTenant...), staffOnly...)
	all = append(all,
		call{"get_cached_state", nil}, call{"set_cached_state", map[string]any{"state": "{}"}}, call{"clear_cached_state", nil},
		call{"create_category", map[string]any{"title": "X"}}, call{"search_categories", map[string]any{"query": "be"}},
		call{"get_question_breakdown", nil}, call{"get_exams", nil}, call{"search_exams", map[string]any{"query": "be"}},
		call{"get_all_schedules", nil}, call{"get_ongoing_schedules", nil},
		call{"get_conflicting_schedules", map[string]any{"start_date_time": "2026-01-15 12:00:00", "duration_minutes": 60}},
		call{"search_users", map[string]any{"query": "ca"}}, call{"get_batches", nil}, call{"get_batches_with_counts", nil},
		call{"create_batch", map[string]any{"batch_name": "X"}},
	)
	for _, c := range all {
		if r := s.cand.st(c.fn, c.body); r.code != 403 {
			t.Errorf("candidate calling %s: %d, want 403", c.fn, r.code)
		}
		if r := s.guest.st(c.fn, c.body); r.code != 401 {
			t.Errorf("guest calling %s: %d, want 401", c.fn, r.code)
		}
		if r := s.mgr.postWith("/api/studio/"+c.fn, c.body, ""); r.code != 400 && r.code != 403 {
			t.Errorf("%s without a CSRF token: %d", c.fn, r.code)
		}
	}
	if r := s.cand.get("/api/studio/export_exam?name=" + exam); r.code != 403 {
		t.Errorf("candidate export: %d", r.code)
	}
	if r := s.guest.get("/api/studio/export_exam?name=" + exam); r.code != 401 {
		t.Errorf("guest export: %d", r.code)
	}

	// After all of that, Beta's content is untouched.
	qs := arr(t, obj(t, must(t, s.beta.st("get_category_questions", map[string]any{"category": "Beta Cat"})))["questions"])
	if len(qs) != 3 {
		t.Fatalf("Beta has %d questions, want 3", len(qs))
	}
	for _, q := range qs {
		if strings.Contains(q.(map[string]any)["question"].(string), "defaced") {
			t.Fatal("another tenant changed a question")
		}
	}
	if got := obj(t, must(t, s.mgr.st("get_exam_detail", map[string]any{"name": exam})))["title"]; got != "Beta Exam" {
		t.Fatalf("exam title is now %v", got)
	}
}

func TestStudioQuestionsFlow(t *testing.T) {
	s := newStudioEnv(t)

	cat := obj(t, must(t, s.mgr.st("create_category", map[string]any{"title": " Networking "})))
	if cat["name"] != "Networking" || cat["title"] != "Networking" {
		t.Fatalf("create_category: %v", cat)
	}
	if r := s.mgr.st("create_category", map[string]any{"title": "Networking"}); r.code != 409 {
		t.Fatalf("duplicate category: %d", r.code)
	}

	// One good, one invalid; marks and flags arrive loosely typed.
	qs := []map[string]any{
		{"question": "<p>What is TCP?</p><script>alert(1)</script>", "category": "Networking", "type": "Choices", "mark": "2", "difficulty": "Medium",
			"options":   []map[string]any{{"text": "Reliable", "is_correct": 1, "explanation": "yes", "image": ""}, {"text": "Lossy", "is_correct": 0}},
			"help_show": "Before question", "help_type": "Text", "help_text": "<p>Read</p>",
			"help_quiz": []map[string]any{{"quiz_question": "ok?", "choice_1": "y", "choice_2": "n", "choice_3": "", "correct_choice": "1"}}},
		{"question": "No correct answer", "category": "Networking", "type": "Choices", "mark": 1,
			"options": []map[string]any{{"text": "a"}, {"text": "b"}}},
		{"question": "Explain UDP", "category": "Networking", "type": "User Input", "mark": 5, "possible_answers": []string{"connectionless"}},
	}
	res := obj(t, must(t, s.mgr.st("save_questions", map[string]any{"questions": jsonStr(qs)})))
	failed := arr(t, res["failed"])
	if res["created"].(float64) != 2 || len(failed) != 1 || !strings.Contains(failed[0].(map[string]any)["error"].(string), "correct") {
		t.Fatalf("save_questions: %v", res)
	}

	list := arr(t, obj(t, must(t, s.mgr.st("get_category_questions", map[string]any{"category": "Networking"})))["questions"])
	if len(list) != 2 {
		t.Fatalf("%d questions listed", len(list))
	}
	var tcp, udp map[string]any
	for _, q := range list {
		m := q.(map[string]any)
		if m["type"] == "Choices" {
			tcp = m
		} else {
			udp = m
		}
	}
	if strings.Contains(tcp["question"].(string), "script") || tcp["mark"].(float64) != 2 || tcp["_existing"] != true || tcp["help_show"] != "Before question" {
		t.Fatalf("choice question view: %v", tcp)
	}
	opts := arr(t, tcp["options"])
	if len(opts) != 2 || opts[0].(map[string]any)["is_correct"] != true || opts[0].(map[string]any)["explanation"] != "yes" {
		t.Fatalf("options view: %v", opts)
	}
	if len(arr(t, tcp["help_quiz"])) != 1 {
		t.Fatalf("help quiz view: %v", tcp["help_quiz"])
	}
	if a := arr(t, udp["possible_answers"]); len(a) != 1 || a[0] != "connectionless" || udp["options"] != nil {
		t.Fatalf("user input view: %v", udp)
	}

	// The editor sends the whole question back as a JSON string.
	tcp["question"] = "<p>What is TCP, really?</p>"
	tcp["mark"] = "3"
	must(t, s.mgr.st("update_question", map[string]any{"name": tcp["name"], "data": jsonStr(tcp)}))
	list = arr(t, obj(t, must(t, s.mgr.st("get_category_questions", map[string]any{"category": "Networking"})))["questions"])
	found := false
	for _, q := range list {
		m := q.(map[string]any)
		if m["name"] == tcp["name"] {
			found = m["question"] == "<p>What is TCP, really?</p>" && m["mark"].(float64) == 3 && len(arr(t, m["options"])) == 2
		}
	}
	if !found {
		t.Fatal("update_question did not save the edit")
	}
	if r := s.mgr.st("update_question", map[string]any{"name": tcp["name"], "data": `{"options":[{"text":"only"}]}`}); r.code != 400 {
		t.Fatalf("invalid update: %d", r.code)
	}
	if r := s.mgr.st("update_question", map[string]any{"name": "ghost", "data": "{}"}); r.code != 404 {
		t.Fatalf("update of a missing question: %d", r.code)
	}
	for _, bad := range []map[string]any{{"name": tcp["name"]}, {"name": tcp["name"], "data": "{broken"}} {
		if r := s.mgr.st("update_question", bad); r.code != 400 {
			t.Fatalf("bad update payload %v: %d", bad, r.code)
		}
	}

	// Search needs two characters and matches case-insensitively.
	if l := arr(t, must(t, s.mgr.st("search_categories", map[string]any{"query": "n"}))); len(l) != 0 {
		t.Fatalf("one-letter search returned %d", len(l))
	}
	found2 := arr(t, must(t, s.mgr.st("search_categories", map[string]any{"query": "netw"})))
	if len(found2) != 1 || found2[0].(map[string]any)["question_count"].(float64) != 2 {
		t.Fatalf("search_categories: %v", found2)
	}
	bd := arr(t, must(t, s.mgr.st("get_question_breakdown", nil)))
	if len(bd) != 2 {
		t.Fatalf("breakdown: %v", bd)
	}

	must(t, s.mgr.st("delete_question", map[string]any{"name": udp["name"]}))
	if r := s.mgr.st("delete_question", map[string]any{"name": udp["name"]}); r.code != 404 {
		t.Fatalf("second delete: %d", r.code)
	}
	must(t, s.mgr.st("delete_category", map[string]any{"name": "Networking"}))
	if r := s.mgr.st("get_category_questions", map[string]any{"category": "Networking"}); r.code != 404 {
		t.Fatalf("deleted category: %d", r.code)
	}

	big := make([]map[string]any, 201)
	if r := s.mgr.st("save_questions", map[string]any{"questions": big}); r.code != 400 {
		t.Fatalf("oversize save: %d", r.code)
	}
}

func TestStudioExamsFlow(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 5)

	name := s.mkExam("Net Basics", "Networking", "Acme")
	if name != "net-basics" {
		t.Fatalf("exam name = %q", name)
	}
	d := obj(t, must(t, s.mgr.st("get_exam_detail", map[string]any{"name": name})))
	if d["duration"].(float64) != 30 || d["total_questions"].(float64) != 2 || d["total_marks"].(float64) != 2 ||
		d["partner"] != "Acme" || d["certificate_template"] != nil || d["enable_chat"] != true || d["randomize_questions"] != true {
		t.Fatalf("exam detail: %v", d)
	}
	rows := arr(t, d["select_questions"])
	if len(rows) != 1 || rows[0].(map[string]any)["question_category"] != "Networking" {
		t.Fatalf("select_questions: %v", rows)
	}

	// A partial edit keeps everything else.
	up := obj(t, must(t, s.mgr.st("save_exam", map[string]any{"data": map[string]any{"name": name, "title": "Net Basics v2", "duration": 45}})))
	if up["name"] != name || up["title"] != "Net Basics v2" || up["duration"].(float64) != 45 || up["total_questions"].(float64) != 2 || up["partner"] != "Acme" {
		t.Fatalf("partial update: %v", up)
	}
	for name, data := range map[string]string{
		"no title":       `{"duration":30}`,
		"no duration":    `{"title":"X"}`,
		"paid, no price": `{"title":"X","duration":30,"enable_payment":true,"price":""}`,
		"too few":        `{"title":"X","duration":30,"select_questions":[{"question_category":"Networking","no_of_questions":99,"mark_per_question":1}]}`,
		"not json":       `{nope`,
	} {
		if r := s.mgr.st("save_exam", map[string]any{"data": data}); r.code != 400 {
			t.Errorf("%s: %d %s", name, r.code, r.body)
		}
	}
	if r := s.mgr.st("save_exam", map[string]any{}); r.code != 400 {
		t.Errorf("missing data: %d", r.code)
	}

	dup := obj(t, must(t, s.mgr.st("duplicate_exam", map[string]any{"name": name})))
	if dup["name"] != "net-basics-v2-copy" || dup["title"] != "Net Basics v2 (Copy)" {
		t.Fatalf("duplicate: %v", dup)
	}

	// The owning partner sees its exam; the other one does not.
	if l := arr(t, must(t, s.acme.st("get_exams", nil))); len(l) != 2 {
		t.Fatalf("acme sees %d exams, want 2", len(l))
	}
	if l := arr(t, must(t, s.beta.st("search_exams", map[string]any{"query": "net"}))); len(l) != 0 {
		t.Fatalf("beta sees %d exams, want 0", len(l))
	}
	if l := arr(t, must(t, s.mgr.st("search_exams", map[string]any{"query": "COPY"}))); len(l) != 1 {
		t.Fatalf("search: %d", len(l))
	}

	// Export, then import.
	r := s.mgr.get("/api/studio/export_exam?name=" + name)
	if r.code != 200 || !strings.Contains(r.hdr.Get("Content-Disposition"), `filename="net-basics.json"`) {
		t.Fatalf("export: %d %q", r.code, r.hdr.Get("Content-Disposition"))
	}
	var exp map[string]any
	if err := json.Unmarshal([]byte(r.body), &exp); err != nil || exp["format_version"] != "1.0" || len(arr(t, exp["questions"])) != 5 {
		t.Fatalf("export body: %v", err)
	}
	imp := obj(t, must(t, s.mgr.st("import_exam", map[string]any{"json_text": r.body})))
	if imp["name"] != "net-basics-v2-imported" || imp["title"] != "Net Basics v2 (Imported)" {
		t.Fatalf("import: %v", imp)
	}
	for _, bad := range []map[string]any{{}, {"json_text": ""}, {"json_text": "{nope"}, {"json_text": `{"format_version":"9"}`}} {
		if r := s.mgr.st("import_exam", bad); r.code != 400 {
			t.Errorf("bad import %v: %d", bad, r.code)
		}
	}
	if r := s.mgr.get("/api/studio/export_exam?name=ghost"); r.code != 404 {
		t.Errorf("export of a missing exam: %d", r.code)
	}

	must(t, s.mgr.st("delete_exam", map[string]any{"name": dup["name"]}))
	if r := s.mgr.st("get_exam_detail", map[string]any{"name": dup["name"]}); r.code != 404 {
		t.Fatalf("deleted exam: %d", r.code)
	}
}

func TestStudioSchedulesFlow(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 4)
	exam := s.mkExam("Net Basics", "Networking", "Acme")
	s.user("p1@example.com", "")
	s.user("c1@example.com", "", models.RoleCandidate)
	s.user("c2@example.com", "", models.RoleCandidate)

	sched := s.mkSchedule("Jan Sitting", exam, 2)
	live := s.mkSchedule("Live Sitting", exam, 0)

	list := arr(t, must(t, s.mgr.st("get_exam_schedules", map[string]any{"exam": exam})))
	first := list[0].(map[string]any)
	if len(list) != 2 || first["name"] != "Jan Sitting" || first["status"] != "Upcoming" || first["duration"].(float64) != 30 ||
		first["exam_title"] != "Net Basics" || first["candidate_count"].(float64) != 0 || len(first["short_uuid"].(string)) != 8 {
		t.Fatalf("get_exam_schedules: %v", list)
	}
	// The wire format is the naive server-local timestamp the page expects.
	want := clock.Now().Add(2 * time.Hour).Local().Format("2006-01-02 15:04:05")
	if first["start_date_time"] != want {
		t.Fatalf("start_date_time = %v, want %s", first["start_date_time"], want)
	}

	all := arr(t, must(t, s.acme.st("get_all_schedules", nil)))
	if len(all) != 2 || all[0].(map[string]any)["name"] != "Live Sitting" {
		t.Fatalf("partner get_all_schedules: %v", all)
	}
	if l := arr(t, must(t, s.beta.st("get_all_schedules", nil))); len(l) != 0 {
		t.Fatalf("other partner sees %d schedules", len(l))
	}
	on := arr(t, must(t, s.mgr.st("get_ongoing_schedules", nil)))
	if len(on) != 1 || on[0].(map[string]any)["name"] != live {
		t.Fatalf("ongoing: %v", on)
	}

	conf := arr(t, must(t, s.mgr.st("get_conflicting_schedules", map[string]any{
		"start_date_time": want, "duration_minutes": "30", "exclude_schedule": nil})))
	if len(conf) != 1 || conf[0].(map[string]any)["name"] != sched {
		t.Fatalf("conflicts: %v", conf)
	}
	conf = arr(t, must(t, s.mgr.st("get_conflicting_schedules", map[string]any{
		"start_date_time": want, "duration_minutes": 30, "exclude_schedule": sched})))
	if len(conf) != 0 {
		t.Fatalf("conflicts with exclude: %v", conf)
	}
	if r := s.mgr.st("get_conflicting_schedules", map[string]any{"start_date_time": "soon"}); r.code != 400 {
		t.Fatalf("bad date: %d", r.code)
	}

	// Edit as the page does: the whole form again, with the same start.
	edit := map[string]any{"name": sched, "exam": exam, "schedule_name": sched, "start_date_time": want,
		"schedule_type": "Flexible", "schedule_expire_in_days": "3", "badge": "Mock"}
	up := obj(t, must(t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(edit)})))
	if up["schedule_type"] != "Flexible" || up["schedule_expire_in_days"].(float64) != 3 || up["badge"] != "Mock" {
		t.Fatalf("schedule edit: %v", up)
	}
	if r := s.mgr.st("save_schedule", map[string]any{"data": map[string]any{"exam": exam, "schedule_name": sched, "start_date_time": want}}); r.code != 409 {
		t.Fatalf("duplicate schedule name: %d", r.code)
	}

	// Examiners.
	ex := arr(t, must(t, s.mgr.st("set_schedule_examiners", map[string]any{"schedule": sched,
		"examiners": []map[string]any{{"examiner": "p1@example.com", "can_proctor": 1, "can_evaluate": 0}}})))
	if len(ex) != 1 || ex[0].(map[string]any)["examiner"] != "p1@example.com" || ex[0].(map[string]any)["can_proctor"] != true {
		t.Fatalf("examiners: %v", ex)
	}
	if l := arr(t, must(t, s.acme.st("get_schedule_examiners", map[string]any{"schedule": sched}))); len(l) != 1 {
		t.Fatalf("partner cannot read its schedule's examiners: %v", l)
	}
	if r := s.mgr.st("set_schedule_examiners", map[string]any{"schedule": sched, "examiners": []map[string]any{{"examiner": "ghost@example.com", "can_proctor": true}}}); r.code != 400 {
		t.Fatalf("unknown examiner: %d", r.code)
	}
	found := arr(t, must(t, s.mgr.st("search_examiners", map[string]any{"query": "p1@"})))
	if len(found) != 1 || found[0].(map[string]any)["name"] != "p1@example.com" {
		t.Fatalf("search_examiners: %v", found)
	}

	// Candidates: by pasted emails, then a batch. The owning partner may do this.
	res := obj(t, must(t, s.acme.st("add_candidates_to_schedule", map[string]any{"schedule_name": sched, "emails": "c1@example.com, ghost@example.com\nC1@example.com"})))
	if res["added"].(float64) != 1 || res["duplicates"].(float64) != 0 || len(arr(t, res["invalid_users"])) != 1 {
		t.Fatalf("add by email: %v", res)
	}
	must(t, s.acme.st("create_batch", map[string]any{"batch_name": "Cohort", "description": "d"}))
	must(t, s.acme.st("add_users_to_batch", map[string]any{"batch_name": "Cohort", "emails": "c1@example.com;c2@example.com"}))
	res = obj(t, must(t, s.acme.st("add_candidates_to_schedule", map[string]any{"schedule_name": sched, "batch_name": "Cohort"})))
	if res["added"].(float64) != 1 || res["duplicates"].(float64) != 1 {
		t.Fatalf("add by batch: %v", res)
	}
	cands := arr(t, must(t, s.acme.st("get_schedule_candidates", map[string]any{"schedule": sched})))
	if len(cands) != 2 {
		t.Fatalf("%d candidates", len(cands))
	}
	c0 := cands[0].(map[string]any)
	if c0["status"] != "Registered" || c0["assigned_proctor"] != "p1@example.com" || c0["exam_total_marks"].(float64) != 2 || c0["result_status"] != "NA" {
		t.Fatalf("candidate row: %v", c0)
	}
	// The partner's search now finds its own candidates only.
	su := arr(t, must(t, s.acme.st("search_users", map[string]any{"query": "c1"})))
	if len(su) != 1 || su[0].(map[string]any)["name"] != "c1@example.com" {
		t.Fatalf("partner search_users: %v", su)
	}
	if l := arr(t, must(t, s.beta.st("search_users", map[string]any{"query": "c1"}))); len(l) != 0 {
		t.Fatalf("another partner finds %d users", len(l))
	}

	// Batch assignment by staff.
	rb := obj(t, must(t, s.mgr.st("set_schedule_batches", map[string]any{"schedule": live, "batches": []string{"Cohort"}})))
	if rb["added"].(float64) != 2 {
		t.Fatalf("set_schedule_batches: %v", rb)
	}
	if l := arr(t, must(t, s.mgr.st("get_schedule_batches", map[string]any{"schedule": live}))); len(l) != 1 || l[0] != "Cohort" {
		t.Fatalf("get_schedule_batches: %v", l)
	}

	must(t, s.mgr.st("delete_schedule", map[string]any{"name": live}))
	if r := s.mgr.st("get_schedule_candidates", map[string]any{"schedule": live}); r.code != 404 {
		t.Fatalf("deleted schedule: %d", r.code)
	}
}

func TestStudioBatchesFlow(t *testing.T) {
	s := newStudioEnv(t)
	s.user("old@example.com", "", models.RoleCandidate)

	b := obj(t, must(t, s.acme.st("create_batch", map[string]any{"batch_name": "Cohort", "description": "First"})))
	if b["name"] != "Cohort" || b["batch_name"] != "Cohort" || b["description"] != "First" || b["user_count"].(float64) != 0 {
		t.Fatalf("create_batch: %v", b)
	}
	if r := s.beta.st("create_batch", map[string]any{"batch_name": "Cohort"}); r.code != 409 {
		t.Fatalf("duplicate batch: %d", r.code)
	}

	// A staff account answers like an unknown email: a partner cannot pull
	// staff in, or find out who is staff.
	res := obj(t, must(t, s.acme.st("add_users_to_batch", map[string]any{"batch_name": "Cohort", "emails": "old@example.com, ghost@example.com, mgr@example.com"})))
	if res["added"].(float64) != 1 || res["skipped"].(float64) != 0 || len(arr(t, res["not_found"])) != 2 {
		t.Fatalf("add_users_to_batch: %v", res)
	}
	// users_data arrives as a JSON string.
	rows := []map[string]string{
		{"email": "New.Person@Example.com", "first_name": "New", "last_name": "Person"},
		{"email": "old@example.com", "first_name": "Old"},
		{"email": "broken", "first_name": "B"},
		{"email": "mgr@example.com", "first_name": "M"},
	}
	cr := obj(t, must(t, s.acme.st("create_users_and_add_to_batch", map[string]any{"batch_name": "Cohort", "users_data": jsonStr(rows)})))
	if cr["created"].(float64) != 1 || cr["skipped"].(float64) != 1 || len(arr(t, cr["errors"])) != 2 {
		t.Fatalf("create_users_and_add_to_batch: %v", cr)
	}
	var mails int
	if err := tdb.Get(&mails, `SELECT COUNT(*) FROM email_outbox WHERE recipient = 'new.person@example.com'`); err != nil || mails != 1 {
		t.Fatalf("invitation emails queued: %d, %v", mails, err)
	}

	// A file is only queued; the worker creates the users.
	if r := must(t, s.acme.st("get_batch_import", map[string]any{"batch_name": "Cohort"})); r != nil {
		t.Fatalf("batch import before any: %v", r)
	}
	if r := s.acme.st("get_batch_import", map[string]any{"batch_name": "Ghost"}); r.code != 404 {
		t.Fatalf("import of an unknown batch: %d", r.code)
	}
	if r := s.acme.st("import_batch_users", map[string]any{"batch_name": "Cohort", "csv": "name\nA\n"}); r.code != 400 {
		t.Fatalf("a file without an email column: %d", r.code)
	}
	imp := obj(t, must(t, s.acme.st("import_batch_users", map[string]any{"batch_name": "Cohort",
		"csv": "email,first_name,roles\nfiled@example.com,Filed,admin\nold@example.com,Old,\n,Nobody,\nmgr@example.com,M,\n"})))
	if imp["status"] != models.ImportPending || imp["total"].(float64) != 4 {
		t.Fatalf("import_batch_users: %v", imp)
	}
	if r := s.acme.st("get_batch_import", map[string]any{"batch_name": "Cohort", "id": 99999}); r.code != 404 {
		t.Fatalf("unknown import: %d", r.code)
	}
	if ran, err := s.core.RunNextUserImport(context.Background(), t.Logf); !ran || err != nil {
		t.Fatalf("running the import: %v %v", ran, err)
	}
	for _, body := range []map[string]any{{"batch_name": "Cohort", "id": imp["id"]}, {"batch_name": "Cohort"}} {
		got := obj(t, must(t, s.acme.st("get_batch_import", body)))
		if got["status"] != models.ImportDone || got["created"].(float64) != 1 || got["existing"].(float64) != 1 || got["failed"].(float64) != 2 {
			t.Fatalf("get_batch_import %v: %v", body, got)
		}
	}
	must(t, s.acme.st("remove_user_from_batch", map[string]any{"batch_name": "Cohort", "email": "filed@example.com"}))

	users := arr(t, must(t, s.acme.st("get_batch_users", map[string]any{"batch_name": "Cohort"})))
	for _, u := range users {
		if u.(map[string]any)["candidate"] == "mgr@example.com" {
			t.Fatal("a partner put a staff account in its batch")
		}
	}
	if len(users) != 2 {
		t.Fatalf("%d batch users", len(users))
	}
	u0 := users[0].(map[string]any)
	if u0["candidate"] == "" || u0["batch_user_name"] != u0["candidate"] || u0["enabled"] != true {
		t.Fatalf("batch user row: %v", u0)
	}

	withCounts := arr(t, must(t, s.acme.st("get_batches_with_counts", nil)))
	if len(withCounts) != 1 || withCounts[0].(map[string]any)["user_count"].(float64) != 2 {
		t.Fatalf("get_batches_with_counts: %v", withCounts)
	}
	if l := arr(t, must(t, s.beta.st("get_batches", nil))); len(l) != 0 {
		t.Fatalf("other partner sees %d batches", len(l))
	}
	if l := arr(t, must(t, s.mgr.st("get_batches", nil))); len(l) != 1 {
		t.Fatalf("manager sees %d batches", len(l))
	}

	rm := obj(t, must(t, s.acme.st("remove_user_from_batch", map[string]any{"batch_name": "Cohort", "email": "old@example.com"})))
	if rm["success"] != true {
		t.Fatalf("remove: %v", rm)
	}
	if r := s.acme.st("remove_user_from_batch", map[string]any{"batch_name": "Cohort", "email": "old@example.com"}); r.code != 404 {
		t.Fatalf("second remove: %d", r.code)
	}
	must(t, s.acme.st("delete_batch", map[string]any{"batch_name": "Cohort"}))
	if r := s.acme.st("get_batch_users", map[string]any{"batch_name": "Cohort"}); r.code != 404 {
		t.Fatalf("deleted batch: %d", r.code)
	}
}

func TestStudioDrafts(t *testing.T) {
	s := newStudioEnv(t)
	if m := obj(t, must(t, s.mgr.st("get_cached_state", nil))); len(m) != 0 {
		t.Fatalf("empty draft: %v", m)
	}
	// As the page sends it: a JSON string.
	must(t, s.mgr.st("set_cached_state", map[string]any{"state": `{"category":"Net","count":5}`}))
	m := obj(t, must(t, s.mgr.st("get_cached_state", nil)))
	if m["category"] != "Net" || m["count"].(float64) != 5 {
		t.Fatalf("draft: %v", m)
	}
	// Drafts are private to their owner.
	if m := obj(t, must(t, s.acme.st("get_cached_state", nil))); len(m) != 0 {
		t.Fatalf("another user's draft is visible: %v", m)
	}
	must(t, s.mgr.st("set_cached_state", map[string]any{"state": map[string]any{"count": 9}}))
	if m := obj(t, must(t, s.mgr.st("get_cached_state", nil))); m["count"].(float64) != 9 {
		t.Fatalf("inline draft: %v", m)
	}
	if r := s.mgr.st("set_cached_state", map[string]any{}); r.code != 400 {
		t.Fatalf("missing state: %d", r.code)
	}
	must(t, s.mgr.st("clear_cached_state", nil))
	if m := obj(t, must(t, s.mgr.st("get_cached_state", nil))); len(m) != 0 {
		t.Fatalf("draft after clear: %v", m)
	}
}

// upload posts a multipart file the way the page's fetch() does.
func (b *browser) upload(field, filename string, data []byte, csrf string) resp {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, _ := w.CreateFormFile(field, filename)
	fw.Write(data)
	w.WriteField("is_private", "0")
	w.WriteField("folder", "Home")
	w.Close()
	req, _ := http.NewRequest("POST", b.e.srv.URL+"/api/upload", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	return b.do(req)
}

func TestUploadEndpoints(t *testing.T) {
	s := newStudioEnv(t)

	if r := s.guest.upload("file", "a.png", testutil.PNG, s.guest.csrf()); r.code != 401 {
		t.Fatalf("guest upload: %d", r.code)
	}
	if r := s.cand.upload("file", "a.png", testutil.PNG, s.cand.csrf()); r.code != 403 {
		t.Fatalf("candidate upload: %d", r.code)
	}
	if r := s.mgr.upload("file", "a.png", testutil.PNG, ""); r.code != 400 && r.code != 403 {
		t.Fatalf("upload without CSRF token: %d", r.code)
	}
	if s.files.Len() != 0 {
		t.Fatal("a refused upload was stored")
	}

	r := s.acme.upload("file", "../../evil.html", testutil.PNG, s.acme.csrf())
	m := obj(t, must(t, r))
	url, _ := m["file_url"].(string)
	if !strings.HasPrefix(url, "/uploads/") || !strings.HasSuffix(url, ".png") || strings.Contains(url, "evil") {
		t.Fatalf("file_url = %q (the client's file name must not be used)", url)
	}

	// Content decides, not the name or the declared type.
	for name, data := range map[string][]byte{
		"page.png":  []byte("<html><script>alert(1)</script></html>"),
		"image.svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"empty.png": {},
		"huge.png":  append(append([]byte{}, testutil.PNG...), make([]byte, core.MaxUploadBytes)...),
	} {
		if r := s.mgr.upload("file", name, data, s.mgr.csrf()); r.code != 400 {
			t.Errorf("upload of %s: %d, want 400", name, r.code)
		}
	}
	if r := s.mgr.upload("wrong_field", "a.png", testutil.PNG, s.mgr.csrf()); r.code != 400 {
		t.Errorf("upload under the wrong field: %d", r.code)
	}
	if s.files.Len() != 1 {
		t.Fatalf("%d files stored, want 1", s.files.Len())
	}

	// Served to anyone with the link, as an inert image.
	g := s.guest.get(url)
	if g.code != 200 || g.body != string(testutil.PNG) || g.hdr.Get("Content-Type") != "image/png" {
		t.Fatalf("serving upload: %d %q", g.code, g.hdr.Get("Content-Type"))
	}
	if g.hdr.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(g.hdr.Get("Content-Security-Policy"), "sandbox") ||
		!strings.Contains(g.hdr.Get("Cache-Control"), "immutable") {
		t.Fatalf("upload headers: %v", g.hdr)
	}
	for _, p := range []string{"/uploads/nope.png", "/uploads/..%2Fschema.sql", "/uploads/" + strings.Repeat("a", 20) + ".png", "/uploads/"} {
		if r := s.guest.get(p); r.code != 404 {
			t.Errorf("GET %s: %d, want 404", p, r.code)
		}
	}
}

func TestStudioAI(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 1)

	msg := func(content string) string { return jsonStr(map[string]string{"content": content}) }

	s.aiReply = msg(`[{"question":"What is DNS?","options":[{"text":"a","is_correct":true,"explanation":"e"},{"text":"b","is_correct":false}]}]`)
	// Numbers arrive as strings from the form.
	g := obj(t, must(t, s.mgr.st("generate_questions", map[string]any{
		"category": "Networking", "count": "1", "difficulty": "Medium", "question_type": "Choices", "prompt": "DNS", "mark": "2", "file_content": ""})))
	qs := arr(t, g["questions"])
	q0 := qs[0].(map[string]any)
	if len(qs) != 1 || q0["question"] != "What is DNS?" || q0["category"] != "Networking" || q0["mark"].(float64) != 2 || q0["difficulty"] != "Medium" {
		t.Fatalf("generate_questions: %v", g)
	}
	// Generated questions are drafts: nothing is saved until the user approves.
	list := arr(t, obj(t, must(t, s.mgr.st("get_category_questions", map[string]any{"category": "Networking"})))["questions"])
	if len(list) != 1 {
		t.Fatalf("generation saved questions: %d in the category", len(list))
	}

	calls := s.aiCalls
	for name, body := range map[string]map[string]any{
		"unknown category": {"category": "Ghost", "count": 1, "difficulty": "Medium", "question_type": "Choices", "prompt": "x"},
		"bad count":        {"category": "Networking", "count": 50, "difficulty": "Medium", "question_type": "Choices", "prompt": "x"},
		"count not number": {"category": "Networking", "count": "many", "difficulty": "Medium", "question_type": "Choices", "prompt": "x"},
		"no prompt":        {"category": "Networking", "count": 1, "difficulty": "Medium", "question_type": "Choices"},
	} {
		if r := s.mgr.st("generate_questions", body); r.code != 400 && r.code != 404 {
			t.Errorf("%s: %d", name, r.code)
		}
	}
	if s.aiCalls != calls {
		t.Fatal("invalid requests were sent to the AI provider")
	}

	s.aiReply = msg(`<p>DNS maps names.</p><script>alert(1)</script>`)
	h := obj(t, must(t, s.mgr.st("generate_help_text", map[string]any{
		"question": "What is DNS?", "question_type": "Choices", "category": "Networking", "text_size": "compact",
		"options": `[{"text":"a","is_correct":true},{"text":"b","is_correct":false}]`})))
	if h["help_text"] != "<p>DNS maps names.</p>" {
		t.Fatalf("help_text = %v", h["help_text"])
	}
	if r := s.mgr.st("generate_help_text", map[string]any{"question": "q", "options": "{broken"}); r.code != 400 {
		t.Fatalf("bad options: %d", r.code)
	}

	s.aiReply = `{"content":"","images":[{"image_url":{"url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString(testutil.PNG) + `"}}]}`
	im := obj(t, must(t, s.mgr.st("generate_image", map[string]any{"prompt": "a router", "style": "cartoon", "field_context": "description_image"})))
	url := im["file_url"].(string)
	if g := s.guest.get(url); g.code != 200 || g.body != string(testutil.PNG) {
		t.Fatalf("generated image not served: %d", g.code)
	}
	if r := s.mgr.st("generate_image", map[string]any{"prompt": "x", "style": "oil"}); r.code != 400 {
		t.Fatalf("bad style: %d", r.code)
	}

	// A provider failure is a 502 with a readable message, not a 500.
	s.aiReply = msg("I cannot do that")
	if r := s.mgr.st("generate_questions", map[string]any{"category": "Networking", "count": 1, "difficulty": "Medium", "question_type": "Choices", "prompt": "x"}); r.code != 502 || r.msg == "" {
		t.Fatalf("unparseable AI reply: %d %s", r.code, r.body)
	}

	// The hourly allowance stops a runaway loop.
	limited := false
	for i := 0; i < 70; i++ {
		if r := s.mgr.st("generate_help_text", map[string]any{"question": "q"}); r.code == 429 {
			limited = true
			break
		}
	}
	if !limited {
		t.Fatal("AI calls are not rate limited")
	}
}
