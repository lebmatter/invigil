package web_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/internal/realtime"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/internal/web"
	"github.com/lebmatter/invigil/models"
)

var (
	tdb   *testutil.DB
	clock = testutil.NewClock(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
)

func TestMain(m *testing.M) {
	code := m.Run()
	if tdb != nil {
		tdb.Close()
	}
	os.Exit(code)
}

// env is a running Invigil server over a clean database.
type env struct {
	t    *testing.T
	core *core.Core
	app  *web.App
	srv  *httptest.Server
	logs *bytes.Buffer
	// files is the in-memory upload store.
	files *testutil.Uploads
	// bucket is the in-memory recordings bucket; hub carries realtime events.
	bucket *testutil.Media
	hub    *realtime.Hub
	// gateway is the fake payment gateway.
	gateway *testutil.Gateway
	// aiReply is the chat message the fake AI provider answers with;
	// aiCalls counts the requests it received.
	aiReply string
	aiCalls int
	// storageDir is the filesystem provider's directory (storage.path).
	storageDir string
}

// mcpConfig is the MCP setting of the next env; MCP is on in tests.
// transferTimeout is the recording transfer timeout of the next env (0:
// the default).
var transferTimeout time.Duration

var mcpConfig = web.MCPConfig{Enabled: true, MaxBodySize: 1 << 20, RatePerMinute: 120}

// demoConfig is the demo setting of the next env; off in tests.
var demoConfig web.DemoConfig

// apiConfig is the REST API setting of the next env; the API is on in tests.
var apiConfig = web.APIConfig{Enabled: true, MaxBodySize: 1 << 20, RatePerMinute: 120}

func newEnv(t *testing.T) *env {
	t.Helper()
	if tdb == nil {
		tdb = testutil.NewDB(t)
	}
	tdb.Reset(t)
	clock.Set(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))

	e := &env{t: t, files: testutil.NewUploads(), storageDir: filepath.Join(t.TempDir(), "recordings")}
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e.aiCalls++
		io.WriteString(w, `{"choices":[{"message":`+e.aiReply+`}]}`)
	}))
	t.Cleanup(provider.Close)
	aiClient, err := ai.New(ai.Config{APIKey: "test-key", BaseURL: provider.URL, TextModel: "text", ImageModel: "image"})
	if err != nil {
		t.Fatal(err)
	}

	e.bucket, e.hub, e.gateway = testutil.NewMedia(), realtime.New(), testutil.NewGateway()
	t.Cleanup(e.hub.Close)
	co := core.New(tdb.DB, tdb.Queries, core.Opt{RootURL: "http://invigil.test", Now: clock.Now, BcryptCost: bcrypt.MinCost,
		Uploads: e.files, Media: e.bucket, Notify: e.hub, Payments: e.gateway, Typst: testutil.Typst(),
		NoRecording: demoConfig.Enabled})
	if err := co.InstallDefaultEmailTemplates(); err != nil {
		t.Fatal(err)
	}
	au, err := auth.New(tdb.DB.DB, co, auth.Opt{})
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	app, err := web.New(co, au, tdb.FS, web.Config{RootURL: "http://invigil.test", AI: aiClient,
		Hub: e.hub, EventPing: 20 * time.Millisecond, Configured: map[string]bool{"ai": true, "smtp": false}, Storage: media.StorageConfig{Path: e.storageDir}, MCP: mcpConfig, API: apiConfig, TransferTimeout: transferTimeout, Demo: demoConfig}, log.New(logs, "", 0))
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app.Echo())
	t.Cleanup(srv.Close)
	e.core, e.srv, e.logs, e.app = co, srv, logs, app
	t.Cleanup(app.Wait)
	return e
}

// browser is a cookie-keeping client that sends the CSRF token like the
// frontend does.
type browser struct {
	e  *env
	cl *http.Client
}

func (e *env) browser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{e: e, cl: &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}}
}

