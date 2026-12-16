package web_test

import (
	"strings"
	"testing"
	"time"
)

func (b *browser) pt(fn string, body any) resp { return b.post("/api/partner/"+fn, body) }

// partnerExam saves an exam owned by a partner, drawing two questions from
// a category, and says whether the partner manages its questions.
func (s *studioEnv) partnerExam(title, category, partner string, manages bool) string {
	s.t.Helper()
	payload := map[string]any{
		"title": title, "exam_mode": "Exam", "duration": 30, "pass_percentage": 50, "question_type": "Choices",
		"description":      "<p>About</p>",
		"select_questions": []map[string]any{{"question_category": category, "no_of_questions": 2, "mark_per_question": 1}},
		"partner":          partner, "partner_manages_questions": manages, "enable_certification": false,
	}
	return obj(s.t, must(s.t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(payload)})))["name"].(string)
}

var partnerCalls = []string{"get_questions_by_category", "add_question_to_exam", "remove_question_from_exam", "add_candidates", "send_certificates"}

func TestPartnerExamPage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.acme, "Acme Bank", 4)
	seed(t, s.beta, "Beta Bank", 1)
	exam := s.partnerExam("Acme Exam", "Acme Bank", "Acme", true)
	locked := s.partnerExam("Locked Exam", "Acme Bank", "Acme", false)
	page := "/partner/exam/" + exam

	if r := s.guest.get(page); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	if r := s.cand.get(page); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Fatalf("candidate: %d", r.code)
	}
	for _, fn := range partnerCalls {
		if r := s.guest.pt(fn, map[string]any{}); r.code != 401 {
			t.Errorf("guest calls partner.%s: %d", fn, r.code)
		}
		if r := s.cand.pt(fn, map[string]any{}); r.code != 403 {
			t.Errorf("candidate calls partner.%s: %d", fn, r.code)
		}
	}
	if r := s.acme.get("/partner"); r.code != 302 || r.hdr.Get("Location") != "/exam-studio" {
		t.Fatalf("/partner: %d %s", r.code, r.hdr.Get("Location"))
	}
	// Another partner's exam, and one whose questions the partner does not manage.
	if r := s.beta.get(page); r.code != 403 {
		t.Fatalf("another partner: %d", r.code)
	}
	if r := s.acme.get("/partner/exam/" + locked); r.code != 403 {
		t.Fatalf("an exam the partner does not manage: %d", r.code)
	}
	if r := s.acme.get("/partner/exam/nope"); r.code != 404 {
		t.Fatalf("unknown exam: %d", r.code)
	}

	r := s.acme.get(page)
	wantPage(t, "partner exam", r, "Acme Exam", `id="partner-exam"`, `data-exam="`+exam+`"`, "Acme Bank question",
		`<option value="Acme Bank">`, "/static/js/partner.js", `id="question-total">2<`)
	// Only their own categories are on offer, and questions are listed as text.
	wantNot(t, "partner exam", r, "Beta Bank", "&lt;p&gt;")
	wantPage(t, "staff view", s.mgr.get("/partner/exam/"+locked), "Locked Exam")

	args := map[string]any{"exam_name": exam, "category": "Acme Bank"}
	opts := arr(t, must(t, s.acme.pt("get_questions_by_category", args)))
	if len(opts) != 2 || strings.Contains(opts[0].(map[string]any)["question"].(string), "<") {
		t.Fatalf("options: %v", opts)
	}
	extra := opts[0].(map[string]any)["name"].(string)
	if r := s.acme.pt("get_questions_by_category", map[string]any{"exam_name": exam, "category": "Beta Bank"}); r.code != 403 {
		t.Fatalf("options from another partner's bank: %d", r.code)
	}
	for _, fn := range []string{"get_questions_by_category", "add_question_to_exam", "remove_question_from_exam"} {
		body := map[string]any{"exam_name": exam, "category": "Acme Bank", "question_name": extra}
		if r := s.beta.pt(fn, body); r.code != 403 {
			t.Errorf("another partner calls partner.%s: %d", fn, r.code)
		}
		body["exam_name"] = locked
		if r := s.acme.pt(fn, body); r.code != 403 {
			t.Errorf("partner.%s on an exam the partner does not manage: %d", fn, r.code)
		}
	}

	add := map[string]any{"exam_name": exam, "question_name": extra}
	m := obj(t, must(t, s.acme.pt("add_question_to_exam", add)))
	if m["success"] != true || m["total"] != float64(3) {
		t.Fatalf("add: %v", m)
	}
	if r := s.acme.pt("add_question_to_exam", add); r.code != 409 {
		t.Fatalf("adding twice: %d", r.code)
	}
	if r := s.acme.postWith("/api/partner/remove_question_from_exam", add, ""); r.code == 200 {
		t.Fatal("removed without a CSRF token")
	}
	wantPage(t, "after adding", s.acme.get(page), `id="question-total">3<`)
	m = obj(t, must(t, s.acme.pt("remove_question_from_exam", add)))
	if m["total"] != float64(2) {
		t.Fatalf("remove: %v", m)
	}
	if r := s.acme.pt("remove_question_from_exam", add); r.code != 404 {
		t.Fatalf("removing twice: %d", r.code)
	}

	js := s.guest.get("/static/js/partner.js").body
	if strings.Contains(js, "innerHTML") || strings.Contains(js, "exampro.") || !strings.Contains(js, `"partner.add_question_to_exam"`) {
		t.Fatal("partner.js writes markup or calls the old API")
	}
}

