package web_test

import (
	"regexp"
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
		`submissions: []`, "/static/js/api-utils.js", "/static/js/proctorutils.js", "/static/js/video_player.js", "/static/css/proctor.css")
	wantNot(t, "pending", r, "No Exams to Proctor")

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
	// With since (the newest chunk the page has, per tile, also as a JSON
	// string), only newer chunks come back.
	s.bucket.Add(s.sub+"/1700000600000-bbbbbbbb.webm", 10)
	res = obj(t, must(t, proctor.pr("proctor_video_list_batch", map[string]any{
		"exam_submissions": jsonStr([]string{s.sub}),
		"since":            jsonStr(map[string]string{s.sub: "1700000500000-cccccccc"})})))["results"].(map[string]any)
	if v := res[s.sub].(map[string]any)["videos"].(map[string]any); len(v) != 1 || v["1700000600000-bbbbbbbb"] == nil {
		t.Fatalf("video batch since: %v", res)
	}
	// The server's clock comes along for the page's offline check.
	if now := obj(t, must(t, proctor.pr("proctor_video_list_batch", map[string]any{})))["now"]; now != float64(clock.Now().UnixMilli()) {
		t.Fatalf("now = %v, want %d", now, clock.Now().UnixMilli())
	}
	if r := proctor.pr("proctor_video_list_batch", map[string]any{"exam_submissions": jsonStr([]string{s.sub}), "since": "[1,2]"}); r.code != 400 {
		t.Fatalf("since that is not an object: %d", r.code)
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

func TestProctorArchivePage(t *testing.T) {
	s := newSitting(t)
	proctor := s.login("proctor@example.com", pw)
	path := "/proctor-archive?exam_schedule=" + s.sched

	if r := s.guest.get(path); r.code != 302 {
		t.Fatalf("guest: %d", r.code)
	}
	if r := s.cand.get(path); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Fatalf("candidate: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := proctor.get("/proctor-archive"); r.code != 400 {
		t.Fatalf("no schedule: %d", r.code)
	}
	if r := proctor.get("/proctor-archive?exam_schedule=nope"); r.code != 404 {
		t.Fatalf("unknown schedule: %d", r.code)
	}
	// The archive opens only when the schedule is over.
	if r := proctor.get(path); r.code != 400 || !strings.Contains(r.body, "only available for completed schedules") {
		t.Fatalf("schedule not completed: %d", r.code)
	}

	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	must(t, s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "all good", "type_of_message": "General"}))
	must(t, s.cand.sub("end_exam", me))
	clock.Advance(2 * time.Hour)

	// Finished and missed papers are both listed.
	for name, b := range map[string]*browser{"proctor": proctor, "manager": s.mgr} {
		r := b.get(path)
		wantPage(t, "archive for "+name, r, "Proctor Archive", "Finals &middot;", "30 min",
			`"name":"`+s.sub+`"`, `"status":"Submitted"`, `"name":"`+s.otherSub+`"`, `"status":"Not Attempted"`,
			`"message":"all good"`, `"message":"No messages"`, `examSchedule: "`+s.sched+`"`,
			"/static/js/proctor_archive_utils.js", "/static/js/api-utils.js", "/static/js/video_player.js")
	}
	flag := regexp.MustCompile(`isManager:\s*(true|false)`)
	if m := flag.FindStringSubmatch(s.mgr.get(path).body); m == nil || m[1] != "true" {
		t.Errorf("manager flag: %v", m)
	}
	if m := flag.FindStringSubmatch(proctor.get(path).body); m == nil || m[1] != "false" {
		t.Errorf("proctor flag: %v", m)
	}

	// A proctor with no candidates on the schedule sees an empty archive.
	s.user("idle-proctor@example.com", pw, "proctor")
	r := s.login("idle-proctor@example.com", pw).get(path)
	wantPage(t, "another proctor", r, "No Submissions Found")
	wantNot(t, "another proctor", r, s.sub, s.otherSub)

	// The archive's calls work for the proctor after the exam is over.
	must(t, proctor.sub("exam_video_list", me))
	must(t, proctor.sub("get_screenshot_list", me))
	must(t, proctor.sub("exam_messages", me))
	must(t, proctor.pr("get_submission_gaze_data", me))
}

func TestOverviewProctorCards(t *testing.T) {
	s := newSitting(t)
	proctor := s.login("proctor@example.com", pw)

	// A proctor's sessions are in the overview's Proctoring section.
	r := proctor.get("/studio")
	wantPage(t, "upcoming", r, `id="proctoring"`, "Proctoring", "2 candidates assigned.", "View Schedule", `href="/proctor"`)

	clock.Advance(61 * time.Minute)
	r = proctor.get("/studio")
	wantPage(t, "live", r, "2 candidates to proctor.", "Open Proctor View", "kind-proctor")
	// Proctoring is not an exam to be sent to.
	wantNot(t, "live", r, "liveExamBanner")

	// Candidates see no proctoring cards.
	wantNot(t, "candidate", s.cand.get("/my-exams"), "Proctoring", "kind-proctor")
}
