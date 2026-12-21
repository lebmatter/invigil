package web_test

import (
	"bufio"
	"bytes"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/realtime"
	"github.com/lebmatter/invigil/models"
)

// sitting is a schedule about to open, with two registered candidates and
// a proctor. The exam has two one-mark choice questions ("1" is right),
// lasts 30 minutes, records video and allows three tab changes.
type sitting struct {
	*studioEnv
	exam, sched       string
	sub, otherSub     string
	other, proctor    *browser
	proctorID, candID int64
}

func newSitting(t *testing.T) *sitting {
	t.Helper()
	s := &sitting{studioEnv: newStudioEnv(t)}
	seed(t, s.mgr, "Networking", 2)
	s.exam = s.mkExam("Finals", "Networking", "")
	s.sched = s.mkSchedule("Sitting", s.exam, 1)
	s.proctorID = s.user("proctor@example.com", pw).ID
	s.user("other@example.com", pw)
	must(t, s.mgr.st("set_schedule_examiners", map[string]any{"schedule": s.sched,
		"examiners": []map[string]any{{"examiner": "proctor@example.com", "can_proctor": true, "can_evaluate": false}}}))
	must(t, s.mgr.st("add_candidates_to_schedule", map[string]any{"schedule_name": s.sched, "emails": "cand@example.com, other@example.com"}))
	for _, c := range arr(t, must(t, s.mgr.st("get_schedule_candidates", map[string]any{"schedule": s.sched}))) {
		row := c.(map[string]any)
		if row["candidate"] == "cand@example.com" {
			s.sub = row["name"].(string)
		} else {
			s.otherSub = row["name"].(string)
		}
	}
	u, err := s.core.GetUserByEmail("cand@example.com")
	if err != nil {
		t.Fatal(err)
	}
	s.candID = u.ID
	s.other = s.login("other@example.com", pw)
	s.proctor = s.login("proctor@example.com", pw)
	return s
}

func (b *browser) sub(fn string, body any) resp { return b.post("/api/submission/"+fn, body) }

// status reads a submission's status as the manager sees it in the studio.
func (s *sitting) status(id string) string {
	s.t.Helper()
	for _, c := range arr(s.t, must(s.t, s.mgr.st("get_schedule_candidates", map[string]any{"schedule": s.sched}))) {
		if row := c.(map[string]any); row["name"] == id {
			return row["status"].(string)
		}
	}
	s.t.Fatalf("submission %s not found", id)
	return ""
}

