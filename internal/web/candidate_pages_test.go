package web_test

import (
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

// publicExam creates an exam open to public registration (paid when price
// is above zero) with one schedule starting in an hour, and returns the
// schedule's id and its code.
func (s *studioEnv) publicExam(title string, public bool, price int) (sched, code string) {
	s.t.Helper()
	payload := map[string]any{
		"title": title, "duration": 30, "pass_percentage": 50, "question_type": "Choices",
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
	// Guests get the studio's header with a way to log in, and no sections.
	wantPage(t, "empty", r, "<h1>Open exams</h1>", "No open exams right now", `href="/login?redirect-to=%2fmy-exams">Log in to see it</a>`, "/static/css/console.css", `href="/login?redirect-to=%2fopen-exams"`, `class="site-logo" href="/open-exams"`, "site-footer", `<a href="/verify-certificate">Verify a certificate</a>`)
	wantNot(t, "empty", r, "site-nav", "/studio", `href="/admin`, "user-menu", "bootstrap")

	_, code := s.publicExam("Open Finals", true, 0)
	_, paidCode := s.publicExam("Paid <i>Finals</i>", true, 499)
	_, privateCode := s.publicExam("Private Finals", false, 0)

	r = s.guest.get("/open-exams")
	wantPage(t, "guest", r, "Open Finals", "All about Open Finals", `value="`+code+`"`, `value="`+paidCode+`"`, "₹499",
		"Login to Register", "badge-free", "1 schedule<", "Paid &lt;i&gt;Finals&lt;/i&gt;")
	wantNot(t, "guest", r, "Private Finals", privateCode, "<i>Finals</i>", "2 schedules")

	r = s.cand.get("/open-exams")
	// Signed in, a candidate has the account menu and no sections: Open
	// exams and My exams are in the menu.
	wantPage(t, "candidate", r, "'/exams/register/' + selectedSchedule", "user-menu",
		`<a role="menuitem" href="/open-exams">Open exams</a>`, `<a role="menuitem" href="/my-exams">My exams</a>`, `class="site-logo" href="/my-exams"`)
	wantNot(t, "candidate", r, "Login to Register", "site-nav", "data-home", `href="/dashboard"`, `href="/studio"`)
	// Anyone else has the app's sections in the header, as in the app.
	r = s.mgr.get("/open-exams")
	wantPage(t, "manager", r, `<nav class="site-nav"`, `<a href="/studio" data-home data-studio`, `<a href="/monitor"`)
	wantNot(t, "manager", r, "live-exam")

	if r := s.guest.get("/exams"); r.code != 302 || r.hdr.Get("Location") != "/open-exams" {
		t.Fatalf("/exams: %d", r.code)
	}

	// The sittings have begun: nothing left to register for.
	clock.Advance(61 * time.Minute)
	wantPage(t, "after the start", s.guest.get("/open-exams"), "No open exams right now")
}

func TestMyExamsPage(t *testing.T) {
	s := newSitting(t)
	s.publicExam("Open Finals", true, 0)

	if r := s.guest.get("/my-exams"); r.code != 302 {
		t.Fatalf("guest: %d", r.code)
	}
	// A candidate has My exams in place of the dashboard; a tab becomes its section.
	for path, want := range map[string]string{"/dashboard": "/my-exams", "/dashboard?tab=completed": "/my-exams#exams",
		`/dashboard?tab="><script>`: "/my-exams"} {
		if r := s.cand.get(path); r.code != 302 || r.hdr.Get("Location") != want {
			t.Errorf("candidate %s: %d %s, want %s", path, r.code, r.hdr.Get("Location"), want)
		}
	}

	// Registered for a sitting that opens in an hour.
	r := s.cand.get("/my-exams")
	wantPage(t, "upcoming", r, "<h1>My exams</h1>", "/static/css/console.css", `data-app="my-exams"`, "site-footer",
		`<a role="menuitem" href="/my-exams">My exams</a>`, "1 open for registration",
		`id="exams"`, "Upcoming and past", "/static/js/my-exams.js")
	if rows := examRows(t, r); len(rows) != 1 || rows[0]["exam"] != "Finals" || rows[0]["status"] != "Upcoming" {
		t.Errorf("upcoming rows: %v", rows)
	}
	// The public layout: no sections, no studio, admin or dashboard, and no live section yet.
	wantNot(t, "upcoming", r, "site-nav", "liveExamBanner", `id="live"`, "Start Exam", "live-exam", "/studio", `href="/admin`, `href="/dashboard"`, "bootstrap")
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("my exams is cacheable: %q", r.hdr.Get("Cache-Control"))
	}

	// Live: the card opens the exam and the page offers to go there.
	clock.Advance(61 * time.Minute)
	r = s.cand.get("/my-exams")
	wantPage(t, "live", r, `id="live"`, "Start Exam", `href="/exam"`, `id="liveExamBanner"`, "window.location.href = '/exam'",
		`<a class="button small" href="/exam" data-variant="success">Start Exam →</a>`,
		`<a class="button small live-exam" data-variant="success" href="/exam">Start exam</a>`)
	wantPage(t, "live, another page", s.cand.get("/profile"), `class="button small live-exam"`)
	wantNot(t, "the exam's own page", s.cand.get("/exam"), "live-exam")
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	wantPage(t, "started", s.cand.get("/my-exams"), "Continue Exam", `href="/exam">Continue exam</a>`)

	// Submitted: history, with the result held back until the schedule ends.
	must(t, s.cand.sub("end_exam", map[string]any{"exam_submission": s.sub}))
	r = s.cand.get("/my-exams")
	wantPage(t, "submitted", r, `id="exams"`)
	wantNot(t, "submitted", r, "liveExamBanner", `id="live"`)
	if rows := examRows(t, r); len(rows) != 1 || rows[0]["status"] != "Result pending" || rows[0]["variant"] != "warning" ||
		rows[0]["result"] != nil || rows[0]["leaderboard"] != nil {
		t.Errorf("submitted rows: %v", rows)
	}

	clock.Advance(time.Hour)
	r = s.cand.get("/my-exams")
	if rows := examRows(t, r); len(rows) != 1 || rows[0]["status"] != "Failed" || rows[0]["variant"] != "danger" ||
		rows[0]["result"] != "/exam/"+s.sub || rows[0]["marks"] == nil || rows[0]["out_of"] == nil || rows[0]["rank"] != nil {
		t.Errorf("result rows: %v", rows)
	}

	// The other candidate never showed up; each sees only their own.
	r = s.other.get("/my-exams")
	if rows := examRows(t, r); len(rows) != 1 || rows[0]["status"] != "Not Attempted" || rows[0]["result"] != nil {
		t.Errorf("no-show rows: %v", rows)
	}
	wantNot(t, "no-show", r, s.sub)

	// Someone who runs exams lands on the studio, and can still open My exams.
	if r := s.mgr.get("/dashboard"); r.code != 302 || r.hdr.Get("Location") != "/studio" {
		t.Errorf("manager dashboard: %d %s", r.code, r.hdr.Get("Location"))
	}
	wantPage(t, "manager", s.mgr.get("/my-exams"), "<h1>My exams</h1>", "No exams yet", `<a href="/studio" data-home data-studio`)
}

// The studio's overview has a section per role the user holds, and every
// number on it is cut to what the user may see.
func TestStudioOverviewByRole(t *testing.T) {
	s := newSitting(t)
	// Acme has an exam and a sitting of its own; Beta has nothing.
	s.mkSchedule("Acme sitting", s.mkExam("Acme Quiz", "Networking", "Acme"), 1)
	const acmeMonitor = `href="/monitor/Acme%20sitting"`
	ev := s.login(s.user("ev@example.com", pw, models.RoleEvaluator).Email, pw)
	both := s.login(s.user("both@example.com", pw, models.RoleProctor, models.RoleEvaluator).Email, pw)

	const (
		author  = `id="authoring"`
		proctor = `id="proctoring"`
		eval    = `id="evaluation"`
		live    = `id="live"`
		act     = `id="analysis"`
		tabs    = `href="/studio/exams"`
	)
	all := []string{`id="admin"`, author, proctor, eval, tabs}
	cases := []struct {
		name  string
		b     *browser
		want  []string
		scope string
	}{
		{"admin", s.adm(), []string{author, tabs}, ""},
		{"manager", s.mgr, []string{author, tabs}, "Exams that belong to no team"},
		{"partner", s.acme, []string{author, tabs}, "For Acme"},
		{"proctor", s.proctor, []string{proctor}, "Your assigned candidates"},
		{"evaluator", ev, []string{eval}, "Your assigned candidates"},
		{"proctor and evaluator", both, []string{proctor, eval}, "Your assigned candidates"},
	}
	for _, tc := range cases {
		r := tc.b.get("/studio")
		if r.code != 200 {
			t.Fatalf("%s: %d", tc.name, r.code)
		}
		has := map[string]bool{}
		for _, w := range tc.want {
			has[w] = true
		}
		for _, block := range all {
			if strings.Contains(r.body, block) != has[block] {
				t.Errorf("%s: %q shown = %v, want %v", tc.name, block, !has[block], has[block])
			}
		}
		// Analysis is for everyone; nothing is live yet. Studio is home.
		if tc.scope == "" {
			if head, _, _ := strings.Cut(r.body, `class="studio-tabs"`); strings.Contains(head[strings.Index(head, "<h1>"):], "<p>") {
				t.Errorf("%s: a scope line under the title", tc.name)
			}
		} else {
			wantPage(t, tc.name, r, "<p>"+tc.scope+"</p>")
		}
		wantPage(t, tc.name, r, act, `data-app="overview"`, `<a href="/studio" aria-current="page">`,
			`<a href="/studio" data-home data-studio`, `<a class="site-logo" href="/studio" aria-label`, `<a role="menuitem" href="/my-exams">My exams</a>`, `<a role="menuitem" href="/open-exams">Open exams</a>`)
		wantNot(t, tc.name, r, live, `href="/dashboard"`)
		if r.hdr.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: overview is cacheable", tc.name)
		}
	}
	// An admin's site-wide counts are in the header's Admin menu, not on
	// the overview; nobody else has them.
	wantPage(t, "admin menu", s.adm().get("/studio"), `Exams<span class="nav-count" title="Exams">2</span>`,
		`Schedules<span class="nav-count" title="Upcoming schedules">2</span>`, `<span class="nav-count" title="Active users">`)
	wantNot(t, "admin menu", s.adm().get("/studio"), `title="Awaiting evaluation"`, `title="Teams"`)
	for name, b := range map[string]*browser{"manager": s.mgr, "partner": s.acme, "proctor": s.proctor} {
		wantNot(t, name+" header", b.get("/studio"), "nav-count")
	}

	// The header's sections, by role. Studio for all of them; the live
	// monitor, Analyse and a menu of the rest (Admin for an admin, else
	// More) for those who author exams; the proctor and evaluator pages for
	// those roles; the calendar in the account menu.
	studio, monitor, analyse := `<a href="/studio" data-home data-studio`, `<a href="/monitor"`, `<a href="/analyse"`
	proctorLink, evaluateLink, calendar := `<a href="/proctor"`, `<a href="/evaluate"`, `<a role="menuitem" href="/calendar">Calendar</a>`
	audit, admin := `<a role="menuitem" href="/audit"`, `<a role="menuitem" href="/admin/users"`
	for _, tc := range []struct {
		name     string
		b        *browser
		has, not []string
	}{
		{"admin", s.adm(), []string{studio, monitor, analyse, calendar, audit, admin, ">Admin"}, []string{proctorLink, evaluateLink, ">More"}},
		{"manager", s.mgr, []string{studio, monitor, analyse, calendar, audit, ">More"}, []string{proctorLink, evaluateLink, admin, ">Admin"}},
		{"partner", s.acme, []string{studio, monitor, analyse, calendar, audit, ">More"}, []string{proctorLink, evaluateLink, admin}},
		{"proctor", s.proctor, []string{studio, proctorLink}, []string{monitor, analyse, calendar, audit, evaluateLink, "site-more"}},
		{"evaluator", ev, []string{studio, evaluateLink}, []string{monitor, analyse, calendar, audit, proctorLink, "site-more"}},
	} {
		r := tc.b.get("/studio")
		wantPage(t, tc.name+" header", r, tc.has...)
		wantNot(t, tc.name+" header", r, append(tc.not, "data-sidebar")...)
	}
	wantNot(t, "candidate header", s.cand.get("/my-exams"), "site-nav", studio, proctorLink, evaluateLink, calendar)

	wantNot(t, "partner", s.acme.get("/studio"), `href="/admin`)
	wantNot(t, "proctor", s.proctor.get("/studio"), `href="/admin`, `href="/calendar"`, "Acme Quiz")

	// Who may not: guests log in, candidates go to My exams; proctors and
	// evaluators stay on the overview.
	if r := s.guest.get("/studio"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Errorf("guest: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := s.cand.get("/studio"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Errorf("candidate: %d %s", r.code, r.hdr.Get("Location"))
	}
	for _, p := range []string{"/studio/exams", "/studio/questions", "/calendar"} {
		for name, b := range map[string]*browser{"proctor": s.proctor, "evaluator": ev} {
			if r := b.get(p); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
				t.Errorf("%s %s: %d %s", name, p, r.code, r.hdr.Get("Location"))
			} else if r := b.get("/dashboard"); r.hdr.Get("Location") != "/studio" {
				t.Errorf("%s dashboard: %s", name, r.hdr.Get("Location"))
			}
		}
	}

	// The authoring cards, each with its own address; the counts are scoped.
	wantPage(t, "authoring", s.adm().get("/studio"), `class="feature-card tint-lav" href="/studio/exams"`, `href="/studio/quiz"`,
		`class="feature-card tint-coral" href="/studio/trainings"`, `href="/studio/questions"`)
	exams := func(b *browser) string {
		m := regexp.MustCompile(`<span class="feature-count">([^<]*exams?[^<]*)</span>`).FindStringSubmatch(b.get("/studio").body)
		if m == nil {
			t.Fatal("no exam count")
		}
		return m[1]
	}
	if a, p, o := exams(s.adm()), exams(s.acme), exams(s.beta); a != "2 exams" || p != "1 exam" || o != "No exams yet" {
		t.Errorf("exam counts: admin %q, Acme %q, Beta %q", a, p, o)
	}

	// The overview has no Calendar or New exam buttons: the account menu and
	// the exams page have them.
	for _, b := range []*browser{s.adm(), s.mgr, s.acme} {
		if body := b.get("/studio").body; strings.Contains(body, `href="/studio/exams?new=1"`) || strings.Contains(body, `<span class="count" title="Upcoming schedules">`) {
			t.Error("the overview still has the Calendar or New exam button")
		}
	}

	// Live: for admins, managers and partners the card itself opens the
	// schedule's live monitor; a proctor gets their proctor view. Each sees
	// only their own.
	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))
	ownMonitor := `class="live-link" href="/monitor/` + url.PathEscape(s.sched) + `"`
	r := s.adm().get("/studio")
	wantPage(t, "admin live", r, live, "2 running", ownMonitor, acmeMonitor,
		"Finals", "Acme Quiz", "0 of 2 submitted", `<strong class="num">1</strong><small>Sitting</small>`)
	wantNot(t, "admin live", r, `href="/admin/schedules/`, "Open schedule", "live-foot")
	r = s.mgr.get("/studio")
	wantPage(t, "manager live", r, ownMonitor)
	wantNot(t, "manager live", r, `href="/admin`, "Open schedule")
	r = s.acme.get("/studio")
	wantPage(t, "partner live", r, "1 running", acmeMonitor, "Acme Quiz")
	wantNot(t, "partner live", r, ownMonitor, "Finals", `href="/admin`, "Open schedule")
	wantNot(t, "other partner", s.beta.get("/studio"), live, "Acme Quiz", "Finals")
	r = s.proctor.get("/studio")
	wantPage(t, "proctor live", r, "1 running", `href="/proctor"`, "Finals", "Counts are of the candidates assigned to you.")
	wantNot(t, "proctor live", r, "Acme Quiz", `href="/monitor`, `href="/admin/`)
	wantNot(t, "evaluator live", ev.get("/studio"), live, "Finals")

	// Activity reaches the page as JSON, all four periods; Beta's is empty.
	act24 := regexp.MustCompile(`"key":"24h","held":(\d+),"candidates":(\d+)`)
	for name, want := range map[*browser][2]string{s.adm(): {"2", "1"}, s.acme: {"1", "0"}, s.beta: {"0", "0"}, s.proctor: {"1", "1"}, ev: {"0", "0"}} {
		m := act24.FindStringSubmatch(name.get("/studio").body)
		if m == nil || m[1] != want[0] || m[2] != want[1] {
			t.Errorf("24h activity: %v, want %v", m, want)
		}
	}
}

// examRows reads the rows of the My exams table, which come with the page.
func examRows(t *testing.T, r resp) []map[string]any {
	t.Helper()
	_, rest, ok := strings.Cut(r.body, `<script type="application/json" id="myExamRows">`)
	data, _, ok2 := strings.Cut(rest, "</script>")
	if !ok || !ok2 {
		t.Fatalf("no exam rows in the page: %.300s", r.body)
	}
	var rows []map[string]any
	if err := json.Unmarshal([]byte(data), &rows); err != nil {
		t.Fatalf("exam rows %q: %v", data, err)
	}
	return rows
}
