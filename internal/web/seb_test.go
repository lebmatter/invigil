package web_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// sebSitting is the sitting with its exam requiring Safe Exam Browser,
// opened an hour ago.
func sebSitting(t *testing.T) *sitting {
	t.Helper()
	s := newSitting(t)
	on := core.FlexBool(true)
	if _, err := s.core.SaveExam(core.Scope{All: true}, s.exam, core.ExamInput{RequireSEB: &on}); err != nil {
		t.Fatal(err)
	}
	clock.Advance(70 * time.Minute)
	return s
}

// sebGet is a GET as SEB for Windows sends it: with the Config Key hash of
// the URL at the site's public address.
func (b *browser) sebGet(path, configKey string) resp {
	req, _ := http.NewRequest("GET", b.e.srv.URL+path, nil)
	if configKey != "" {
		req.Header.Set("X-SafeExamBrowser-ConfigKeyHash", core.SEBHash("http://invigil.test"+path, configKey))
	}
	return b.do(req)
}

// launchSEB opens the candidate's exam in a fresh "SEB" browser, as SEB
// does with the link: fetch the config, then its start page. It returns
// the browser and the launch's Config Key.
func (s *sitting) launchSEB(t *testing.T) (*browser, string) {
	t.Helper()
	r := s.cand.post("/api/seb/launch", map[string]any{"exam_submission": s.sub})
	if r.code != 200 {
		t.Fatalf("launch: %d %s", r.code, r.body)
	}
	link := obj(t, r.msg)["url"].(string)
	path, ok := strings.CutPrefix(link, "seb://invigil.test")
	if !ok || !strings.HasSuffix(path, "/config.seb") {
		t.Fatalf("launch link %q", link)
	}
	seb := s.browser()
	cfg := seb.get(path)
	if cfg.code != 200 || cfg.hdr.Get("Content-Type") != "application/seb" || !strings.Contains(cfg.body, "<key>startURL</key>") {
		t.Fatalf("config: %d %s %.200s", cfg.code, cfg.hdr.Get("Content-Type"), cfg.body)
	}
	token := strings.TrimSuffix(strings.TrimPrefix(path, "/seb/"), "/config.seb")
	start := seb.get(core.SEBStartPath(token))
	if start.code != 302 || start.hdr.Get("Location") != "/exam" {
		t.Fatalf("start: %d %s", start.code, start.body)
	}
	l, err := s.core.SEBLaunchByHash(mustUser(t, s.env, "cand@example.com"), core.HashToken(token))
	if err != nil {
		t.Fatal(err)
	}
	return seb, l.ConfigKey
}

func mustUser(t *testing.T, e *env, email string) *models.User {
	t.Helper()
	u, err := e.core.GetUserByEmail(email)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestSEBExamPage(t *testing.T) {
	s := sebSitting(t)
	me := map[string]any{"exam_submission": s.sub}

	// My exams says where the exam is taken.
	wantPage(t, "my exams", s.cand.get("/my-exams"), "Start Exam in Safe Exam Browser", `title="Taken in Safe Exam Browser"`)

	// In an ordinary browser: the offer to open SEB, and none of the exam.
	r := s.cand.get("/exam")
	wantPage(t, "seb offer", r, "Start exam in Safe Exam Browser", "seb.js", "Open in Safe Exam Browser",
		`sebPage(&#34;`+s.sub)
	wantNot(t, "seb offer", r, "var exam =", "examform.js", "quiz-btn")
	// The exam's calls are refused there, starting first.
	if r := s.cand.sub("start_exam", me); r.code != 403 || !strings.Contains(r.body, "Safe Exam Browser") {
		t.Fatalf("start outside SEB: %d %s", r.code, r.body)
	}
	if r := s.cand.post("/api/submission/post_tracking_info", map[string]any{"info": map[string]any{"exam_submission": s.sub}}); r.code != 403 {
		t.Fatalf("tracking outside SEB: %d %s", r.code, r.body)
	}
	// Someone else's launch is not to be had; nor one for a guest.
	if r := s.other.post("/api/seb/launch", me); r.code != 403 {
		t.Fatalf("other's launch: %d", r.code)
	}
	if r := s.guest.post("/api/seb/launch", me); r.code != 401 {
		t.Fatalf("guest launch: %d", r.code)
	}
	// The proctor still reaches the submission.
	if r := s.proctor.sub("exam_messages", me); r.code != 200 {
		t.Fatalf("proctor: %d %s", r.code, r.body)
	}

	seb, key := s.launchSEB(t)
	// Without the hash (or with a wrong one) SEB is not proven: the page
	// checks itself with SEB's JavaScript API.
	r = seb.get("/exam")
	wantPage(t, "seb unverified", r, "sebPage(&#34;"+s.sub+"&#34;, true)")
	wantNot(t, "seb unverified", r, "examform.js")
	r = seb.sebGet("/exam", "wrong")
	wantNot(t, "seb wrong key", r, "examform.js")
	if r := seb.sub("start_exam", me); r.code != 403 {
		t.Fatalf("start before proof: %d", r.code)
	}
	// With the hash SEB for Windows sends: the exam, without fullscreen.
	r = seb.sebGet("/exam", key)
	wantPage(t, "in seb", r, "examform.js", `"in_seb":true`, "quiz-btn")
	if r := seb.sub("start_exam", me); r.code != 200 {
		t.Fatalf("start in SEB: %d %s", r.code, r.body)
	}
	// The session stays proven (SEB on macOS sends no header with calls).
	if r := seb.get("/exam"); !strings.Contains(r.body, "examform.js") {
		t.Fatal("the proven session lost the exam")
	}
	if r := seb.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1}); r.code != 200 {
		t.Fatalf("question in SEB: %d %s", r.code, r.body)
	}
	// The ordinary browser is still turned away.
	if r := s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1}); r.code != 403 {
		t.Fatalf("question outside SEB: %d", r.code)
	}
	// After the exam, the result page offers to quit SEB.
	must(t, seb.sub("end_exam", me))
	wantPage(t, "result in seb", seb.get("/exam/"+s.sub), "/seb/quit", "Quit Safe Exam Browser")
	wantNot(t, "result outside seb", s.cand.get("/exam/"+s.sub), "/seb/quit")
	if r := s.guest.get("/seb/quit"); r.code != 200 || !strings.Contains(r.body, "close Safe Exam Browser") {
		t.Fatalf("quit page: %d", r.code)
	}
}

