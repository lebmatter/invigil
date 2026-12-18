package web_test

import (
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// publicExam creates an exam open to public registration (paid when price
// is above zero) with one schedule starting in an hour, and returns the
// schedule's id and its code.
func (s *studioEnv) publicExam(title string, public bool, price int) (sched, code string) {
	s.t.Helper()
	payload := map[string]any{
		"title": title, "exam_mode": "Exam", "duration": 30, "pass_percentage": 50, "question_type": "Choices",
		"description":      "<p>All about <b>" + title + "</b></p>",
		"select_questions": []map[string]any{{"question_category": "Networking", "no_of_questions": 2, "mark_per_question": 1}},
		"is_public":        public, "enable_payment": price > 0, "price": price, "show_result": "After Exam Submission",
	}
	exam := obj(s.t, must(s.t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(payload)})))["name"].(string)
	start := clock.Now().Add(time.Hour).Local().Format("2006-01-02 15:04:05")
	m := obj(s.t, must(s.t, s.mgr.st("save_schedule", map[string]any{"data": jsonStr(map[string]any{
		"exam": exam, "schedule_name": title + " sitting", "start_date_time": start, "schedule_type": "Fixed"})})))
	return m["name"].(string), m["short_uuid"].(string)
}

func (s *studioEnv) registered(sched string) map[string]string {
	s.t.Helper()
	out := map[string]string{}
	for _, c := range arr(s.t, must(s.t, s.mgr.st("get_schedule_candidates", map[string]any{"schedule": sched}))) {
		row := c.(map[string]any)
		out[row["candidate"].(string)] = row["status"].(string)
	}
	return out
}

func TestInvitePage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)
	sched, code := s.publicExam("Private Finals", false, 0)
	_, paidCode := s.publicExam("Paid Finals", true, 499)
	path := "/exam/invite/" + code

	// A guest is sent to log in and comes back to the invite.
	r := s.guest.get(path)
	if r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login?redirect-to=") || !strings.Contains(r.hdr.Get("Location"), code) {
		t.Fatalf("guest: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := s.guest.post("/api/schedule/accept_invitation", map[string]any{"invite_code": code}); r.code != 401 {
		t.Fatalf("guest accepts: %d", r.code)
	}

	r = s.cand.get(path)
	wantPage(t, "invite", r, "Exam Invitation", "Private Finals", "30 min", "Start Time", "Upcoming",
		`id="accept-invite"`, `data-invite-code="`+code+`"`, "/static/js/exam-invite.js")
	wantNot(t, "invite", r, "onclick=", "already accepted")

	wantPage(t, "bad code", s.cand.get("/exam/invite/nope1234"), "Invalid Invitation", "could not be found")
	if r := s.cand.post("/api/schedule/accept_invitation", map[string]any{"invite_code": "nope1234"}); r.code != 400 {
		t.Fatalf("accepting a bad code: %d %s", r.code, r.body)
	}
	if r := s.cand.post("/api/schedule/accept_invitation", map[string]any{}); r.code != 400 {
		t.Fatalf("accepting no code: %d %s", r.code, r.body)
	}

	m := obj(t, must(t, s.cand.post("/api/schedule/accept_invitation", map[string]any{"invite_code": code})))
	if m["success"] != true || m["message"] != "Invitation accepted successfully." || s.registered(sched)["cand@example.com"] != "Registered" {
		t.Fatalf("accept: %v %v", m, s.registered(sched))
	}
	m = obj(t, must(t, s.cand.post("/api/schedule/accept_invitation", map[string]any{"invite_code": code})))
	if !strings.Contains(m["message"].(string), "already accepted") || len(s.registered(sched)) != 1 {
		t.Fatalf("second accept: %v %v", m, s.registered(sched))
	}
	r = s.cand.get(path)
	wantPage(t, "accepted", r, "You have already accepted this invitation.")
	wantNot(t, "accepted", r, `id="accept-invite"`)

	// A paid exam's invite link does not give a free place.
	r = s.cand.get("/exam/invite/" + paidCode)
	wantPage(t, "paid invite", r, "requires payment", `href="/exams/register/`+paidCode+`"`)
	wantNot(t, "paid invite", r, `id="accept-invite"`)
	if r := s.cand.post("/api/schedule/accept_invitation", map[string]any{"invite_code": paidCode}); r.code != 403 {
		t.Fatalf("accepting a paid invite: %d %s", r.code, r.body)
	}

	// Once the schedule is over the link is dead.
	clock.Advance(3 * time.Hour)
	wantPage(t, "expired", s.acme.get(path), "Invalid Invitation", "already been completed")
}