type resp struct {
	code int
	body string
	hdr  http.Header
	msg  any // the decoded `message` field of a JSON response
}

func (b *browser) do(req *http.Request) resp {
	b.e.t.Helper()
	r, err := b.cl.Do(req)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer r.Body.Close()
	raw, _ := io.ReadAll(r.Body)
	out := resp{code: r.StatusCode, body: string(raw), hdr: r.Header}
	var env map[string]any
	if json.Unmarshal(raw, &env) == nil {
		out.msg = env["message"]
	}
	return out
}

func (b *browser) get(path string) resp {
	req, _ := http.NewRequest("GET", b.e.srv.URL+path, nil)
	return b.do(req)
}

// csrf returns the token from the CSRF cookie, fetching a page first if needed.
func (b *browser) csrf() string {
	u, _ := url.Parse(b.e.srv.URL)
	find := func() string {
		for _, ck := range b.cl.Jar.Cookies(u) {
			if ck.Name == "invigil_csrf" {
				return ck.Value
			}
		}
		return ""
	}
	if tok := find(); tok != "" {
		return tok
	}
	b.get("/api/ping")
	return find()
}

// post sends a JSON API call with the CSRF header.
func (b *browser) post(path string, body any) resp {
	return b.postWith(path, body, b.csrf())
}

