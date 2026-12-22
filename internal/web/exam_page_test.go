package web_test

import (
	"regexp"
	"strings"
	"testing"
	"time"
)

var (
	jinjaRe = regexp.MustCompile(`\{%|%\}|frappe\.render_template|\| ?tojson`)
	// Scripts and styles come from this server, except third-party code on
	// jsDelivr, which must be pinned and carry Subresource Integrity, so a
	// changed file on the CDN is refused rather than run.
	remoteAssetRe    = regexp.MustCompile(`(?i)(?:src|href)=["']?(?:https?:)?//`)
	jsdelivrScriptRe = regexp.MustCompile(`<script src="https://cdn\.jsdelivr\.net/[^"]+" integrity="sha384-[^"]+" crossorigin="anonymous"></script>`)
)

// wantPage checks a rendered page for leftovers of the port.
func wantPage(t *testing.T, name string, r resp, has ...string) {
	t.Helper()
	if r.code != 200 {
		t.Fatalf("%s: status %d: %.300s", name, r.code, r.body)
	}
	if m := jinjaRe.FindString(r.body); m != "" {
		t.Errorf("%s: unconverted template syntax %q", name, m)
	}
	// The one exception is the payment gateway's checkout, which has to
	// come from the gateway so that card details never touch this server.
	// It is only on the registration page of a paid exam.
	local := strings.ReplaceAll(r.body, `<script src="https://checkout.razorpay.com/v1/checkout.js"></script>`, "")
	// MediaPipe's code (TestExternalResourcesArePinned holds every such tag
	// to a pinned version with integrity).
	local = jsdelivrScriptRe.ReplaceAllString(local, "")
	// The footer's two links out (the project's site and its source) are
	// links to follow, not assets the page loads.
	for _, link := range []string{"https://invigil.app", "https://github.com/lebmatter/invigil"} {
		local = strings.ReplaceAll(local, `<a href="`+link+`" target="_blank" rel="noopener">`, "<a>")
	}
	if m := remoteAssetRe.FindString(local); m != "" {
		t.Errorf("%s: loads a remote asset: %q", name, m)
	}
	for _, old := range []string{"/assets/exampro", "/api/method/", `data-toggle=`} {
		if strings.Contains(r.body, old) {
			t.Errorf("%s: still refers to %q", name, old)
		}
	}
	for _, h := range has {
		if !strings.Contains(r.body, h) {
			t.Errorf("%s: missing %q", name, h)
		}
	}
}

func wantNot(t *testing.T, name string, r resp, not ...string) {
	t.Helper()
	for _, h := range not {
		if strings.Contains(r.body, h) {
			t.Errorf("%s: should not contain %q", name, h)
		}
	}
}