func TestRegisterPage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)
	sched, code := s.publicExam("Open Finals", true, 0)
	paidSched, paidCode := s.publicExam("Paid Finals", true, 499)
	_, privateCode := s.publicExam("Private Finals", false, 0)
	free := map[string]any{"schedule_id": code}

	if r := s.guest.get("/exams/register/" + code); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	if r := s.guest.post("/api/payment/register_for_free", free); r.code != 401 {
		t.Fatalf("guest registers: %d", r.code)
	}

	r := s.cand.get("/exams/register/" + code)
	wantPage(t, "register", r, "Exam Registration", "Open Finals", `class="price-display free"`,
		`id="register-btn"`, `data-schedule-id="`+code+`"`, "/static/js/public-exams.js", `href="/open-exams"`)
	wantNot(t, "register", r, "onclick=", "checkout.razorpay.com", `id="pay-btn"`)

	wantPage(t, "private", s.cand.get("/exams/register/"+privateCode), "Registration Unavailable", "not available for public registration")
	wantPage(t, "unknown", s.cand.get("/exams/register/nope1234"), "Registration Unavailable", "Invalid schedule link.")
	if r := s.cand.post("/api/payment/register_for_free", map[string]any{"schedule_id": privateCode}); r.code != 400 {
		t.Fatalf("registering for a private exam: %d %s", r.code, r.body)
	}

	// The price is shown; the place is not free for the asking. With no
	// gateway configured there is nothing to pay with either.
	s.gateway.Off = true
	r = s.cand.get("/exams/register/" + paidCode)
	wantPage(t, "paid", r, "₹499", "Online payment is not available")
	wantNot(t, "paid", r, `id="register-btn"`, `id="pay-btn"`, "checkout.razorpay.com")
	if r := s.cand.post("/api/payment/create_razorpay_order", map[string]any{"schedule_id": paidCode}); r.code != 400 {
		t.Fatalf("order without a gateway: %d %s", r.code, r.body)
	}
	s.gateway.Off = false
	if r := s.cand.post("/api/payment/register_for_free", map[string]any{"schedule_id": paidCode}); r.code != 403 {
		t.Fatalf("free registration for a paid exam: %d %s", r.code, r.body)
	}
	if len(s.registered(paidSched)) != 0 {
		t.Fatalf("registered for a paid exam without paying: %v", s.registered(paidSched))
	}

	must(t, s.cand.post("/api/payment/register_for_free", free))
	m := obj(t, must(t, s.cand.post("/api/payment/register_for_free", free)))
	if !strings.Contains(m["message"].(string), "already registered") || len(s.registered(sched)) != 1 ||
		s.registered(sched)["cand@example.com"] != "Registered" {
		t.Fatalf("registration: %v %v", m, s.registered(sched))
	}
	r = s.cand.get("/exams/register/" + code)
	wantPage(t, "registered", r, "You are already registered for this exam.")
	wantNot(t, "registered", r, `id="register-btn"`)

	// Another site cannot register someone behind their back.
	if r := s.acme.postWith("/api/payment/register_for_free", free, ""); r.code == 200 {
		t.Fatal("registration without a CSRF token was accepted")
	}
	if r := s.acme.postWith("/api/payment/register_for_free", free, "forged-token-value-0000000000000"); r.code != 403 {
		t.Fatalf("registration with a forged CSRF token: %d", r.code)
	}
	if len(s.registered(sched)) != 1 {
		t.Fatalf("registered without a valid CSRF token: %v", s.registered(sched))
	}
}