func TestPartnerSchedulePage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.acme, "Acme Bank", 2)
	seed(t, s.mgr, "Networking", 2)
	exam := s.partnerExam("Acme Exam", "Acme Bank", "Acme", false)
	sched := s.mkSchedule("Acme Sitting", exam, 1)
	ours := s.mkSchedule("Our Sitting", s.mkExam("Net Basics", "Networking", ""), 1)
	page := "/partner/schedule/" + sched

	if r := s.guest.get(page); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	if r := s.cand.get(page); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Fatalf("candidate: %d", r.code)
	}
	if r := s.beta.get(page); r.code == 200 {
		t.Fatal("another partner opened the schedule")
	}
	if r := s.acme.get("/partner/schedule/" + ours); r.code == 200 {
		t.Fatal("a partner opened a schedule that is not theirs")
	}
	if r := s.acme.get("/partner/schedule/nope"); r.code != 404 {
		t.Fatalf("unknown schedule: %d", r.code)
	}

	r := s.acme.get(page)
	wantPage(t, "partner schedule", r, "Acme Exam", "Upcoming", `id="partner-schedule"`, `data-schedule="`+sched+`"`,
		`id="btn-add-candidates"`, "No candidates registered yet.", "/static/js/partner.js")
	wantNot(t, "partner schedule", r, `id="btn-send-certs"`)

	// Candidates are added from free text; people without an account are named.
	list := map[string]any{"schedule_name": sched, "email_list": "cand@example.com, beta@example.com\nnobody@example.com;cand@example.com"}
	for name, b := range map[string]*browser{"another partner": s.beta} {
		if r := b.pt("add_candidates", list); r.code == 200 {
			t.Errorf("%s added candidates", name)
		}
		if r := b.pt("send_certificates", list); r.code == 200 {
			t.Errorf("%s sent certificates", name)
		}
	}
	if r := s.acme.pt("add_candidates", map[string]any{"schedule_name": ours, "email_list": "cand@example.com"}); r.code == 200 {
		t.Fatal("a partner added candidates to a schedule that is not theirs")
	}
	if r := s.acme.pt("add_candidates", map[string]any{"schedule_name": sched, "email_list": " ,\n"}); r.code != 400 {
		t.Fatalf("empty list: %d", r.code)
	}
	if len(s.registered(sched)) != 0 || len(s.registered(ours)) != 0 {
		t.Fatalf("registered by a refused call: %v %v", s.registered(sched), s.registered(ours))
	}
	res := obj(t, must(t, s.acme.pt("add_candidates", list)))
	if res["added"] != float64(2) || len(arr(t, res["invalid_users"])) != 1 {
		t.Fatalf("add candidates: %v", res)
	}
	r = s.acme.get(page)
	wantPage(t, "with candidates", r, "cand@example.com", "beta@example.com", "Registered")
	wantNot(t, "with candidates", r, "No candidates registered yet.", "nobody@example.com")

	// The results download: own schedule only for a partner, full export for staff.
	exp := "/partner/export/results?schedule=" + strings.ReplaceAll(sched, " ", "%20")
	if r := s.acme.get(exp); r.code != 200 || !strings.HasPrefix(r.body, "Candidate,Email,Status") || !strings.Contains(r.body, "cand@example.com") {
		t.Fatalf("partner export: %d %s", r.code, r.body)
	}
	if r := s.beta.get(exp); r.code == 200 {
		t.Fatal("another partner downloaded the results")
	}
	if r := s.mgr.get(exp); r.code != 200 || !strings.HasPrefix(r.body, "Submission,Candidate") {
		t.Fatalf("staff export: %d", r.code)
	}
	if r := s.cand.get(exp); r.code == 200 {
		t.Fatal("a candidate downloaded the results")
	}

	// No certificates for an exam that gives none.
	if r := s.acme.pt("send_certificates", map[string]any{"schedule_name": sched}); r.code == 200 {
		t.Fatalf("certificates for an exam without certification: %s", r.body)
	}

	// Once it is over nobody else can be added.
	clock.Advance(3 * time.Hour)
	r = s.acme.get(page)
	wantPage(t, "completed", r, "Completed")
	wantNot(t, "completed", r, `id="btn-add-candidates"`, `id="btn-send-certs"`)
}