func TestSEBVerifyByScript(t *testing.T) {
	s := sebSitting(t)
	seb, key := s.launchSEB(t)
	page := "http://invigil.test/exam"

	bad := []map[string]any{
		{"url": page, "hash": core.SEBHash(page, "other")},
		{"url": "http://invigil.test/studio", "hash": core.SEBHash("http://invigil.test/studio", key)},
		{"url": "http://evil.test/exam", "hash": core.SEBHash("http://evil.test/exam", key)},
	}
	for _, b := range bad {
		if r := seb.post("/api/seb/verify", b); r.code != 403 {
			t.Fatalf("verify %v: %d", b, r.code)
		}
	}
	// A session that did not come from a launch has nothing to prove.
	if r := s.cand.post("/api/seb/verify", map[string]any{"url": page, "hash": core.SEBHash(page, key)}); r.code != 403 {
		t.Fatalf("verify outside SEB: %d", r.code)
	}
	if r := seb.post("/api/seb/verify", map[string]any{"url": page + "#q", "hash": core.SEBHash(page, key)}); r.code != 200 {
		t.Fatalf("verify: %d %s", r.code, r.body)
	}
	wantPage(t, "verified", seb.get("/exam"), "examform.js")
}

func TestSEBLinks(t *testing.T) {
	s := sebSitting(t)
	r := s.cand.post("/api/seb/launch", map[string]any{"exam_submission": s.sub})
	path := strings.TrimPrefix(obj(t, r.msg)["url"].(string), "seb://invigil.test")
	token := strings.TrimSuffix(strings.TrimPrefix(path, "/seb/"), "/config.seb")
	// A signed-in browser is not SEB, which starts with no cookies: someone
	// sent another person's link keeps their own session, and the link
	// stays unused.
	if r := s.other.get(core.SEBStartPath(token)); r.code != 403 {
		t.Fatalf("start in a signed-in browser: %d", r.code)
	}
	wantPage(t, "other's session kept", s.other.get("/profile"), "other@example.com")
	seb := s.browser()
	if r := seb.get(core.SEBStartPath(token)); r.code != 302 {
		t.Fatalf("start: %d", r.code)
	}
	// Used once.
	if r := s.browser().get(core.SEBStartPath(token)); r.code != 410 {
		t.Fatalf("second start: %d", r.code)
	}
	if r := s.browser().get(path); r.code != 410 {
		t.Fatalf("config after use: %d", r.code)
	}
	if r := s.browser().get("/seb/nope/start"); r.code != 410 {
		t.Fatalf("unknown token: %d", r.code)
	}
	// Dead after its time.
	r = s.cand.post("/api/seb/launch", map[string]any{"exam_submission": s.sub})
	late := strings.TrimPrefix(obj(t, r.msg)["url"].(string), "seb://invigil.test")
	clock.Advance(core.SEBLaunchTTL + time.Second)
	if r := s.browser().get(late); r.code != 410 {
		t.Fatalf("late config: %d", r.code)
	}

	// An exam without SEB has no launch, and its calls need none.
	on := core.FlexBool(false)
	if _, err := s.core.SaveExam(core.Scope{All: true}, s.exam, core.ExamInput{RequireSEB: &on}); err != nil {
		t.Fatal(err)
	}
	if r := s.cand.post("/api/seb/launch", map[string]any{"exam_submission": s.sub}); r.code != 400 {
		t.Fatalf("launch for a plain exam: %d", r.code)
	}
}