func TestOpenExamsPage(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)

	// No login needed.
	r := s.guest.get("/open-exams")
	// Guests get the studio's header with a way to log in, and no sidebar.
	wantPage(t, "empty", r, "<h1>Open exams</h1>", "No open exams right now", `href="/login?redirect-to=%2fdashboard">Log in to see it</a>`, "/static/css/console.css", `href="/login?redirect-to=%2fopen-exams"`, `class="site-logo" href="/open-exams"`, "site-footer")
	wantNot(t, "empty", r, "<aside data-sidebar", "/studio", `href="/admin`, "user-menu", "bootstrap")

	_, code := s.publicExam("Open Finals", true, 0)
	_, paidCode := s.publicExam("Paid <i>Finals</i>", true, 499)
	_, privateCode := s.publicExam("Private Finals", false, 0)

	r = s.guest.get("/open-exams")
	wantPage(t, "guest", r, "Open Finals", "All about Open Finals", `value="`+code+`"`, `value="`+paidCode+`"`, "₹499",
		"Login to Register", "badge-free", "1 schedule<", "Paid &lt;i&gt;Finals&lt;/i&gt;")
	wantNot(t, "guest", r, "Private Finals", privateCode, "<i>Finals</i>", "2 schedules")

	r = s.cand.get("/open-exams")
	// Signed in, the page still has the header only: account menu, no sidebar.
	wantPage(t, "candidate", r, "'/exams/register/' + selectedSchedule", "user-menu", `href="/dashboard"`)
	wantNot(t, "candidate", r, "Login to Register", "<aside data-sidebar", "data-home")

	if r := s.guest.get("/exams"); r.code != 302 || r.hdr.Get("Location") != "/open-exams" {
		t.Fatalf("/exams: %d", r.code)
	}

	// The sittings have begun: nothing left to register for.
	clock.Advance(61 * time.Minute)
	wantPage(t, "after the start", s.guest.get("/open-exams"), "No open exams right now")
}

func TestDashboardPage(t *testing.T) {
	s := newSitting(t)
	_, openCode := s.publicExam("Open Finals", true, 0)

	if r := s.guest.get("/dashboard"); r.code != 302 {
		t.Fatalf("guest: %d", r.code)
	}

	// Registered for a sitting that opens in an hour.
	r := s.cand.get("/dashboard")
	wantPage(t, "upcoming", r, "Open exams", "/static/css/console.css", `data-app="dashboard"`, `<a href="/open-exams">`, `value="`+openCode+`"`, "Your live and upcoming exams.", "Nothing live right now",
		"Finals", "No completed exams yet", `id="live-tab"`)
	// A candidate has no studio or admin, so the sidebar does not offer them.
	wantNot(t, "upcoming", r, "liveExamBanner", "Start Exam", "dashboard.js", "/studio", `href="/admin`, "bootstrap")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("dashboard is cacheable: %q", r.hdr.Get("Cache-Control"))
	}
	r = s.cand.get("/dashboard?tab=upcoming")
	wantPage(t, "upcoming tab", r, `data-tab="upcoming"`)
	// An unknown tab falls back to the first.
	wantPage(t, "odd tab", s.cand.get(`/dashboard?tab="><script>`), `data-tab="live"`)

	// Live: the card opens the exam and the page offers to go there.
	clock.Advance(61 * time.Minute)
	r = s.cand.get("/dashboard")
	wantPage(t, "live", r, "Start Exam", `href="/exam"`, `id="liveExamBanner"`, "window.location.href = '/exam'", "No upcoming sessions")
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	wantPage(t, "started", s.cand.get("/dashboard"), "Continue Exam")

	// Submitted: history, with the result held back until the schedule ends.
	must(t, s.cand.sub("end_exam", map[string]any{"exam_submission": s.sub}))
	r = s.cand.get("/dashboard?tab=completed")
	wantPage(t, "submitted", r, "Result Pending", `data-tab="completed"`, "Nothing live right now")
	wantNot(t, "submitted", r, "liveExamBanner", `href="/exam/`+s.sub+`"`, "/leaderboard/")

	clock.Advance(time.Hour)
	r = s.cand.get("/dashboard?tab=completed")
	wantPage(t, "result out", r, `href="/exam/`+s.sub+`"`, `data-variant="danger">Failed`)

	// The other candidate never showed up; each sees only their own.
	r = s.other.get("/dashboard?tab=completed")
	wantPage(t, "no-show", r, "Not Attempted")
	wantNot(t, "no-show", r, s.sub, `href="/exam/`+s.otherSub+`"`)

}