// The whole candidate journey, with arguments shaped the way the exam page
// sends them (numbers as strings, flags as 0/1).
func TestExamOverHTTP(t *testing.T) {
	s := newSitting(t)
	me := map[string]any{"exam_submission": s.sub}

	if r := s.cand.sub("start_exam", me); r.code != 400 || !strings.Contains(r.body, "can be started only after") {
		t.Fatalf("early start: %d %s", r.code, r.body)
	}
	clock.Advance(61 * time.Minute)
	started := obj(t, must(t, s.cand.sub("start_exam", me)))
	end, err := time.Parse(time.RFC3339, started["end_time"].(string))
	if err != nil {
		t.Fatalf("end_time %q is not RFC 3339: %v", started["end_time"], err)
	}
	if want := clock.Now().Add(29 * time.Minute); !end.Equal(want) {
		t.Fatalf("end_time = %v, want %v", end, want)
	}

	q1 := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": "1"})))
	if q1["qs_no"].(float64) != 1 || q1["type"] != "Choices" || q1["option_1"] != "right" || q1["multiple"] != false {
		t.Fatalf("question: %v", q1)
	}
	for _, leak := range []string{"is_correct_1", "explanation_1", "mark"} {
		if _, there := q1[leak]; there {
			t.Fatalf("question carries %s", leak)
		}
	}
	// qsno defaults to the first question.
	if q := obj(t, must(t, s.cand.sub("get_question", me))); q["name"] != q1["name"] {
		t.Fatal("default question is not the first")
	}
	if r := s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": "two"}); r.code != 400 {
		t.Fatalf("bad qsno: %d", r.code)
	}

	saved := obj(t, must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q1["name"], "qs_no": "1", "answer": "1", "markdflater": 0})))
	if saved["qs_no"].(float64) != 1 || saved["qs_name"] != q1["name"] {
		t.Fatalf("saved: %v", saved)
	}
	if _, told := saved["is_correct"]; told {
		t.Fatal("correctness revealed during the exam")
	}
	q2 := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 2})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q2["name"], "qs_no": 2, "answer": 2, "markdflater": "1"}))
	if r := s.cand.sub("submit_question_response", map[string]any{"exam_submission": s.sub, "answer": "1"}); r.code != 400 {
		t.Fatalf("answer without a question: %d", r.code)
	}

	o := obj(t, must(t, s.cand.sub("exam_overview", me)))
	submitted := o["submitted"].(map[string]any)
	if o["total_questions"].(float64) != 2 || o["total_answered"].(float64) != 1 || o["total_marked_for_later"].(float64) != 1 ||
		submitted["1"].(map[string]any)["answer"] != "1" || submitted["2"].(map[string]any)["marked_for_later"] != true {
		t.Fatalf("overview: %v", o)
	}

	// Chat, warnings and what the proctor sees.
	if r := obj(t, must(t, s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "hello <b>there</b>", "type_of_message": "General", "warning_type": ""}))); r["status"].(float64) != 1 {
		t.Fatalf("post: %v", r)
	}
	must(t, s.proctor.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "eyes on your screen", "type_of_message": "Warning"}))
	msgs := arr(t, obj(t, must(t, s.proctor.sub("exam_messages", me)))["messages"])
	first, second := msgs[0].(map[string]any), msgs[1].(map[string]any)
	if len(msgs) != 2 || first["from"] != "Candidate" || first["message"] != "hello <b>there</b>" || first["type_of_message"] != "General" ||
		second["from"] != "Proctor" || second["type_of_message"] != "Warning" {
		t.Fatalf("messages: %v", msgs)
	}
	if _, err := time.Parse(time.RFC3339Nano, first["creation"].(string)); err != nil {
		t.Fatalf("creation %q is not a timestamp", first["creation"])
	}

	// Recording uploads: a ticket for exactly this chunk, to this server.
	if r := s.cand.sub("get_video_upload_url", me); r.code != 400 || !strings.Contains(r.body, "chunk_size is required") {
		t.Fatalf("no chunk_size: %d %s", r.code, r.body)
	}
	tk := obj(t, must(t, s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": "2048"})))
	if !strings.HasPrefix(tk["key"].(string), s.sub+"/") || tk["method"] != "PUT" || tk["expected_size"].(float64) != 2048 ||
		tk["headers"].(map[string]any)["Content-Type"] != "video/webm" || !strings.HasPrefix(tk["url"].(string), "/api/media/upload/") {
		t.Fatalf("ticket: %v", tk)
	}
	chunk := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Repeat([]byte{7}, 2044)...)
	put := func(b *browser, url string, body []byte, csrf string) resp {
		req, _ := http.NewRequest(http.MethodPut, b.e.srv.URL+url, bytes.NewReader(body))
		req.Header.Set("Content-Type", "video/webm")
		if csrf != "" {
			req.Header.Set("X-CSRF-Token", csrf)
		}
		return b.do(req)
	}
	// The page's CSRF token is required, and a signed-in user.
	if r := put(s.cand, tk["url"].(string), chunk, ""); r.code != 400 && r.code != 403 {
		t.Fatalf("upload without CSRF: %d %s", r.code, r.body)
	}
	if r := put(s.guest, tk["url"].(string), chunk, s.guest.csrf()); r.code != 401 {
		t.Fatalf("upload by a guest: %d %s", r.code, r.body)
	}
	if r := put(s.cand, tk["url"].(string), chunk, s.cand.csrf()); r.code != 204 {
		t.Fatalf("upload: %d %s", r.code, r.body)
	}
	if !bytes.Equal(s.bucket.Data[tk["key"].(string)], chunk) {
		t.Fatal("the chunk did not reach the bucket")
	}
	if r := put(s.cand, tk["url"].(string), chunk, s.cand.csrf()); r.code != 410 {
		t.Fatalf("second upload with one ticket: %d %s", r.code, r.body)
	}
	if r := s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": 2048}); r.code != 429 {
		t.Fatalf("second ticket at once: %d", r.code)
	}
	// This exam does not record the screen.
	if r := s.cand.sub("get_screenshot_upload_url", map[string]any{"exam_submission": s.sub, "file_size": 1000}); r.code != 403 {
		t.Fatalf("screenshot ticket: %d", r.code)
	}

	// Tracking arrives as one "info" argument holding JSON text.
	info := `{"exam_submission": "` + s.sub + `", "faceCountChanges": 2, "totalAwayTime": 4.5, "totalDistractedTime": 1, "retinaLocations": [{"x": 0.5, "y": 0.5}]}`
	if r := obj(t, must(t, s.cand.sub("post_tracking_info", map[string]any{"info": info}))); r["status"] != "success" {
		t.Fatalf("tracking: %v", r)
	}
	if r := s.cand.sub("post_tracking_info", map[string]any{}); r.code != 400 {
		t.Fatalf("tracking without info: %d", r.code)
	}
	if r := s.cand.sub("post_tracking_info", map[string]any{"info": map[string]any{"faceCountChanges": 1}}); r.code != 400 {
		t.Fatalf("tracking without a submission: %d", r.code)
	}
	got, err := s.core.Submission(&models.User{ID: s.candID}, s.sub)
	if err != nil || got.FaceCountChanges != 2 || got.TotalAwayTime != 4.5 {
		t.Fatalf("tracking stored: %+v %v", got, err)
	}

	// Recordings are for the proctor.
	vids := obj(t, must(t, s.proctor.sub("exam_video_list", me)))["videos"].(map[string]any)
	name := strings.TrimSuffix(strings.TrimPrefix(tk["key"].(string), s.sub+"/"), ".webm")
	url, _ := vids[name].(string)
	if len(vids) != 1 || url != "/api/media/recording/"+tk["key"].(string) {
		t.Fatalf("videos: %v", vids)
	}
	get := func(b *browser, rng string) resp {
		req, _ := http.NewRequest(http.MethodGet, b.e.srv.URL+url, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		return b.do(req)
	}
	r := get(s.proctor, "")
	if r.code != 200 || r.body != string(chunk) || r.hdr.Get("Content-Type") != "video/webm" || r.hdr.Get("Accept-Ranges") != "bytes" ||
		r.hdr.Get("Content-Length") != "2048" || !strings.Contains(r.hdr.Get("Cache-Control"), "private") ||
		!strings.Contains(r.hdr.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("playback: %d %v", r.code, r.hdr)
	}
	if r := get(s.proctor, "bytes=0-3"); r.code != 206 || r.body != string(chunk[:4]) || r.hdr.Get("Content-Range") != "bytes 0-3/2048" {
		t.Fatalf("range playback: %d %q %v", r.code, r.body, r.hdr)
	}
	if r := get(s.proctor, "bytes=5000-6000"); r.code != 416 {
		t.Fatalf("bad range: %d", r.code)
	}
	if r := get(s.cand, ""); r.code != 403 {
		t.Fatalf("the candidate played their recording: %d", r.code)
	}
	if r := get(s.guest, ""); r.code != 401 {
		t.Fatalf("a guest played a recording: %d", r.code)
	}
	if shots := arr(t, obj(t, must(t, s.proctor.sub("get_screenshot_list", me)))["screenshots"]); len(shots) != 0 {
		t.Fatalf("screenshots: %v", shots)
	}

	// Submit. Results of this exam wait for the schedule to finish.
	if r := obj(t, must(t, s.cand.sub("end_exam", me))); r["show_result"].(float64) != 0 {
		t.Fatalf("end: %v", r)
	}
	if s.status(s.sub) != "Submitted" {
		t.Fatalf("status: %s", s.status(s.sub))
	}
	for _, fn := range []string{"get_question", "start_exam"} {
		if r := s.cand.sub(fn, me); r.code != 400 || !strings.Contains(r.body, "submitted") {
			t.Fatalf("%s after submission: %d %s", fn, r.code, r.body)
		}
	}
	if r := s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "wait"}); r.code != 409 {
		t.Fatalf("message after submission: %d", r.code)
	}
	// What the page recorded before the end may still be sent for ten
	// minutes; then no more.
	clock.Advance(6 * time.Second)
	if r := s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": 10}); r.code != 200 {
		t.Fatalf("upload just after submission: %d %s", r.code, r.body)
	}
	clock.Advance(11 * time.Minute)
	if r := s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": 10}); r.code != 403 {
		t.Fatalf("upload after submission: %d", r.code)
	}
}