func (b *browser) postWith(path string, body any, csrf string) resp {
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest("POST", b.e.srv.URL+path, bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	if csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	return b.do(req)
}

// user creates an account with a password.
func (e *env) user(email, password string, roles ...string) *models.User {
	e.t.Helper()
	u, err := e.core.CreateUser(core.NewUser{Email: email, FirstName: "Test", LastName: "User", Roles: roles})
	if err != nil {
		e.t.Fatal(err)
	}
	if password != "" {
		if err := e.core.SetPassword(u.ID, password); err != nil {
			e.t.Fatal(err)
		}
	}
	return u
}

// login returns a browser logged in as the user.
func (e *env) login(email, password string) *browser {
	e.t.Helper()
	b := e.browser()
	r := b.post("/api/auth/login", map[string]string{"email": email, "password": password})
	if r.code != 200 {
		e.t.Fatalf("login as %s failed: %d %s", email, r.code, r.body)
	}
	return b
}

const pw = "correct horse battery"

func TestStaticAndPing(t *testing.T) {
	e := newEnv(t)
	b := e.browser()

	r := b.get("/api/ping")
	if r.code != 200 || r.msg != "pong" {
		t.Fatalf("ping: %d %q", r.code, r.body)
	}
	for _, h := range []string{"X-Content-Type-Options", "X-Frame-Options", "Referrer-Policy"} {
		if r.hdr.Get(h) == "" {
			t.Errorf("missing security header %s", h)
		}
	}

	for _, p := range []string{"/static/js/invigil.js", "/static/css/exam-result.css", "/static/vendor/oat-1.1.0.min.css", "/static/img/favicon.svg"} {
		if r := b.get(p); r.code != 200 || len(r.body) == 0 {
			t.Errorf("static %s: %d", p, r.code)
		}
	}
	if r := b.get("/static/nope.js"); r.code != 404 {
		t.Errorf("missing static file: %d, want 404", r.code)
	}
	// Static files must not be able to escape the embedded tree.
	if r := b.get("/static/../schema.sql"); r.code == 200 && strings.Contains(r.body, "CREATE TABLE") {
		t.Error("path traversal out of /static served schema.sql")
	}
	if r := b.get("/schema.sql"); r.code != 404 {
		t.Errorf("/schema.sql is reachable: %d", r.code)
	}
}

func TestPagesRender(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw, models.RoleCandidate)
	e.user("m@example.com", pw, models.RoleManager)
	e.user("p@example.com", pw, models.RolePartner)

	guest := e.browser()
	for _, p := range []string{"/login", "/forgot-password", "/set-password", "/set-password?token=bogus"} {
		r := guest.get(p)
		if r.code != 200 || !strings.Contains(r.body, "</html>") {
			t.Errorf("guest %s: %d", p, r.code)
		}
		if strings.Contains(r.body, "<no value>") || strings.Contains(r.body, "ZgotmplZ") {
			t.Errorf("%s rendered a template placeholder", p)
		}
	}
	if r := guest.get("/set-password?token=bogus"); !strings.Contains(r.body, "invalid or has expired") {
		t.Error("bad token page does not say the link is invalid")
	}
	if r := guest.get("/"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Errorf("/: %d %q", r.code, r.hdr.Get("Location"))
	}
	for _, p := range []string{"/dashboard", "/profile"} {
		r := guest.get(p)
		if r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login?redirect-to=") {
			t.Errorf("guest %s: %d %q", p, r.code, r.hdr.Get("Location"))
		}
	}
	if r := guest.get("/no-such-page"); r.code != 404 || !strings.Contains(r.body, "does not exist") {
		t.Errorf("404 page: %d", r.code)
	}

	cases := []struct {
		email            string
		wantNav, missing string
		home             string
	}{
		{"u@example.com", `href="/my-exams"`, `href="/admin"`, "/my-exams"},
		{"m@example.com", `href="/studio`, `href="/admin`, "/studio"},
		// A partner user not yet linked to a partner has nothing in the
		// studio (it says why) but can still sit exams.
		{"p@example.com", `href="/studio`, `href="/admin"`, "/my-exams"},
	}
	if r := e.login("p@example.com", pw).get("/studio"); r.code != 403 || !strings.Contains(r.body, "not linked to any exam partner") {
		t.Errorf("unlinked partner studio: %d", r.code)
	}
	for _, tc := range cases {
		b := e.login(tc.email, pw)
		for _, p := range []string{tc.home, "/profile"} {
			r := b.get(p)
			if r.code != 200 {
				t.Fatalf("%s %s: %d", tc.email, p, r.code)
			}
			if !strings.Contains(r.body, tc.email) || !strings.Contains(r.body, tc.wantNav) {
				t.Errorf("%s %s: navbar is missing the user or %s", tc.email, p, tc.wantNav)
			}
			if tc.missing != "" && strings.Contains(r.body, tc.missing) {
				t.Errorf("%s %s: navbar shows %s", tc.email, p, tc.missing)
			}
			if r.hdr.Get("Cache-Control") != "no-store" {
				t.Errorf("%s is cacheable", p)
			}
		}
		// A logged-in user is sent on from the login page.
		if r := b.get("/login?redirect-to=/profile"); r.code != 302 || r.hdr.Get("Location") != "/profile" {
			t.Errorf("login page for a logged-in user: %d %q", r.code, r.hdr.Get("Location"))
		}
	}
}

func TestTemplateEscaping(t *testing.T) {
	e := newEnv(t)
	u := e.user("x@example.com", pw)
	if err := e.core.UpdateUserProfile(u.ID, `<script>alert(1)</script>`, `"onmouseover="x`); err != nil {
		t.Fatal(err)
	}
	b := e.login("x@example.com", pw)
	for _, p := range []string{"/my-exams", "/profile"} {
		r := b.get(p)
		if strings.Contains(r.body, "<script>alert(1)</script>") {
			t.Errorf("%s: user-supplied name rendered as HTML", p)
		}
		if strings.Contains(r.body, `value=""onmouseover="x"`) {
			t.Errorf("%s: attribute injection", p)
		}
	}
	// The redirect target is reflected into the login page; it must stay inert.
	r := e.browser().get(`/login?redirect-to=` + url.QueryEscape(`/x"</script><script>alert(1)</script>`))
	if strings.Contains(r.body, "<script>alert(1)</script>") {
		t.Error("login page reflected the redirect target unescaped")
	}
}