// The dashboard is made of blocks, and each role gets its own.
func TestDashboardByRole(t *testing.T) {
	s := newSitting(t)
	s.publicExam("Open Finals", true, 0)
	// Acme has an exam and a sitting of its own; Beta has nothing.
	acmeSched := url.PathEscape(s.mkSchedule("Acme sitting", s.mkExam("Acme Quiz", "Networking", "Acme"), 1))

	const (
		stats   = `class="stats"`
		running = `id="running"`
		chart   = "Exams started, last 14 days"
		latest  = "Latest submissions"
		users   = "Active users"
		work    = `id="work"`
		mine    = `id="dashboardTabs"`
		open    = "Open exams</h2>"
	)
	all := []string{stats, running, chart, latest, users, work, mine, open}
	cases := []struct {
		name string
		b    *browser
		want []string
	}{
		{"admin", s.adm(), []string{stats, running, chart, latest, users}},
		{"manager", s.mgr, []string{stats, running, chart}},
		{"partner", s.acme, []string{stats, running}},
		{"proctor", s.proctor, []string{work, open}},
		{"candidate", s.cand, []string{mine, open}},
	}
	for _, tc := range cases {
		r := tc.b.get("/dashboard")
		if r.code != 200 {
			t.Fatalf("%s: %d", tc.name, r.code)
		}
		has := map[string]bool{}
		for _, w := range tc.want {
			has[w] = true
		}
		for _, block := range all {
			if strings.Contains(r.body, block) != has[block] {
				t.Errorf("%s: block %q shown = %v, want %v", tc.name, block, !has[block], has[block])
			}
		}
		// Everyone has the dashboard in the sidebar, and the logo leads to it.
		wantPage(t, tc.name, r, `<a href="/dashboard" data-home`, `<a class="site-logo" href="/dashboard" aria-label`)
	}

	// The numbers are scoped: staff count the whole site, a partner its own.
	upcoming := func(b *browser) string {
		m := regexp.MustCompile(`<small>Upcoming schedules</small>\s*<strong class="num">(\d+)</strong>`).FindStringSubmatch(b.get("/dashboard").body)
		if m == nil {
			t.Fatal("no upcoming schedules tile")
		}
		return m[1]
	}
	if a, m, p, o := upcoming(s.adm()), upcoming(s.mgr), upcoming(s.acme), upcoming(s.beta); a != "3" || m != "3" || p != "1" || o != "0" {
		t.Errorf("upcoming schedules: admin %s, manager %s, Acme %s, Beta %s", a, m, p, o)
	}

	// Running: an admin opens the live board, the others the schedule page.
	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	r := s.adm().get("/dashboard")
	wantPage(t, "admin running", r, `href="/admin/schedules/`+s.sched+`"`, `href="/admin/schedules/`+acmeSched+`"`, "1 sitting",
		`href="/admin/submissions/`+s.sub+`"`, `<strong class="num">1</strong>`)
	r = s.mgr.get("/dashboard")
	wantPage(t, "manager running", r, `href="/partner/schedule/`+s.sched+`"`)
	wantNot(t, "manager running", r, `href="/admin`)
	r = s.acme.get("/dashboard")
	wantPage(t, "partner running", r, `href="/partner/schedule/`+acmeSched+`"`, "Acme Quiz", "What is running for your partner.")
	wantNot(t, "partner running", r, s.sched, "1 sitting", `href="/admin`)
	wantPage(t, "other partner", s.beta.get("/dashboard"), "No exam is running.")
}
