package web_test

import (
	"strings"
	"testing"
	"time"
)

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

// The calls a partner makes in the studio on their own exams and schedules.
var partnerCalls = []string{"get_exam_questions", "get_exam_question_options", "add_exam_question", "remove_exam_question",
	"add_candidates_to_schedule", "send_certificates"}

// The partner pages are gone: partners work in the studio.
func TestPartnerPagesGone(t *testing.T) {
	s := newStudioEnv(t)
	for _, u := range []string{"/partner", "/partner/exam/x", "/partner/schedule/x", "/partner/export/results?schedule=x", "/static/js/partner.js"} {
		if r := s.acme.get(u); r.code != 404 {
			t.Errorf("%s: %d", u, r.code)
		}
	}
	if r := s.acme.post("/api/partner/add_candidates", map[string]any{}); r.code != 404 {
		t.Errorf("/api/partner: %d", r.code)
	}
}

// A partner hand-picks the questions of their exams that say so, in the
// studio's Questions dialog.
func TestPartnerPicksQuestions(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.acme, "Acme Bank", 4)
	seed(t, s.beta, "Beta Bank", 1)
	exam := s.partnerExam("Acme Exam", "Acme Bank", "Acme", true)
	locked := s.partnerExam("Locked Exam", "Acme Bank", "Acme", false)

	for _, fn := range partnerCalls {
		if r := s.guest.st(fn, map[string]any{}); r.code != 401 {
			t.Errorf("guest calls studio.%s: %d", fn, r.code)
		}
		if r := s.cand.st(fn, map[string]any{}); r.code != 403 {
			t.Errorf("candidate calls studio.%s: %d", fn, r.code)
		}
	}
	// The exam's flag reaches the studio, which offers the dialog on it.
	got := names(t, must(t, s.acme.st("get_exams", map[string]any{})))
	if got[exam]["partner_manages_questions"] != true || got[locked]["partner_manages_questions"] != false {
		t.Fatalf("exams: %v", got)
	}

	m := obj(t, must(t, s.acme.st("get_exam_questions", map[string]any{"exam": exam})))
	if m["total"] != float64(2) || len(arr(t, m["questions"])) != 2 {
		t.Fatalf("questions: %v", m)
	}
	if q := arr(t, m["questions"])[0].(map[string]any); strings.Contains(q["question"].(string), "<") || q["category"] != "Acme Bank" {
		t.Fatalf("question listed as %v", q)
	}
	if r := s.acme.st("get_exam_questions", map[string]any{"exam": "nope"}); r.code != 404 {
		t.Fatalf("unknown exam: %d", r.code)
	}

	opts := arr(t, must(t, s.acme.st("get_exam_question_options", map[string]any{"exam": exam, "category": "Acme Bank"})))
	if len(opts) != 2 || strings.Contains(opts[0].(map[string]any)["question"].(string), "<") {
		t.Fatalf("options: %v", opts)
	}
	extra := opts[0].(map[string]any)["name"].(string)
	if r := s.acme.st("get_exam_question_options", map[string]any{"exam": exam, "category": "Beta Bank"}); r.code != 403 {
		t.Fatalf("options from another partner's bank: %d", r.code)
	}
	for _, fn := range partnerCalls[:4] {
		body := map[string]any{"exam": exam, "category": "Acme Bank", "question": extra}
		if r := s.beta.st(fn, body); r.code != 403 {
			t.Errorf("another partner calls studio.%s: %d", fn, r.code)
		}
		body["exam"] = locked
		if r := s.acme.st(fn, body); r.code != 403 {
			t.Errorf("studio.%s on an exam the partner does not manage: %d", fn, r.code)
		}
	}
	// Staff may pick the questions of any exam.
	must(t, s.mgr.st("get_exam_questions", map[string]any{"exam": locked}))

	add := map[string]any{"exam": exam, "question": extra}
	if m := obj(t, must(t, s.acme.st("add_exam_question", add))); m["total"] != float64(3) {
		t.Fatalf("add: %v", m)
	}
	if r := s.acme.st("add_exam_question", add); r.code != 409 {
		t.Fatalf("adding twice: %d", r.code)
	}
	if r := s.acme.postWith("/api/studio/remove_exam_question", add, ""); r.code == 200 {
		t.Fatal("removed without a CSRF token")
	}
	if m := obj(t, must(t, s.acme.st("get_exam_questions", map[string]any{"exam": exam}))); m["total"] != float64(3) {
		t.Fatalf("after adding: %v", m)
	}
	if m := obj(t, must(t, s.acme.st("remove_exam_question", add))); m["total"] != float64(2) {
		t.Fatalf("remove: %v", m)
	}
	if r := s.acme.st("remove_exam_question", add); r.code != 404 {
		t.Fatalf("removing twice: %d", r.code)
	}

	js := s.guest.get("/static/js/exam-studio.js").body
	for _, call := range []string{`"studio.get_exam_questions"`, `"studio.add_exam_question"`, `"studio.remove_exam_question"`, `"studio.send_certificates"`, "/api/studio/export_results"} {
		if !strings.Contains(js, call) {
			t.Errorf("exam-studio.js does not call %s", call)
		}
	}
	if strings.Contains(js, `"partner.`) {
		t.Error("exam-studio.js still calls the partner API")
	}
}