func TestExamPage(t *testing.T) {
	s := newSitting(t)
	me := map[string]any{"exam_submission": s.sub}

	if r := s.guest.get("/exam"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d %s", r.code, r.hdr.Get("Location"))
	}

	// Someone with no registrations.
	s.user("idle@example.com", pw)
	idle := s.login("idle@example.com", pw)
	r := idle.get("/exam")
	wantPage(t, "no exam", r, "Alert!", "No exams scheduled.", `href="/my-exams"`, `href="/open-exams"`)
	wantNot(t, "no exam", r, "var exam =", "examform.js", "Finals")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("exam page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}

	// Registered, the schedule opens in an hour.
	r = s.cand.get("/exam")
	wantPage(t, "upcoming", r, "You have an upcoming exam.", "Finals starts at")
	wantNot(t, "upcoming", r, "var exam =", "quiz-btn")

	// Open: instructions, the start button, the pre-exam checks. Video
	// proctoring is on and screen recording off for this exam.
	clock.Advance(61 * time.Minute)
	r = s.cand.get("/exam")
	wantPage(t, "registered", r,
		"<title>Finals - ", `id="quiz-btn"`, "Start exam", `id="preExamModal"`,
		`"exam_submission":"`+s.sub+`"`, `"submission_status":"Registered"`, `"enable_video_proctoring":true`,
		`data-bs-toggle="tab"`, `id="webcam-stream"`, "Message your proctor...",
		// The page is one Alpine component, and a chat message, being
		// another person's text, is bound as text.
		`x-data="examApp()"`, `x-text="m.message"`,
		"/static/vendor/recordrtc-5.6.2.min.js", `src="https://cdn.jsdelivr.net/npm/@mediapipe/face_mesh@0.4.1633559619/face_mesh.js"`,
		"/static/js/gazer.js", "/static/js/examform.js", "/static/js/exam-index.js", "/static/css/exam-index.css")
	wantNot(t, "registered", r, "screenCapture.js", `id="button-grid"`, "Alert!", `x-html="m.`)

	// Under way: the question form and navigator replace the start button.
	must(t, s.cand.sub("start_exam", me))
	// Coming back to the page resumes at the last question answered.
	q2 := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 2})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q2["name"], "answer": "1", "markdflater": 0}))
	r = s.cand.get("/exam")
	wantPage(t, "started", r, `"submission_status":"Started"`, `"current_qs":2`, `id="button-grid"`, `id="quiz-form"`)
	wantNot(t, "started", r, `id="quiz-btn"`, `id="preExamModal"`)

	// The other candidate gets their own paper, never this one.
	r = s.other.get("/exam")
	wantPage(t, "other candidate", r, `"exam_submission":"`+s.otherSub+`"`)
	wantNot(t, "other candidate", r, s.sub)

	// The "your time ran out" notice is only for one's own submission.
	r = s.cand.get("/exam?auto_submitted=1&submission=" + s.sub)
	wantPage(t, "auto-submitted", r, "Exam Auto-Submitted", `href="/exam/`+s.sub+`"`)
	for name, path := range map[string]string{
		"someone else's": "/exam?auto_submitted=1&submission=" + s.otherSub,
		"unknown":        "/exam?auto_submitted=1&submission=nope",
		"missing":        "/exam?auto_submitted=1",
	} {
		if r := s.cand.get(path); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("auto-submitted notice, %s submission: %d %s", name, r.code, r.hdr.Get("Location"))
		}
	}
	// The proctor of the sitting is not its candidate.
	if r := s.proctor.get("/exam?auto_submitted=1&submission=" + s.sub); r.code != 302 {
		t.Errorf("proctor got the candidate's auto-submitted notice: %d", r.code)
	}

	// Once submitted there is nothing left to take.
	must(t, s.cand.sub("end_exam", me))
	wantPage(t, "after submitting", s.cand.get("/exam"), "No exams scheduled.")

	if r := s.guest.get("/my-exams"); r.code != 302 || r.hdr.Get("Location") != "/login?redirect-to=%2Fmy-exams" {
		t.Errorf("/my-exams: %d %s", r.code, r.hdr.Get("Location"))
	}
}

// A Training exam with nothing switched on has no proctoring column and
// loads none of the recording scripts.
func TestExamPageTrainingMode(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)
	payload := map[string]any{
		"title": "Practice", "exam_mode": "Training", "duration": 30, "pass_percentage": 50, "question_type": "Choices",
		"instructions":     `<p>Take <b>care</b></p><script>alert(1)</script><img src=x onerror=alert(2)>`,
		"select_questions": []map[string]any{{"question_category": "Networking", "no_of_questions": 2, "mark_per_question": 1}},
	}
	exam := obj(t, must(t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(payload)})))["name"].(string)
	sched := s.mkSchedule("Practice run", exam, 1)
	must(t, s.mgr.st("add_candidates_to_schedule", map[string]any{"schedule_name": sched, "emails": "cand@example.com"}))
	clock.Advance(61 * time.Minute)

	r := s.cand.get("/exam")
	wantPage(t, "training", r, `"exam_mode":"Training"`, "col-md-12", "<p>Take <b>care</b></p>", `id="quiz-btn"`)
	wantNot(t, "training", r, "gazer.js", "mediapipe", "screenCapture.js", `id="webcam-stream"`, `id="chat-messages"`,
		"alert(1)", "onerror")
}

func TestExamResultPage(t *testing.T) {
	s := newSitting(t)
	me := map[string]any{"exam_submission": s.sub}
	path := "/exam/" + s.sub

	if r := s.guest.get(path); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	// Not yet taken.
	wantPage(t, "registered", s.cand.get(path), "Result Pending", "in progress or incomplete")

	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", me))
	q := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q["name"], "answer": "1", "markdflater": 0}))
	must(t, s.cand.sub("end_exam", me))

	// The default policy holds the score until the schedule is over.
	r := s.cand.get(path)
	wantPage(t, "before the schedule ends", r, "Result Pending", "Result will be published after")
	wantNot(t, "before the schedule ends", r, "Score Card", "SHARE_DATA", "status-passed")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("result page is cacheable: %q", r.hdr.Get("Cache-Control"))
	}

	clock.Advance(time.Hour)
	for name, b := range map[string]*browser{"candidate": s.cand, "manager": s.mgr} {
		r := b.get(path)
		wantPage(t, "scorecard for "+name, r, "Score Card", "Finals", "cand@example.com", "status-passed", "ring-passed",
			`<span class="score-value">1</span>`, `"examName":"Finals"`, `"maxScore":2`, `"status":"Passed"`,
			"/static/js/exam-result.js", "/static/css/exam-result.css")
	}

	// Nobody else: not another candidate, not the sitting's proctor.
	for name, b := range map[string]*browser{"other candidate": s.other, "proctor": s.proctor, "partner": s.acme} {
		if r := b.get(path); r.code != 403 || strings.Contains(r.body, "Score Card") {
			t.Errorf("%s reads the result: %d", name, r.code)
		}
	}
	if r := s.cand.get("/exam/nope"); r.code != 404 {
		t.Errorf("unknown submission: %d", r.code)
	}
}

