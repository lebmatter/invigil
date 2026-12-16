package web_test

import (
	"strings"
	"testing"
	"time"
)

func (b *browser) pr(fn string, body any) resp { return b.post("/api/proctor/"+fn, body) }

func TestProctorPage(t *testing.T) {
	s := newSitting(t)
	// The proctor logged in before being made an examiner; a fresh login
	// carries the role.
	proctor := s.login("proctor@example.com", pw)

	// Only proctors and staff reach the page or its API.
	if r := s.guest.get("/proctor"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	for name, b := range map[string]*browser{"candidate": s.cand, "partner": s.acme} {
		if r := b.get("/proctor"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("%s opens /proctor: %d %s", name, r.code, r.hdr.Get("Location"))
		}
		for _, fn := range []string{"get_proctor_candidates", "get_latest_messages", "proctor_video_list_batch", "get_submission_gaze_data"} {
			if r := b.pr(fn, map[string]any{"exam_submission": s.sub, "exam_submissions": []string{s.sub}}); r.code != 403 {
				t.Errorf("%s calls proctor.%s: %d", name, fn, r.code)
			}
		}
	}
	if r := s.guest.pr("get_proctor_candidates", nil); r.code != 401 {
		t.Fatalf("guest API: %d", r.code)
	}

	// An hour before: the session is announced.
	r := proctor.get("/proctor")
	wantPage(t, "upcoming", r, "Upcoming Proctoring Session", "1 proctoring session scheduled", "2 assigned candidates")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("proctor page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}
	// Staff with nothing assigned get the empty board.
	wantPage(t, "manager", s.mgr.get("/proctor"), "No Exams to Proctor")

	// Open: both candidates are pending.
	clock.Advance(61 * time.Minute)
	r = proctor.get("/proctor")
	wantPage(t, "pending", r, "Proctor Dashboard", `pendingCandidates: [{`, `"name":"`+s.sub+`"`, `"name":"`+s.otherSub+`"`,
		`submissions: []`, "/static/js/proctorutils.js", "/static/js/video_player.js", "/static/css/proctor.css")
	wantNot(t, "pending", r, "No Exams to Proctor", "api-utils.js")

	// One starts, chats and trips a warning.
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	must(t, s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "<img src=x onerror=alert(1)>", "type_of_message": "General"}))
	s.bucket.Add(s.sub+"/1700000000000-aaaaaaaa.webm", 10)

	board := obj(t, must(t, proctor.pr("get_proctor_candidates", nil)))
	live := arr(t, board["live_submissions"])
	if len(live) != 1 || len(arr(t, board["pending_candidates"])) != 1 || len(arr(t, board["terminated_candidates"])) != 0 {
		t.Fatalf("board: %v", board)
	}
	l := live[0].(map[string]any)
	if l["name"] != s.sub || l["status"] != "Started" || l["enable_video_proctoring"] != true || l["enable_chat"] != true ||
		l["candidate_name"] != "Test User" || l["warning_message_count"] != float64(0) {
		t.Fatalf("live candidate: %v", l)
	}
	msgs := arr(t, must(t, proctor.pr("get_latest_messages", nil)))
	if len(msgs) != 1 || msgs[0].(map[string]any)["exam_submission"] != s.sub ||
		msgs[0].(map[string]any)["message"] != "<img src=x onerror=alert(1)>" {
		t.Fatalf("latest messages: %v", msgs)
	}
	// The candidate's text reaches the page as data in a script, never as markup.
	r = proctor.get("/proctor")
	wantPage(t, "live", r, `"exam_submission":"`+s.sub+`"`)
	wantNot(t, "live", r, "<img src=x onerror")

	// Recordings for the whole board in one call, the ids sent as the page
	// sends them (a JSON string).
	res := obj(t, must(t, proctor.pr("proctor_video_list_batch", map[string]any{
		"exam_submissions": jsonStr([]string{s.sub, s.otherSub, "nope"})})))["results"].(map[string]any)
	if len(res) != 2 || len(res[s.sub].(map[string]any)["videos"].(map[string]any)) != 1 {
		t.Fatalf("video batch: %v", res)
	}
	if res := obj(t, must(t, proctor.pr("proctor_video_list_batch", map[string]any{})))["results"].(map[string]any); len(res) != 0 {
		t.Fatalf("empty batch: %v", res)
	}

	g := obj(t, must(t, proctor.pr("get_submission_gaze_data", me)))
	if _, ok := g["retina_location_log"].([]any); !ok || g["exam_started_time"] == nil {
		t.Fatalf("gaze data: %v", g)
	}
	if r := proctor.pr("get_submission_gaze_data", map[string]any{}); r.code != 400 {
		t.Fatalf("gaze data without a submission: %d", r.code)
	}

	// A second proctor on the same schedule sees none of the first one's
	// candidates, in any call.
	s.user("p2@example.com", pw)
	must(t, s.mgr.st("set_schedule_examiners", map[string]any{"schedule": s.sched, "examiners": []map[string]any{
		{"examiner": "proctor@example.com", "can_proctor": true}, {"examiner": "p2@example.com", "can_proctor": true}}}))
	p2 := s.login("p2@example.com", pw)
	mine := map[string]bool{}
	b2 := obj(t, must(t, p2.pr("get_proctor_candidates", nil)))
	for _, k := range []string{"live_submissions", "pending_candidates", "terminated_candidates"} {
		for _, c := range arr(t, b2[k]) {
			mine[c.(map[string]any)["name"].(string)] = true
		}
	}
	for _, id := range []string{s.sub, s.otherSub} {
		if mine[id] {
			continue // rebalanced to the second proctor
		}
		res := obj(t, must(t, p2.pr("proctor_video_list_batch", map[string]any{"exam_submissions": []string{id}})))["results"].(map[string]any)
		if len(res) != 0 {
			t.Errorf("second proctor lists recordings of %s", id)
		}
		if r := p2.pr("get_submission_gaze_data", map[string]any{"exam_submission": id}); r.code != 403 {
			t.Errorf("second proctor reads gaze data of %s: %d", id, r.code)
		}
		if r := p2.sub("terminate_exam", map[string]any{"exam_submission": id}); r.code != 403 {
			t.Errorf("second proctor terminates %s: %d", id, r.code)
		}
	}
	if len(mine) == 2 {
		t.Fatal("rebalancing gave every candidate to the second proctor")
	}
}

func TestDashboardProctorCards(t *testing.T) {
	s := newSitting(t)
	proctor := s.login("proctor@example.com", pw)

	r := proctor.get("/dashboard?tab=upcoming")
	wantPage(t, "upcoming", r, "Your live and upcoming exams and proctoring.", "Proctoring", "2 candidates assigned.", "View Schedule", `href="/proctor"`)

	clock.Advance(61 * time.Minute)
	r = proctor.get("/dashboard")
	wantPage(t, "live", r, "2 candidates to proctor.", "Open Proctor View", "kind-proctor")
	// Proctoring is not an exam to be sent to.
	wantNot(t, "live", r, "liveExamBanner")

	// Candidates see no proctoring cards.
	wantNot(t, "candidate", s.cand.get("/dashboard"), "Proctoring", "kind-proctor")
}