// An upload that stalls is cut off after the transfer timeout, and its
// ticket can be used again.
func TestStalledUpload(t *testing.T) {
	transferTimeout = 300 * time.Millisecond
	t.Cleanup(func() { transferTimeout = 0 })
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	tk := obj(t, must(t, s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": 8})))
	url := s.cand.e.srv.URL + tk["url"].(string)
	chunk := []byte{0x1A, 0x45, 0xDF, 0xA3, 1, 2, 3, 4}

	// Half the file, then nothing.
	pr, pw := io.Pipe()
	t.Cleanup(func() { pw.Close() })
	go pw.Write(chunk[:4])
	req, _ := http.NewRequest(http.MethodPut, url, pr)
	req.ContentLength = 8
	req.Header.Set("Content-Type", "video/webm")
	req.Header.Set("X-CSRF-Token", s.cand.csrf())
	started := time.Now()
	done := make(chan int, 1)
	go func() {
		res, err := s.cand.cl.Do(req)
		if err != nil {
			done <- 0
			return
		}
		res.Body.Close()
		done <- res.StatusCode
	}()
	select {
	case code := <-done:
		if code != 0 && code != http.StatusRequestTimeout {
			t.Fatalf("stalled upload answered %d", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a stalled upload was not cut off")
	}
	if took := time.Since(started); took < 250*time.Millisecond {
		t.Fatalf("cut off after %v", took)
	}
	if _, ok := s.bucket.Data[tk["key"].(string)]; ok {
		t.Fatal("half a file was stored")
	}
	// The ticket still works for the whole file.
	req, _ = http.NewRequest(http.MethodPut, url, bytes.NewReader(chunk))
	req.Header.Set("Content-Type", "video/webm")
	req.Header.Set("X-CSRF-Token", s.cand.csrf())
	if r := s.cand.do(req); r.code != 204 {
		t.Fatalf("retry: %d %s", r.code, r.body)
	}
}

// Who may call what. Every hole of this kind in the old application is a
// row here.
func TestSubmissionAccessMatrix(t *testing.T) {
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	q := obj(t, must(t, s.cand.sub("get_question", me)))
	stranger := func() *browser {
		s.user("stranger@example.com", pw, models.RoleProctor, models.RoleEvaluator)
		return s.login("stranger@example.com", pw)
	}()

	type call struct {
		fn   string
		body map[string]any
	}
	with := func(extra map[string]any) map[string]any {
		out := map[string]any{"exam_submission": s.sub}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	all := []call{
		{"start_exam", me}, {"end_exam", me}, {"get_question", me},
		{"submit_question_response", with(map[string]any{"qs_name": q["name"], "qs_no": 1, "answer": "2"})},
		{"exam_overview", me},
		{"post_exam_message", with(map[string]any{"message": "x"})},
		{"exam_messages", me}, {"terminate_exam", me},
		{"get_video_upload_url", with(map[string]any{"chunk_size": 100})},
		{"get_screenshot_upload_url", with(map[string]any{"file_size": 100})},
		{"exam_video_list", me}, {"get_screenshot_list", me},
		{"post_tracking_info", map[string]any{"info": with(map[string]any{"faceCountChanges": 400})}},
	}

	for _, c := range all {
		// Another candidate, and a proctor of some other exam, are nobody
		// to this submission.
		for who, b := range map[string]*browser{"another candidate": s.other, "an unrelated proctor": stranger} {
			if r := b.sub(c.fn, c.body); r.code != 403 {
				t.Errorf("%s calling %s: %d, want 403", who, c.fn, r.code)
			}
		}
		if r := s.guest.sub(c.fn, c.body); r.code != 401 {
			t.Errorf("guest calling %s: %d, want 401", c.fn, r.code)
		}
		if r := s.cand.postWith("/api/submission/"+c.fn, c.body, ""); r.code != 400 && r.code != 403 {
			t.Errorf("%s without a CSRF token: %d", c.fn, r.code)
		}
		if c.fn == "post_tracking_info" {
			continue
		}
		if r := s.cand.sub(c.fn, map[string]any{}); r.code != 400 {
			t.Errorf("%s without a submission: %d, want 400", c.fn, r.code)
		}
		if r := s.cand.sub(c.fn, map[string]any{"exam_submission": "nope", "qs_name": "x", "message": "x", "chunk_size": 1, "file_size": 1}); r.code != 404 {
			t.Errorf("%s for an unknown submission: %d, want 404", c.fn, r.code)
		}
	}
	// None of that changed the paper.
	if s.status(s.sub) != "Started" {
		t.Fatalf("status after refused calls: %s", s.status(s.sub))
	}
	if o := obj(t, must(t, s.cand.sub("exam_overview", me))); o["total_answered"].(float64) != 0 {
		t.Fatalf("someone else answered: %v", o)
	}
	if got, _ := s.core.Submission(&models.User{ID: s.candID}, s.sub); got.FaceCountChanges != 0 {
		t.Fatal("someone else posted tracking data")
	}

	// The candidate cannot terminate, or watch recordings, of their own exam.
	for _, fn := range []string{"terminate_exam", "exam_video_list", "get_screenshot_list"} {
		if r := s.cand.sub(fn, me); r.code != 403 {
			t.Errorf("candidate calling %s: %d, want 403", fn, r.code)
		}
	}
	// The proctor supervises but does not sit the exam.
	for _, c := range []call{all[0], all[1], all[2], all[3], all[8], all[9], all[12]} {
		if r := s.proctor.sub(c.fn, c.body); r.code != 403 {
			t.Errorf("proctor calling %s: %d, want 403", c.fn, r.code)
		}
	}
	for _, fn := range []string{"exam_overview", "exam_messages", "exam_video_list", "get_screenshot_list"} {
		must(t, s.proctor.sub(fn, me))
		must(t, s.mgr.sub(fn, me))
	}

	// Termination: the assigned proctor, once.
	if r := obj(t, must(t, s.proctor.sub("terminate_exam", me))); r["status"] != "Terminated" {
		t.Fatalf("terminate: %v", r)
	}
	if s.status(s.sub) != "Terminated" {
		t.Fatal("not terminated")
	}
	if r := s.proctor.sub("terminate_exam", me); r.code != 409 {
		t.Fatalf("second terminate: %d", r.code)
	}
	// A manager can terminate too; a submitted paper cannot be terminated.
	other := map[string]any{"exam_submission": s.otherSub}
	must(t, s.other.sub("start_exam", other))
	must(t, s.other.sub("end_exam", other))
	if r := s.mgr.sub("terminate_exam", other); r.code != 409 || s.status(s.otherSub) != "Submitted" {
		t.Fatalf("terminating a submitted paper: %d, status %s", r.code, s.status(s.otherSub))
	}
}

// Warnings from the exam page end the exam at the configured limit.
func TestTabChangeTerminationOverHTTP(t *testing.T) {
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	warn := map[string]any{"exam_submission": s.sub, "message": "Tab changed", "type_of_message": "Warning", "warning_type": "tabchange", "from": "Candidate"}
	must(t, s.cand.sub("post_exam_message", warn))
	must(t, s.cand.sub("post_exam_message", warn))
	if s.status(s.sub) != "Started" {
		t.Fatal("terminated early")
	}
	must(t, s.cand.sub("post_exam_message", warn))
	if s.status(s.sub) != "Terminated" {
		t.Fatal("not terminated at the limit")
	}
	msgs := arr(t, obj(t, must(t, s.cand.sub("exam_messages", me)))["messages"])
	last := msgs[len(msgs)-1].(map[string]any)
	if last["from"] != "System" || last["type_of_message"] != "Critical" {
		t.Fatalf("termination notice: %v", last)
	}
	if r := s.cand.sub("get_question", me); r.code != 400 || !strings.Contains(r.body, "terminated") {
		t.Fatalf("question after termination: %d %s", r.code, r.body)
	}
	if r := s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "x", "warning_type": "made-up"}); r.code != 400 {
		t.Fatalf("made-up warning type: %d", r.code)
	}
}

// openStream connects a browser to /api/events and returns a channel of the
// stream's lines.
func (b *browser) openStream(t *testing.T) (*http.Response, <-chan string) {
	t.Helper()
	return b.openStreamAt(t, "/api/events")
}

// openStreamAt connects a browser to an event stream.
func (b *browser) openStreamAt(t *testing.T, path string) (*http.Response, <-chan string) {
	t.Helper()
	req, _ := http.NewRequest("GET", b.e.srv.URL+path, nil)
	res, err := b.cl.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	lines := make(chan string, 64)
	if res.StatusCode == 200 {
		go func() {
			defer close(lines)
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				lines <- sc.Text()
			}
		}()
	}
	return res, lines
}

// waitLine reads the stream until a line containing every part arrives.
func waitLine(t *testing.T, lines <-chan string, parts ...string) string {
	t.Helper()
	deadline := time.After(3 * time.Second)
next:
	for {
		select {
		case l, open := <-lines:
			if !open {
				t.Fatalf("stream closed while waiting for %v", parts)
			}
			for _, p := range parts {
				if !strings.Contains(l, p) {
					continue next
				}
			}
			return l
		case <-deadline:
			t.Fatalf("no line with %v on the stream", parts)
		}
	}
}

func TestEventStream(t *testing.T) {
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}

	if r := s.guest.get("/api/events"); r.code != 401 {
		t.Fatalf("guest stream: %d", r.code)
	}

	res, proctorLines := s.proctor.openStream(t)
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") ||
		!strings.Contains(res.Header.Get("Cache-Control"), "no-cache") || res.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatalf("stream response: %d %v", res.StatusCode, res.Header)
	}
	waitLine(t, proctorLines, ": connected")
	_, candLines := s.cand.openStream(t)
	waitLine(t, candLines, ": connected")
	_, otherLines := s.other.openStream(t)
	waitLine(t, otherLines, ": connected")
	// An idle stream is kept alive.
	waitLine(t, proctorLines, ": ping")

	// The proctor hears about their candidate starting, in the shape the
	// page's shim expects: {"event": ..., "data": ...} on a data line.
	must(t, s.cand.sub("start_exam", me))
	waitLine(t, proctorLines, `data: {"event":"exam_submission_status"`, s.sub, `"status":"Started"`)
	// Chat goes to the other side only.
	must(t, s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "hello"}))
	waitLine(t, proctorLines, `data: {"event":"exam_message"`, s.sub)
	must(t, s.proctor.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "hi"}))
	waitLine(t, candLines, `data: {"event":"exam_message"`, s.sub)
	must(t, s.proctor.sub("terminate_exam", me))
	waitLine(t, proctorLines, `"status":"Terminated"`)

	// Nothing about this submission reached the other candidate.
	deadline := time.After(100 * time.Millisecond)
drain:
	for {
		select {
		case l := <-otherLines:
			if strings.HasPrefix(l, "data:") {
				t.Fatalf("event leaked to another user: %s", l)
			}
		case <-deadline:
			break drain
		}
	}

	// One user cannot hold an unbounded number of streams.
	extra := realtime.MaxPerUser - s.hub.Listeners(realtime.UserTopic(s.proctorID))
	for i := 0; i < extra; i++ {
		if res, _ := s.proctor.openStream(t); res.StatusCode != 200 {
			t.Fatalf("stream %d refused: %d", i, res.StatusCode)
		}
	}
	if res, _ := s.proctor.openStream(t); res.StatusCode != 429 {
		t.Fatalf("stream beyond the limit: %d", res.StatusCode)
	}

	// Closing the hub (server shutdown) ends the streams.
	s.hub.Close()
	select {
	case _, open := <-candLines:
		for open {
			_, open = <-candLines
		}
	case <-time.After(3 * time.Second):
		t.Fatal("stream still open after the hub closed")
	}
}