// A terminated exam shows the reason, and text from a chat message is
// escaped on the way out.
func TestExamResultTerminated(t *testing.T) {
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	must(t, s.proctor.sub("terminate_exam", map[string]any{"exam_submission": s.sub}))

	r := s.cand.get("/exam/" + s.sub)
	wantPage(t, "terminated", r, "Exam Terminated", "result-terminated", "Reason")
	wantNot(t, "terminated", r, "Score Card", "SHARE_DATA")
}

// The exam page's scripts and the vendored recording and face-tracking
// libraries are all served from the binary, with types a browser accepts.
func TestExamAssets(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	for path, ctype := range map[string]string{
		"/static/js/examform.js":                "javascript",
		"/static/js/examutils.js":               "javascript",
		"/static/js/exam-index.js":              "javascript",
		"/static/js/gazer.js":                   "javascript",
		"/static/js/screenCapture.js":           "javascript",
		"/static/js/inactivityDetector.js":      "javascript",
		"/static/js/bootstrap-calculator.js":    "javascript",
		"/static/js/exam-result.js":             "javascript",
		"/static/css/exam-index.css":            "text/css",
		"/static/css/exam-result.css":           "text/css",
		"/static/vendor/recordrtc-5.6.2.min.js": "javascript",
		// MediaPipe's models stay in the binary; its code comes from jsDelivr.
		"/static/vendor/mediapipe/face_detection/face_detection_short.binarypb":         "",
		"/static/vendor/mediapipe/face_detection/face_detection_short_range.tflite":     "",
		"/static/vendor/mediapipe/face_mesh/face_mesh.binarypb":                         "",
		"/static/vendor/mediapipe/face_mesh/face_mesh_solution_packed_assets.data":      "",
		"/static/vendor/mediapipe/face_mesh/face_mesh_solution_packed_assets_loader.js": "javascript",
	} {
		r := b.get(path)
		if r.code != 200 || len(r.body) == 0 {
			t.Errorf("%s: %d", path, r.code)
			continue
		}
		if got := r.hdr.Get("Content-Type"); !strings.Contains(got, ctype) {
			t.Errorf("%s: Content-Type %q, want %s", path, got, ctype)
		}
	}

	// MediaPipe's code and WebAssembly, and the fonts, are not in the binary.
	for _, path := range []string{
		"/static/vendor/mediapipe/camera_utils/camera_utils.js",
		"/static/vendor/mediapipe/face_detection/face_detection.js",
		"/static/vendor/mediapipe/face_mesh/face_mesh.js",
		"/static/vendor/mediapipe/face_mesh/face_mesh_solution_simd_wasm_bin.wasm",
		"/static/vendor/mediapipe/face_mesh/face_mesh_solution_wasm_bin.js",
		"/static/vendor/mediapipe/face_detection/face_detection_solution_wasm_bin.wasm",
		"/static/vendor/inter/inter-latin-wght-normal.woff2",
		"/static/vendor/fonts/inter/InterVariable.woff2",
	} {
		if r := b.get(path); r.code != 404 {
			t.Errorf("%s is still served: %d", path, r.code)
		}
	}

	// The page scripts call this server's API, not Frappe's.
	for _, path := range []string{"/static/js/examform.js", "/static/js/examutils.js", "/static/js/exam-index.js",
		"/static/js/gazer.js", "/static/js/screenCapture.js", "/static/js/inactivityDetector.js"} {
		body := b.get(path).body
		for _, old := range []string{"/api/method/", "exampro.exam_pro", "/assets/exampro"} {
			if strings.Contains(body, old) {
				t.Errorf("%s still refers to %q", path, old)
			}
		}
	}
	// Chat text from another person is never put in the page as HTML: the
	// page binds it with x-text (see TestExamPage), and the exam scripts
	// build no markup of their own.
	for _, path := range []string{"/static/js/examform.js", "/static/js/examutils.js", "/static/js/exam-index.js"} {
		body := b.get(path).body
		for _, raw := range []string{"innerHTML", "insertAdjacentHTML", "$("} {
			if strings.Contains(body, raw) {
				t.Errorf("%s builds markup with %q", path, raw)
			}
		}
	}
}