func TestLoginFlow(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw, models.RoleCandidate)
	b := e.browser()

	r := b.post("/api/auth/login", map[string]string{"email": "u@example.com", "password": "wrong"})
	if r.code != 401 || r.msg != "Invalid email or password" {
		t.Fatalf("wrong password: %d %v", r.code, r.msg)
	}
	r = b.post("/api/auth/login", map[string]string{"email": "nobody@example.com", "password": "whatever1"})
	if r.code != 401 || r.msg != "Invalid email or password" {
		t.Fatalf("unknown user must look the same as a wrong password: %d %v", r.code, r.msg)
	}

	r = b.post("/api/auth/login", map[string]string{"email": " U@Example.com ", "password": pw, "next": "/profile"})
	if r.code != 200 {
		t.Fatalf("login: %d %s", r.code, r.body)
	}
	if got := r.msg.(map[string]any)["redirect"]; got != "/profile" {
		t.Fatalf("redirect = %v", got)
	}
	if r := b.get("/profile"); r.code != 200 {
		t.Fatalf("dashboard after login: %d", r.code)
	}

	// An off-site redirect target is replaced.
	b2 := e.browser()
	r = b2.post("/api/auth/login", map[string]string{"email": "u@example.com", "password": pw, "next": "https://evil.example"})
	if got := r.msg.(map[string]any)["redirect"]; got != "/dashboard" {
		t.Fatalf("open redirect: %v", got)
	}

	r = b.post("/api/auth/logout", nil)
	if r.code != 200 {
		t.Fatalf("logout: %d", r.code)
	}
	if r := b.get("/profile"); r.code != 302 {
		t.Fatalf("still logged in after logout: %d", r.code)
	}
	// Protected API calls answer 401 JSON, not a redirect.
	r = b.post("/api/auth/update_profile", map[string]string{"first_name": "X"})
	if r.code != 401 || r.msg == nil {
		t.Fatalf("guest api call: %d %s", r.code, r.body)
	}
}

func TestCSRF(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw)
	b := e.login("u@example.com", pw)

	body := map[string]string{"first_name": "Changed"}
	if r := b.postWith("/api/auth/update_profile", body, ""); r.code == 200 {
		t.Fatal("POST without a CSRF token was accepted")
	}
	if r := b.postWith("/api/auth/update_profile", body, "forged-token-value-0000000000000"); r.code != 403 {
		t.Fatalf("POST with a forged CSRF token: %d, want 403", r.code)
	}
	u, _ := e.core.GetUserByEmail("u@example.com")
	if u.FirstName == "Changed" {
		t.Fatal("profile changed without a valid CSRF token")
	}
	if r := b.post("/api/auth/update_profile", body); r.code != 200 {
		t.Fatalf("POST with a valid token: %d %s", r.code, r.body)
	}

	// Login itself is CSRF-protected too (prevents login CSRF).
	if r := e.browser().postWith("/api/auth/login", map[string]string{"email": "u@example.com", "password": pw}, ""); r.code == 200 {
		t.Fatal("login without a CSRF token was accepted")
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw)
	b := e.browser()

	for i := 0; i < 10; i++ {
		if r := b.post("/api/auth/login", map[string]string{"email": "u@example.com", "password": "bad"}); r.code != 401 {
			t.Fatalf("attempt %d: %d", i+1, r.code)
		}
	}
	// Locked now, even with the right password.
	if r := b.post("/api/auth/login", map[string]string{"email": "U@example.com", "password": pw}); r.code != 429 {
		t.Fatalf("11th attempt: %d, want 429", r.code)
	}
	clock.Advance(5*time.Minute + time.Second)
	if r := b.post("/api/auth/login", map[string]string{"email": "u@example.com", "password": pw}); r.code != 200 {
		t.Fatalf("after the window: %d", r.code)
	}

	// Good logins do not count: an exam hall behind one address gets in.
	for i := 0; i < 60; i++ {
		if r := e.browser().post("/api/auth/login", map[string]string{"email": "u@example.com", "password": pw}); r.code != 200 {
			t.Fatalf("good login %d from the same address: %d", i+1, r.code)
		}
	}
	// Guessing across many accounts from one address is still stopped.
	for i := 0; i < 50; i++ {
		who := fmt.Sprintf("guess%d@example.com", i)
		if r := b.post("/api/auth/login", map[string]string{"email": who, "password": "bad"}); r.code != 401 {
			t.Fatalf("guess %d: %d", i+1, r.code)
		}
	}
	if r := e.browser().post("/api/auth/login", map[string]string{"email": "u@example.com", "password": pw}); r.code != 429 {
		t.Fatalf("after 50 bad guesses from the address: %d, want 429", r.code)
	}
}

