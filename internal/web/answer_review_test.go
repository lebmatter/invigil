package web_test

import (
	"strings"
	"testing"
	"time"
)

// The result page offers "Review answers" when the exam or its schedule
// allows it, and the review page shows the paper with the correct answers.
func TestAnswerReviewPage(t *testing.T) {
	s := newSitting(t)
	me := map[string]any{"exam_submission": s.sub}
	result, review := "/exam/"+s.sub, "/exam/"+s.sub+"/review"

	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", me))
	q := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q["name"], "answer": "1", "markdflater": 0}))
	must(t, s.cand.sub("end_exam", me))

	// Before the score is shown the review sends the candidate back to the
	// result page, which says why.
	if r := s.cand.get(review); r.code != 302 || r.hdr.Get("Location") != result {
		t.Fatalf("review before the score: %d %q", r.code, r.hdr.Get("Location"))
	}
	clock.Advance(time.Hour)

	// The exam does not allow it (the default).
	wantNot(t, "review off", s.cand.get(result), "Review answers", review)
	if r := s.cand.get(review); r.code != 302 {
		t.Fatalf("review while off: %d", r.code)
	}

	// The schedule turns it on, from the studio.
	m := obj(t, must(t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(map[string]any{
		"name": s.sched, "answer_review": "Allow"})})))
	if m["answer_review"] != "Allow" {
		t.Fatalf("saved schedule: %v", m)
	}
	wantPage(t, "review on", s.cand.get(result), "Review answers", `href="`+review+`"`)
	for name, b := range map[string]*browser{"candidate": s.cand, "manager": s.mgr} {
		r := b.get(review)
		wantPage(t, "review for "+name, r, "Review answers", "Finals", "Question 1", "Question 2",
			"Your answer", "Correct answer", "Not answered", "/static/js/exam-review.js", "/static/css/exam-review.css",
			`href="`+result+`"`)
		if r.hdr.Get("Cache-Control") != "no-store" {
			t.Errorf("review page is cacheable: %q", r.hdr.Get("Cache-Control"))
		}
	}
	// Nobody else.
	for name, b := range map[string]*browser{"other candidate": s.other, "proctor": s.proctor} {
		if r := b.get(review); r.code != 403 || strings.Contains(r.body, "Correct answer") {
			t.Errorf("%s reads the review: %d", name, r.code)
		}
	}
	if r := s.guest.get(review); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Errorf("guest: %d", r.code)
	}

	// The schedule turns it off again, over the exam's setting.
	must(t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(map[string]any{"name": s.exam, "allow_answer_review": true})}))
	must(t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(map[string]any{"name": s.sched, "answer_review": "Do Not Allow"})}))
	wantNot(t, "schedule off", s.cand.get(result), "Review answers")
	must(t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(map[string]any{"name": s.sched, "answer_review": "Exam Setting"})}))
	wantPage(t, "exam on", s.cand.get(result), "Review answers")
}
