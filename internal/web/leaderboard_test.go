package web_test

import (
	"strings"
	"testing"
	"time"
)

func TestLeaderboardPage(t *testing.T) {
	s := newSitting(t)
	path := "/leaderboard/" + s.sub
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	q := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q["name"], "answer": "1", "markdflater": 0}))
	must(t, s.cand.sub("end_exam", me))

	if r := s.guest.get(path); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	// The exam has no leaderboard yet.
	r := s.cand.get(path)
	wantPage(t, "disabled", r, "Not Available", "Leaderboard is not enabled for this exam.")
	wantNot(t, "disabled", r, "Rankings", "Your Performance")

	if _, err := tdb.DB.Exec(`UPDATE exams SET leaderboard = 'Exam Level', show_result = 'After Exam Submission'`); err != nil {
		t.Fatal(err)
	}
	r = s.cand.get(path)
	wantPage(t, "leaderboard", r, "Rankings", "Your Performance", "Finals", "user-rank-highlight", "rank-gold", "#1",
		"/static/css/leaderboard.css", "/static/js/leaderboard.js", "50.0")
	// Names only: nobody else's email address, and the viewer's own only in
	// the header's account menu.
	wantNot(t, "leaderboard", r, "other@example.com", "proctor@example.com")
	if _, page, ok := strings.Cut(r.body, "<main"); !ok || strings.Contains(page, "cand@example.com") {
		t.Error("the leaderboard shows the viewer's email address")
	}
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("leaderboard is cacheable")
	}

	// Another candidate cannot open it through someone else's submission.
	if r := s.other.get(path); r.code != 403 {
		t.Fatalf("another candidate: %d", r.code)
	}
	if r := s.cand.get("/leaderboard/nope"); r.code != 404 {
		t.Fatalf("unknown submission: %d", r.code)
	}
	wantPage(t, "manager", s.mgr.get(path), "Rankings")
	// The dashboard links to it.
	wantPage(t, "dashboard", s.cand.get("/my-exams"), path)
}