// An email of any size answers like a wrong one, and the rate limiter keeps
// a short key for it, not the request.
func TestLoginHugeEmail(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	huge := strings.Repeat("a", 1<<20) + "@example.com"
	before := e.core.Limiter().Len()
	if r := b.post("/api/auth/login", map[string]string{"email": huge, "password": "bad"}); r.code != 401 {
		t.Fatalf("login: %d", r.code)
	}
	if r := b.post("/api/auth/forgot_password", map[string]string{"email": huge}); r.code != 200 {
		t.Fatalf("forgot: %d", r.code)
	}
	if n := e.core.Limiter().Len() - before; n != 4 {
		t.Fatalf("%d new limiter windows, want 4", n)
	}
	if _, err := e.core.GetUserByEmail(huge); core.ErrCode(err) != 404 {
		t.Fatalf("lookup: %v", err)
	}
}

func TestForgotAndSetPassword(t *testing.T) {
	e := newEnv(t)
	u := e.user("u@example.com", pw)
	off := e.user("off@example.com", pw)
	if err := e.core.SetUserEnabled(off.ID, false); err != nil {
		t.Fatal(err)
	}
	b := e.browser()

	// Same answer for a real, an unknown and a disabled account.
	for _, email := range []string{"u@example.com", "ghost@example.com", "off@example.com"} {
		if r := b.post("/api/auth/forgot_password", map[string]string{"email": email}); r.code != 200 || r.msg != "ok" {
			t.Fatalf("forgot %s: %d %s", email, r.code, r.body)
		}
	}
	e.app.Wait()

	var mails []models.OutboxMail
	if _, _, err := e.core.ProcessOutbox(10, func(m models.OutboxMail) error { mails = append(mails, m); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(mails) != 1 || mails[0].Recipient != "u@example.com" {
		t.Fatalf("expected exactly one mail, to the real enabled account; got %+v", mails)
	}
	i := strings.Index(mails[0].Body, "/set-password?token=")
	tok := mails[0].Body[i+len("/set-password?token="):]
	tok = tok[:strings.Index(tok, `"`)]

	r := b.get("/set-password?token=" + tok)
	if r.code != 200 || !strings.Contains(r.body, "u@example.com") || r.hdr.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("set-password page: %d referrer=%q", r.code, r.hdr.Get("Referrer-Policy"))
	}

	if r := b.post("/api/auth/set_password", map[string]string{"token": tok, "password": "short"}); r.code != 400 {
		t.Fatalf("short password: %d", r.code)
	}
	if r := b.post("/api/auth/set_password", map[string]string{"token": "bogus", "password": "a new password 1"}); r.code != 400 {
		t.Fatalf("bogus token: %d", r.code)
	}
	stale := e.login("u@example.com", pw) // someone signed in with the old password
	r = b.post("/api/auth/set_password", map[string]string{"token": tok, "password": "a new password 1"})
	if r.code != 200 || r.msg.(map[string]any)["redirect"] != "/dashboard" {
		t.Fatalf("set password: %d %s", r.code, r.body)
	}
	if r := stale.get("/profile"); r.code == 200 {
		t.Fatal("a session from before the reset is still signed in")
	}
	// Signed in afterwards, the old password is dead, the token is spent.
	if r := b.get("/profile"); r.code != 200 {
		t.Fatalf("not signed in after setting the password: %d", r.code)
	}
	if _, err := e.core.Authenticate("u@example.com", pw); err == nil {
		t.Fatal("old password still works")
	}
	if r := e.browser().post("/api/auth/set_password", map[string]string{"token": tok, "password": "another password"}); r.code != 400 {
		t.Fatalf("token reuse: %d", r.code)
	}
	if got, _ := e.core.GetUser(u.ID); got.LastLogin == nil {
		t.Fatal("login not recorded")
	}

	// Per-account throttle.
	b3 := e.browser()
	for i := 0; i < 2; i++ {
		b3.post("/api/auth/forgot_password", map[string]string{"email": "u@example.com"})
	}
	if r := b3.post("/api/auth/forgot_password", map[string]string{"email": "u@example.com"}); r.code != 429 {
		t.Fatalf("forgot-password throttle: %d, want 429", r.code)
	}
}

func TestSignup(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw)
	b := e.browser()
	in := map[string]string{"first_name": "Nia", "last_name": "New", "email": "New@Example.com"}

	// Closed until an admin opens it: no page, no link to it, no accounts.
	if r := b.get("/signup"); r.code != 302 || r.hdr.Get("Location") != "/login" {
		t.Fatalf("closed page: %d %q", r.code, r.hdr.Get("Location"))
	}
	if r := b.get("/login"); strings.Contains(r.body, `href="/signup"`) {
		t.Error("login links to a closed sign-up")
	}
	if r := b.post("/api/auth/signup", in); r.code != 403 {
		t.Fatalf("closed api: %d", r.code)
	}
	if _, err := e.core.GetUserByEmail("new@example.com"); err == nil {
		t.Fatal("an account was made while sign-up was closed")
	}

	if err := e.core.SaveSettings(models.Settings{AllowSignup: true, AllowedEmailDomains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	if r := b.get("/signup"); r.code != 200 || !strings.Contains(r.body, `id="signupForm"`) {
		t.Fatalf("open page: %d", r.code)
	}
	if r := b.get("/login"); !strings.Contains(r.body, `href="/signup"`) {
		t.Error("login does not link to sign-up")
	}

	for name, bad := range map[string]map[string]string{
		"no name":      {"first_name": " ", "email": "x@example.com"},
		"bad email":    {"first_name": "X", "email": "not-an-email"},
		"other domain": {"first_name": "X", "email": "x@elsewhere.org"},
	} {
		if r := b.post("/api/auth/signup", bad); r.code != 400 {
			t.Errorf("%s: %d", name, r.code)
		}
	}

	// The same answer for a new address and for one that has an account.
	for _, email := range []string{in["email"], "u@example.com"} {
		in["email"] = email
		if r := b.post("/api/auth/signup", in); r.code != 200 || r.msg != "ok" {
			t.Fatalf("signup %s: %d %s", email, r.code, r.body)
		}
	}
	e.app.Wait()
	u, err := e.core.GetUserByEmail("new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if u.FullName != "Nia New" || u.PasswordHash != "" || !u.HasRole(models.RoleCandidate) || u.IsStaff() {
		t.Fatalf("new account: %+v", u)
	}

	var mails []models.OutboxMail
	if _, _, err := e.core.ProcessOutbox(10, func(m models.OutboxMail) error { mails = append(mails, m); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(mails) != 2 {
		t.Fatalf("%d mails, want a link for each address", len(mails))
	}
	var body string
	for _, m := range mails {
		if m.Recipient == "new@example.com" {
			body = m.Body
		}
	}
	i := strings.Index(body, "/set-password?token=")
	if i < 0 {
		t.Fatalf("no link in the mail: %s", body)
	}
	tok := body[i+len("/set-password?token="):]
	tok = tok[:strings.Index(tok, `"`)]
	if r := b.post("/api/auth/set_password", map[string]string{"token": tok, "password": "a new password 1"}); r.code != 200 {
		t.Fatalf("set password: %d %s", r.code, r.body)
	}
	if r := b.get("/profile"); r.code != 200 || !strings.Contains(r.body, "new@example.com") {
		t.Fatalf("dashboard after sign-up: %d", r.code)
	}

	// Signed in, the page has nothing to offer.
	if r := b.get("/signup"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Fatalf("signed in: %d %q", r.code, r.hdr.Get("Location"))
	}

	// One address can ask only a few times an hour.
	g := e.browser()
	in["email"] = "again@example.com"
	for i := 0; i < 3; i++ {
		if r := g.post("/api/auth/signup", in); r.code != 200 {
			t.Fatalf("ask %d: %d", i+1, r.code)
		}
	}
	if r := g.post("/api/auth/signup", in); r.code != 429 {
		t.Fatalf("fourth ask: %d, want 429", r.code)
	}
}

func TestSetPasswordForDisabledUserDoesNotLogIn(t *testing.T) {
	e := newEnv(t)
	u := e.user("off@example.com", "")
	tok, err := e.core.CreatePasswordToken(u.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.core.SetUserEnabled(u.ID, false); err != nil {
		t.Fatal(err)
	}
	b := e.browser()
	r := b.post("/api/auth/set_password", map[string]string{"token": tok, "password": "a new password 1"})
	if r.code != 200 || r.msg.(map[string]any)["redirect"] != "/login" {
		t.Fatalf("disabled user: %d %s", r.code, r.body)
	}
	if r := b.get("/profile"); r.code != 302 {
		t.Fatal("disabled user was signed in")
	}
}

func TestProfileAndChangePassword(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw)
	b := e.login("u@example.com", pw)

	if r := b.post("/api/auth/update_profile", map[string]string{"first_name": "", "last_name": "x"}); r.code != 400 {
		t.Fatalf("empty first name: %d", r.code)
	}
	if r := b.post("/api/auth/update_profile", map[string]string{"first_name": "Asha", "last_name": "Rao"}); r.code != 200 {
		t.Fatalf("update profile: %d", r.code)
	}
	r := b.get("/profile")
	if !strings.Contains(r.body, `value="Asha"`) {
		t.Fatal("profile page does not show the new name")
	}
	// The profile is on the public layout, as Open exams and My exams are.
	for _, want := range []string{"site-footer", `class="profile-row"`, `data-name="Asha Rao"`, "Change password", `href="/my-exams">My exams</a>`} {
		if !strings.Contains(r.body, want) {
			t.Errorf("profile page is missing %q", want)
		}
	}
	for _, not := range []string{"<aside data-sidebar", "bootstrap", "dashboard.css", "data-feather"} {
		if strings.Contains(r.body, not) {
			t.Errorf("profile page still has %q", not)
		}
	}

	if r := b.post("/api/auth/change_password", map[string]string{"current_password": "nope", "new_password": "brand new password"}); r.code != 400 {
		t.Fatalf("wrong current password: %d", r.code)
	}
	other := e.login("u@example.com", pw) // a second device
	bystander := func() *browser { e.user("v@example.com", pw); return e.login("v@example.com", pw) }()
	if r := b.post("/api/auth/change_password", map[string]string{"current_password": pw, "new_password": "brand new password"}); r.code != 200 {
		t.Fatalf("change password: %d %s", r.code, r.body)
	}
	// The other device is signed out; someone else's session is untouched.
	if r := other.get("/profile"); r.code == 200 {
		t.Fatal("another device stayed signed in after the password changed")
	}
	if r := bystander.get("/profile"); r.code != 200 {
		t.Fatalf("another user's session was ended: %d", r.code)
	}
	// Still signed in on this browser, and the new password works.
	if r := b.get("/profile"); r.code != 200 {
		t.Fatalf("signed out after changing password: %d", r.code)
	}
	e.login("u@example.com", "brand new password")

	if r := b.post("/api/auth/change_password", "not-an-object"); r.code != 400 {
		t.Fatalf("malformed body: %d", r.code)
	}
}

func TestBadBodiesAndErrors(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	for _, p := range []string{"/api/auth/login", "/api/auth/forgot_password", "/api/auth/set_password"} {
		if r := b.post(p, "not-an-object"); r.code != 400 || r.msg == nil {
			t.Errorf("%s with a malformed body: %d %s", p, r.code, r.body)
		}
	}
	// Unknown API routes answer JSON.
	r := b.get("/api/nope")
	if r.code != 404 || r.msg == nil {
		t.Fatalf("unknown api route: %d %s", r.code, r.body)
	}
	if r := b.get("/auth/oidc/login"); r.code != 404 {
		t.Fatalf("oidc when disabled: %d", r.code)
	}
	if r := b.get("/auth/oidc/callback"); r.code != 404 {
		t.Fatalf("oidc callback when disabled: %d", r.code)
	}
	if r := b.get("/login"); strings.Contains(r.body, "Login with") {
		t.Fatal("login page offers SSO when it is disabled")
	}
}

// Forgot-password and sign-up answer before doing anything that depends on
// whether the account exists (making a token, an account, a mail), so the
// response time cannot tell which emails are registered. Sign-up refuses an
// email outside the allowed domains whether or not it has an account.
func TestAccountWorkIsNotTimed(t *testing.T) {
	e := newEnv(t)
	e.user("u@example.com", pw)
	if err := e.core.SaveSettings(models.Settings{AllowSignup: true, AllowedEmailDomains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	// An account from before the domain rule.
	if _, err := tdb.DB.Exec(`UPDATE users SET email = 'old@elsewhere.org' WHERE email = 'u@example.com'`); err != nil {
		t.Fatal(err)
	}
	e.user("v@example.com", pw)
	outbox := func() []models.OutboxMail {
		var mails []models.OutboxMail
		if _, _, err := e.core.ProcessOutbox(10, func(m models.OutboxMail) error { mails = append(mails, m); return nil }); err != nil {
			t.Fatal(err)
		}
		return mails
	}

	release := e.app.HoldBackground()
	b := e.browser()
	if r := b.post("/api/auth/forgot_password", map[string]string{"email": "v@example.com"}); r.code != 200 || r.msg != "ok" {
		t.Fatalf("forgot: %d %s", r.code, r.body)
	}
	for _, email := range []string{"v@example.com", "fresh@example.com"} {
		in := map[string]string{"first_name": "X", "email": email}
		if r := b.post("/api/auth/signup", in); r.code != 200 || r.msg != "ok" {
			t.Fatalf("signup %s: %d %s", email, r.code, r.body)
		}
	}
	if m := outbox(); len(m) != 0 {
		t.Fatalf("mail queued before the response: %+v", m)
	}
	if _, err := e.core.GetUserByEmail("fresh@example.com"); err == nil {
		t.Fatal("account made before the response")
	}
	release()
	e.app.Wait()
	if m := outbox(); len(m) != 3 {
		t.Fatalf("%d mails after the background work, want 3", len(m))
	}
	if _, err := e.core.GetUserByEmail("fresh@example.com"); err != nil {
		t.Fatalf("account not made: %v", err)
	}

	// Outside the allowed domains: the same refusal with or without an
	// account, and nothing sent.
	for _, email := range []string{"old@elsewhere.org", "nobody@elsewhere.org"} {
		r := b.post("/api/auth/signup", map[string]string{"first_name": "X", "email": email})
		if r.code != 400 || !strings.Contains(fmt.Sprint(r.msg), "not allowed") {
			t.Errorf("signup %s: %d %v", email, r.code, r.msg)
		}
	}
	e.app.Wait()
	if m := outbox(); len(m) != 0 {
		t.Fatalf("mail sent for a refused domain: %+v", m)
	}
}