// A partner runs their schedules in the studio: candidates, certificates and
// the results download, and nothing of anyone else's.
func TestPartnerRunsSchedules(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.acme, "Acme Bank", 2)
	seed(t, s.mgr, "Networking", 2)
	exam := s.partnerExam("Acme Exam", "Acme Bank", "Acme", false)
	sched := s.mkSchedule("Acme Sitting", exam, 1)
	ours := s.mkSchedule("Our Sitting", s.mkExam("Net Basics", "Networking", ""), 1)

	// Their schedule is in the studio, the other is not.
	if got := names(t, must(t, s.acme.st("get_exam_schedules", map[string]any{"exam": exam}))); got[sched] == nil {
		t.Fatalf("schedules: %v", got)
	}
	if r := s.acme.st("get_schedule_candidates", map[string]any{"schedule": ours}); r.code == 200 {
		t.Fatal("a partner read the candidates of a schedule that is not theirs")
	}
	if r := s.beta.st("get_schedule_candidates", map[string]any{"schedule": sched}); r.code == 200 {
		t.Fatal("another partner read the candidates")
	}

	// Candidates are added from free text; people without an account, and
	// accounts that are not candidates (beta's partner user), are named.
	list := map[string]any{"schedule_name": sched, "emails": "cand@example.com, beta@example.com\nnobody@example.com;cand@example.com"}
	if r := s.beta.st("add_candidates_to_schedule", list); r.code == 200 {
		t.Error("another partner added candidates")
	}
	if r := s.acme.st("add_candidates_to_schedule", map[string]any{"schedule_name": ours, "emails": "cand@example.com"}); r.code == 200 {
		t.Fatal("a partner added candidates to a schedule that is not theirs")
	}
	if len(s.registered(sched)) != 0 || len(s.registered(ours)) != 0 {
		t.Fatalf("registered by a refused call: %v %v", s.registered(sched), s.registered(ours))
	}
	res := obj(t, must(t, s.acme.st("add_candidates_to_schedule", list)))
	if res["added"] != float64(1) || len(arr(t, res["invalid_users"])) != 2 {
		t.Fatalf("add candidates: %v", res)
	}
	cands := arr(t, must(t, s.acme.st("get_schedule_candidates", map[string]any{"schedule": sched})))
	if len(cands) != 1 {
		t.Fatalf("candidates: %v", cands)
	}

	// The results download: own schedule only for a partner, full export for staff.
	exp := "/api/studio/export_results?schedule=" + strings.ReplaceAll(sched, " ", "%20")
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

	// No certificates for an exam that gives none, nor for someone else's schedule.
	if r := s.acme.st("send_certificates", map[string]any{"schedule": sched}); r.code == 200 {
		t.Fatalf("certificates for an exam without certification: %s", r.body)
	}
	if r := s.beta.st("send_certificates", map[string]any{"schedule": sched}); r.code == 200 {
		t.Fatal("another partner sent certificates")
	}

	// Once it is over nobody else can be added.
	clock.Advance(3 * time.Hour)
	if r := s.acme.st("add_candidates_to_schedule", map[string]any{"schedule_name": sched, "emails": "beta@example.com"}); r.code == 200 {
		t.Fatal("added a candidate to a completed schedule")
	}
}
