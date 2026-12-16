package auth_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"github.com/labstack/echo/v4"
	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

var tdb *testutil.DB

func TestMain(m *testing.M) {
	code := m.Run()
	if tdb != nil {
		tdb.Close()
	}
	os.Exit(code)
}

// env is a running test server with its own cookie-jar client.
type env struct {
	t    *testing.T
	core *core.Core
	auth *auth.Auth
	srv  *httptest.Server
	cl   *http.Client
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if tdb == nil {
		tdb = testutil.NewDB(t)
	}
	tdb.Reset(t)
	co := core.New(tdb.DB, tdb.Queries, core.Opt{BcryptCost: bcrypt.MinCost})
	a, err := auth.New(tdb.DB.DB, co, auth.Opt{})
	if err != nil {
		t.Fatal(err)
	}

	e := echo.New()
	e.HideBanner = true
	e.Use(a.Load)
	e.GET("/login-as/:id", func(c echo.Context) error {
		id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
		if err := a.Login(c, id); err != nil {
			return err
		}
		return c.String(200, "ok")
	})
	e.GET("/logout", func(c echo.Context) error {
		a.Logout(c)
		return c.String(200, "bye")
	})
	who := func(c echo.Context) error {
		if u := auth.User(c); u != nil {
			return c.String(200, u.Email)
		}
		return c.String(200, "guest")
	}
	e.GET("/me", who)
	e.GET("/page", who, auth.RequireLogin)
	e.GET("/api/me", who, auth.RequireLogin)
	e.GET("/admin", who, auth.RequireRoles(models.RoleAdmin, models.RoleManager))
	e.GET("/api/admin", who, auth.RequireRoles(models.RoleAdmin, models.RoleManager))
	e.GET("/auth/oidc/login", a.OIDCStart)
	e.GET("/auth/oidc/callback", func(c echo.Context) error {
		next, err := a.OIDCCallback(c)
		if err != nil {
			return err
		}
		return c.Redirect(http.StatusFound, next)
	})

	srv := httptest.NewServer(e)
	t.Cleanup(srv.Close)
	en := &env{t: t, core: co, auth: a, srv: srv}
	en.cl = en.client()
	return en
}

// client returns a browser-like client: cookies kept, redirects not followed.
func (e *env) client() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (e *env) get(cl *http.Client, path string) (int, string, http.Header) {
	e.t.Helper()
	resp, err := cl.Get(e.srv.URL + path)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), resp.Header
}

func (e *env) user(email string, roles ...string) *models.User {
	e.t.Helper()
	u, err := e.core.CreateUser(core.NewUser{Email: email, FirstName: "T", Roles: roles})
	if err != nil {
		e.t.Fatal(err)
	}
	return u
}

func (e *env) loginAs(cl *http.Client, u *models.User) {
	e.t.Helper()
	if code, _, _ := e.get(cl, fmt.Sprintf("/login-as/%d", u.ID)); code != 200 {
		e.t.Fatalf("login-as returned %d", code)
	}
}

func (e *env) sessionCookie(cl *http.Client) string {
	u, _ := url.Parse(e.srv.URL)
	for _, ck := range cl.Jar.Cookies(u) {
		if ck.Name == "invigil_session" {
			return ck.Value
		}
	}
	return ""
}

func TestLoginLogout(t *testing.T) {
	e := newEnv(t)
	u := e.user("a@example.com", models.RoleCandidate)

	if _, body, _ := e.get(e.cl, "/me"); body != "guest" {
		t.Fatalf("expected guest, got %q", body)
	}
	e.loginAs(e.cl, u)
	if _, body, _ := e.get(e.cl, "/me"); body != "a@example.com" {
		t.Fatalf("expected the logged-in user, got %q", body)
	}

	// The cookie must be HttpOnly and SameSite=Lax.
	resp, _ := e.client().Get(e.srv.URL + fmt.Sprintf("/login-as/%d", u.ID))
	resp.Body.Close()
	sc := resp.Header.Get("Set-Cookie")
	if !strings.Contains(sc, "HttpOnly") || !strings.Contains(sc, "SameSite=Lax") {
		t.Fatalf("session cookie flags missing: %q", sc)
	}

	old := e.sessionCookie(e.cl)
	e.get(e.cl, "/logout")
	if _, body, _ := e.get(e.cl, "/me"); body != "guest" {
		t.Fatal("still logged in after logout")
	}

	// A stolen copy of the old cookie is dead after logout.
	req, _ := http.NewRequest("GET", e.srv.URL+"/me", nil)
	req.AddCookie(&http.Cookie{Name: "invigil_session", Value: old})
	r2, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if string(b) != "guest" {
		t.Fatal("session survived logout")
	}
}

func TestLoginRotatesSessionID(t *testing.T) {
	e := newEnv(t)
	a := e.user("a@example.com")
	b := e.user("b@example.com")

	e.loginAs(e.cl, a)
	first := e.sessionCookie(e.cl)
	e.loginAs(e.cl, b)
	second := e.sessionCookie(e.cl)
	if first == "" || first == second {
		t.Fatal("session id was not rotated on login (session fixation)")
	}
	if _, body, _ := e.get(e.cl, "/me"); body != "b@example.com" {
		t.Fatalf("expected b, got %q", body)
	}

	// The first session id no longer resolves to anyone.
	req, _ := http.NewRequest("GET", e.srv.URL+"/me", nil)
	req.AddCookie(&http.Cookie{Name: "invigil_session", Value: first})
	resp, _ := http.DefaultClient.Do(req)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "guest" {
		t.Fatal("old session id still valid after re-login")
	}
}

func TestForgedAndStaleSessions(t *testing.T) {
	e := newEnv(t)
	u := e.user("a@example.com")

	// A made-up session id is a guest.
	req, _ := http.NewRequest("GET", e.srv.URL+"/me", nil)
	req.AddCookie(&http.Cookie{Name: "invigil_session", Value: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"})
	resp, _ := http.DefaultClient.Do(req)
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if string(body) != "guest" {
		t.Fatal("forged session id was accepted")
	}

	// Disabling the account ends its sessions.
	e.loginAs(e.cl, u)
	if err := e.core.SetUserEnabled(u.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := e.get(e.cl, "/me"); body != "guest" {
		t.Fatal("disabled user still has a session")
	}
	if err := e.core.SetUserEnabled(u.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, body, _ := e.get(e.cl, "/me"); body != "guest" {
		t.Fatal("session came back after re-enabling the account")
	}

	if err := e.auth.Prune(); err != nil {
		t.Fatalf("prune: %v", err)
	}
}

func TestRequireLoginAndRoles(t *testing.T) {
	e := newEnv(t)
	cand := e.user("cand@example.com", models.RoleCandidate)
	mgr := e.user("mgr@example.com", models.RoleManager)

	// Guest: pages redirect to login with the destination, the API gets 401.
	code, _, hdr := e.get(e.cl, "/page?x=1")
	if code != 302 || hdr.Get("Location") != "/login?redirect-to=%2Fpage%3Fx%3D1" {
		t.Fatalf("guest page: %d %q", code, hdr.Get("Location"))
	}
	if code, _, _ := e.get(e.cl, "/api/me"); code != 401 {
		t.Fatalf("guest api: %d, want 401", code)
	}
	if code, _, _ := e.get(e.cl, "/api/admin"); code != 401 {
		t.Fatalf("guest admin api: %d, want 401", code)
	}
	if code, _, hdr := e.get(e.cl, "/admin"); code != 302 || !strings.HasPrefix(hdr.Get("Location"), "/login") {
		t.Fatalf("guest admin page: %d %q", code, hdr.Get("Location"))
	}

	// Candidate: logged in but lacks the role.
	e.loginAs(e.cl, cand)
	if code, body, _ := e.get(e.cl, "/page"); code != 200 || body != "cand@example.com" {
		t.Fatalf("candidate page: %d %q", code, body)
	}
	if code, _, _ := e.get(e.cl, "/api/admin"); code != 403 {
		t.Fatalf("candidate admin api: %d, want 403", code)
	}
	if code, _, hdr := e.get(e.cl, "/admin"); code != 302 || hdr.Get("Location") != "/dashboard" {
		t.Fatalf("candidate admin page: %d %q", code, hdr.Get("Location"))
	}

	// Manager passes.
	cl := e.client()
	e.loginAs(cl, mgr)
	if code, body, _ := e.get(cl, "/api/admin"); code != 200 || body != "mgr@example.com" {
		t.Fatalf("manager admin api: %d %q", code, body)
	}

	// Losing the role takes effect on the next request.
	if err := e.core.SetUserRoles(mgr.ID, []string{models.RoleCandidate}); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := e.get(cl, "/api/admin"); code != 403 {
		t.Fatalf("demoted manager: %d, want 403", code)
	}
}

func TestSafeNext(t *testing.T) {
	cases := map[string]string{
		"":                          "/dashboard",
		"/exam":                     "/exam",
		"/exam-studio?tab=users#x":  "/exam-studio?tab=users#x",
		"//evil.example":            "/dashboard",
		"/\\evil.example":           "/dashboard",
		"https://evil.example/":     "/dashboard",
		"evil.example":              "/dashboard",
		"javascript:alert(1)":       "/dashboard",
		"/ok\r\nSet-Cookie: x=1":    "/dashboard",
		"/%2f%2fevil.example":       "/%2f%2fevil.example",
		"http:/evil.example":        "/dashboard",
		"/login?redirect-to=//evil": "/login?redirect-to=//evil",
	}
	for in, want := range cases {
		if got := auth.SafeNext(in); got != want {
			t.Errorf("SafeNext(%q) = %q, want %q", in, got, want)
		}
	}
}

// --- OIDC ------------------------------------------------------------------

// fakeIDP is a minimal OpenID provider: discovery, JWKS and a token endpoint
// that returns an ID token built from the claims the test sets.
type fakeIDP struct {
	srv    *httptest.Server
	key    *rsa.PrivateKey
	mu     sync.Mutex
	claims map[string]any
	// failToken makes the token endpoint return an error.
	failToken bool
	// omitIDToken leaves id_token out of the token response.
	omitIDToken bool
	// signWith, when set, signs with a key the provider does not publish.
	signWith *rsa.PrivateKey
}

func newFakeIDP(t *testing.T) *fakeIDP {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakeIDP{key: key, claims: map[string]any{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer":                                p.srv.URL,
			"authorization_endpoint":                p.srv.URL + "/auth",
			"token_endpoint":                        p.srv.URL + "/token",
			"jwks_uri":                              p.srv.URL + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "k1", Algorithm: "RS256", Use: "sig"}}})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.failToken {
			http.Error(w, `{"error":"invalid_grant"}`, http.StatusBadRequest)
			return
		}
		out := map[string]any{"access_token": "at", "token_type": "Bearer", "expires_in": 3600}
		if !p.omitIDToken {
			signKey := p.key
			if p.signWith != nil {
				signKey = p.signWith
			}
			signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: signKey},
				(&jose.SignerOptions{}).WithType("JWT").WithHeader("kid", "k1"))
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			claims := map[string]any{
				"iss": p.srv.URL, "aud": "client-1",
				"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
			}
			for k, v := range p.claims {
				claims[k] = v
			}
			raw, err := jwt.Signed(signer).Claims(claims).Serialize()
			if err != nil {
				http.Error(w, err.Error(), 500)
				return
			}
			out["id_token"] = raw
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	p.srv = httptest.NewServer(mux)
	t.Cleanup(p.srv.Close)
	return p
}

func (p *fakeIDP) set(claims map[string]any) {
	p.mu.Lock()
	p.claims = claims
	p.mu.Unlock()
}

func (e *env) enableOIDC(p *fakeIDP, autoCreate bool) {
	e.t.Helper()
	o, err := auth.NewOIDC(context.Background(), auth.OIDCConfig{
		Enabled: true, ProviderURL: p.srv.URL, ClientID: "client-1", ClientSecret: "test-secret",
		ProviderName: "TestIDP", AutoCreate: autoCreate,
	}, e.srv.URL+"/")
	if err != nil {
		e.t.Fatal(err)
	}
	e.auth.SetOIDC(o)
}

// startOIDC begins a login and returns the state and nonce sent to the provider.
func (e *env) startOIDC(cl *http.Client, redirectTo string) (state, nonce string) {
	e.t.Helper()
	code, _, hdr := e.get(cl, "/auth/oidc/login?redirect-to="+url.QueryEscape(redirectTo))
	if code != 302 {
		e.t.Fatalf("oidc start returned %d", code)
	}
	loc, err := url.Parse(hdr.Get("Location"))
	if err != nil {
		e.t.Fatal(err)
	}
	if loc.Query().Get("redirect_uri") != e.srv.URL+"/auth/oidc/callback" {
		e.t.Fatalf("unexpected redirect_uri %q", loc.Query().Get("redirect_uri"))
	}
	return loc.Query().Get("state"), loc.Query().Get("nonce")
}

func (e *env) callback(cl *http.Client, state string) (int, string) {
	code, _, hdr := e.get(cl, "/auth/oidc/callback?code=abc&state="+url.QueryEscape(state))
	return code, hdr.Get("Location")
}


func TestOIDCDisabled(t *testing.T) {
	e := newEnv(t)
	if e.auth.OIDCEnabled() || e.auth.OIDCName() != "" {
		t.Fatal("oidc reported enabled")
	}
	if code, _, _ := e.get(e.cl, "/auth/oidc/login"); code != 404 {
		t.Fatalf("start: %d, want 404", code)
	}
	if code, _, _ := e.get(e.cl, "/auth/oidc/callback?state=x"); code != 404 {
		t.Fatalf("callback: %d, want 404", code)
	}
	if _, err := auth.NewOIDC(context.Background(), auth.OIDCConfig{}, "http://x"); err == nil {
		t.Fatal("expected an error for an empty oidc config")
	}
	if _, err := auth.NewOIDC(context.Background(), auth.OIDCConfig{ProviderURL: "http://127.0.0.1:1", ClientID: "a", ClientSecret: "b"}, "http://x"); err == nil {
		t.Fatal("expected a discovery error")
	}
}

func TestOIDCExistingUserByEmail(t *testing.T) {
	e := newEnv(t)
	p := newFakeIDP(t)
	e.enableOIDC(p, false)
	if !e.auth.OIDCEnabled() || e.auth.OIDCName() != "TestIDP" {
		t.Fatal("oidc not enabled")
	}
	u := e.user("sso@example.com", models.RoleCandidate)

	state, nonce := e.startOIDC(e.cl, "/exam-studio")
	p.set(map[string]any{"sub": "sub-1", "email": "SSO@example.com", "email_verified": true, "nonce": nonce})
	code, loc := e.callback(e.cl, state)
	if code != 302 || loc != "/exam-studio" {
		t.Fatalf("callback: %d %q", code, loc)
	}
	if _, body, _ := e.get(e.cl, "/me"); body != "sso@example.com" {
		t.Fatalf("not logged in after sso: %q", body)
	}
	got, _ := e.core.GetUser(u.ID)
	if got.OIDCSubject != "sub-1" || got.LastLogin == nil {
		t.Fatalf("subject not linked or login not recorded: %+v", got)
	}

	// Next time the subject alone identifies the user, even if the email changed upstream.
	cl := e.client()
	state, nonce = e.startOIDC(cl, "")
	p.set(map[string]any{"sub": "sub-1", "email": "renamed@example.com", "email_verified": true, "nonce": nonce})
	code, loc = e.callback(cl, state)
	if code != 302 || loc != "/dashboard" {
		t.Fatalf("second callback: %d %q", code, loc)
	}
	if _, body, _ := e.get(cl, "/me"); body != "sso@example.com" {
		t.Fatalf("subject login resolved to %q", body)
	}
}

func TestOIDCAutoCreate(t *testing.T) {
	e := newEnv(t)
	p := newFakeIDP(t)

	// Unknown user with auto-create off is refused.
	e.enableOIDC(p, false)
	state, nonce := e.startOIDC(e.cl, "")
	p.set(map[string]any{"sub": "new-1", "email": "new@example.com", "email_verified": true, "nonce": nonce})
	if code, _ := e.callback(e.cl, state); code != 403 {
		t.Fatalf("unknown user: %d, want 403", code)
	}
	if _, err := e.core.GetUserByEmail("new@example.com"); err == nil {
		t.Fatal("user was created with auto-create off")
	}

	// With auto-create on a candidate account appears.
	e.enableOIDC(p, true)
	cl := e.client()
	state, nonce = e.startOIDC(cl, "")
	p.set(map[string]any{"sub": "new-1", "email": "new@example.com", "name": "New Person", "nonce": nonce})
	if code, loc := e.callback(cl, state); code != 302 || loc != "/dashboard" {
		t.Fatalf("auto-create: %d %q", code, loc)
	}
	u, err := e.core.GetUserByEmail("new@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if !u.HasRole(models.RoleCandidate) || u.IsStaff() || u.FirstName != "New Person" || u.OIDCSubject != "new-1" {
		t.Fatalf("auto-created user is wrong: %+v", u)
	}

	// Auto-create respects the allowed email domains.
	if err := e.core.SaveSettings(models.Settings{AllowedEmailDomains: []string{"example.com"}}); err != nil {
		t.Fatal(err)
	}
	cl = e.client()
	state, nonce = e.startOIDC(cl, "")
	p.set(map[string]any{"sub": "out-1", "email": "x@outside.org", "email_verified": true, "nonce": nonce})
	if code, _ := e.callback(cl, state); code != 403 {
		t.Fatalf("disallowed domain: %d, want 403", code)
	}
}

func TestOIDCRejections(t *testing.T) {
	e := newEnv(t)
	p := newFakeIDP(t)
	e.enableOIDC(p, true)
	u := e.user("victim@example.com", models.RoleAdmin)

	attempt := func(name string, want int, mutate func(state, nonce string) string) {
		t.Helper()
		cl := e.client()
		state, nonce := e.startOIDC(cl, "")
		p.set(map[string]any{"sub": "s", "email": "victim@example.com", "email_verified": true, "nonce": nonce})
		sendState := mutate(state, nonce)
		code, _ := e.callback(cl, sendState)
		if code != want {
			t.Errorf("%s: got %d, want %d", name, code, want)
		}
		if _, body, _ := e.get(cl, "/me"); body != "guest" {
			t.Errorf("%s: user ended up logged in as %q", name, body)
		}
	}

	attempt("wrong state (csrf)", 400, func(state, nonce string) string { return "attacker-state" })
	attempt("empty state", 400, func(state, nonce string) string { return "" })
	attempt("wrong nonce (replayed token)", 400, func(state, nonce string) string {
		p.set(map[string]any{"sub": "s", "email": "victim@example.com", "email_verified": true, "nonce": "other"})
		return state
	})
	attempt("unverified email cannot take over an account", 403, func(state, nonce string) string {
		p.set(map[string]any{"sub": "evil", "email": "victim@example.com", "email_verified": false, "nonce": nonce})
		return state
	})
	attempt("no email", 403, func(state, nonce string) string {
		p.set(map[string]any{"sub": "evil", "nonce": nonce})
		return state
	})
	attempt("wrong audience", 400, func(state, nonce string) string {
		p.set(map[string]any{"sub": "s", "aud": "someone-else", "email": "victim@example.com", "nonce": nonce})
		return state
	})
	attempt("expired token", 400, func(state, nonce string) string {
		p.set(map[string]any{"sub": "s", "exp": time.Now().Add(-time.Hour).Unix(), "email": "victim@example.com", "nonce": nonce})
		return state
	})
	attempt("token signed by an unknown key", 400, func(state, nonce string) string {
		k, _ := rsa.GenerateKey(rand.Reader, 2048)
		p.mu.Lock()
		p.signWith = k
		p.mu.Unlock()
		return state
	})
	p.mu.Lock()
	p.signWith = nil
	p.mu.Unlock()

	attempt("token endpoint failure", 400, func(state, nonce string) string {
		p.mu.Lock()
		p.failToken = true
		p.mu.Unlock()
		return state
	})
	p.mu.Lock()
	p.failToken = false
	p.omitIDToken = true
	p.mu.Unlock()
	attempt("missing id_token", 400, func(state, nonce string) string { return state })
	p.mu.Lock()
	p.omitIDToken = false
	p.mu.Unlock()

	// A callback with no pre-login session at all.
	if code, _ := e.callback(e.client(), "whatever"); code != 400 {
		t.Errorf("callback without a session: %d, want 400", code)
	}
	// The provider reporting an error.
	cl := e.client()
	state, _ := e.startOIDC(cl, "")
	if code, _, _ := e.get(cl, "/auth/oidc/callback?error=access_denied&state="+url.QueryEscape(state)); code != 400 {
		t.Errorf("provider error: %d, want 400", code)
	}

	// The account is already linked to a different identity.
	if err := e.core.LinkOIDCSubject(u.ID, "original-sub"); err != nil {
		t.Fatal(err)
	}
	attempt("email linked to another subject", 403, func(state, nonce string) string {
		p.set(map[string]any{"sub": "different-sub", "email": "victim@example.com", "email_verified": true, "nonce": nonce})
		return state
	})

	// Disabled accounts cannot sign in by subject or by email.
	second := e.user("off@example.com")
	if err := e.core.LinkOIDCSubject(second.ID, "off-sub"); err != nil {
		t.Fatal(err)
	}
	if err := e.core.SetUserEnabled(second.ID, false); err != nil {
		t.Fatal(err)
	}
	attempt("disabled account by subject", 403, func(state, nonce string) string {
		p.set(map[string]any{"sub": "off-sub", "email": "off@example.com", "email_verified": true, "nonce": nonce})
		return state
	})
	third := e.user("off2@example.com")
	if err := e.core.SetUserEnabled(third.ID, false); err != nil {
		t.Fatal(err)
	}
	attempt("disabled account by email", 403, func(state, nonce string) string {
		p.set(map[string]any{"sub": "off2-sub", "email": "off2@example.com", "email_verified": true, "nonce": nonce})
		return state
	})
}

func TestOIDCOpenRedirectIsBlocked(t *testing.T) {
	e := newEnv(t)
	p := newFakeIDP(t)
	e.enableOIDC(p, true)
	e.user("r@example.com")

	state, nonce := e.startOIDC(e.cl, "//evil.example/phish")
	p.set(map[string]any{"sub": "r1", "email": "r@example.com", "email_verified": true, "nonce": nonce})
	code, loc := e.callback(e.cl, state)
	if code != 302 || loc != "/dashboard" {
		t.Fatalf("open redirect not blocked: %d %q", code, loc)
	}
}
