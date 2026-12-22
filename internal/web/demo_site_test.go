package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/demo"
	"github.com/lebmatter/invigil/internal/web"
	"github.com/lebmatter/invigil/models"
)

func TestDemoSite(t *testing.T) {
	demoConfig = web.DemoConfig{Enabled: true, Until: time.Date(2026, 1, 16, 9, 30, 0, 0, time.UTC)}
	t.Cleanup(func() { demoConfig = web.DemoConfig{} })
	e := newEnv(t)
	past := &demo.Clock{}
	if err := demo.Seed(core.New(tdb.DB, tdb.Queries, core.Opt{RootURL: "http://invigil.test", Now: past.Now}), past, clock.Now()); err != nil {
		t.Fatal(err)
	}

	b := e.browser()
	r := b.get("/login")
	wantPage(t, "login", r, "Try Invigil", `data-demo-role="candidate"`, `data-demo-role="admin"`, "It resets in 23h")
	wantNot(t, "login", r, `id="loginForm"`)
	if r.hdr.Get("X-Robots-Tag") == "" {
		t.Error("a demo page may be indexed")
	}

	enter := func(as string) {
		t.Helper()
		if r := b.post("/api/auth/demo_login", map[string]string{"as": as}); r.code != 200 {
			t.Fatalf("%s: %d %s", as, r.code, r.body)
		}
	}
	enter("candidate")
	wantPage(t, "candidate", b.get("/my-exams"), "World Capitals Quiz", "guest-", `class="demo-chip"`)
	wantPage(t, "exam", b.get("/exam"), `"no_recording":true`)
	// Signed in, the login page still offers the other roles.
	wantPage(t, "switching", b.get("/login"), `data-demo-role="examiner"`)
	// A visitor who was asked to log in goes back to where they were.
	r = b.post("/api/auth/demo_login", map[string]string{"as": "candidate", "next": "/open-exams"})
	if r.code != 200 || !strings.Contains(r.body, `"redirect":"/open-exams"`) {
		t.Fatalf("next: %d %s", r.code, r.body)
	}
	r = b.post("/api/auth/demo_login", map[string]string{"as": "candidate", "next": "https://evil.test/"})
	if r.code != 200 || strings.Contains(r.body, "evil") {
		t.Fatalf("next to another site: %d %s", r.code, r.body)
	}
	enter("examiner")
	wantPage(t, "evaluate", b.get("/evaluate"), "World Capitals")
	enter("manager")
	if r := b.get("/studio/exams"); r.code != 200 {
		t.Fatalf("manager's studio: %d", r.code)
	}
	enter("admin")
	if r := b.get("/admin/users"); r.code != 200 {
		t.Fatalf("admin's users: %d", r.code)
	}
	if r := b.post("/api/auth/demo_login", map[string]string{"as": "root"}); r.code != 400 {
		t.Fatalf("unknown role: %d", r.code)
	}

	// The locked calls are refused even to the admin, and each is a call
	// that exists, so a renamed one cannot slip out of the list.
	routes := map[string]bool{}
	for _, x := range e.app.Echo().Routes() {
		routes[x.Method+" "+x.Path] = true
	}
	for path := range web.DemoLocked() {
		if !routes["POST "+path] {
			t.Errorf("%s is locked but not a route", path)
		}
		if r := b.post(path, map[string]string{}); r.code != 403 || !strings.Contains(r.body, "demo site") {
			t.Errorf("%s: %d %s", path, r.code, r.body)
		}
	}
	// The rest works.
	if r := b.post("/api/admin/get_users", map[string]string{}); r.code != 200 {
		t.Errorf("get_users: %d", r.code)
	}
}

func TestNoDemoSite(t *testing.T) {
	e := newEnv(t)
	e.user("admin@example.com", pw, models.RoleAdmin)
	b := e.browser()
	r := b.get("/login")
	wantPage(t, "login", r, `id="loginForm"`)
	wantNot(t, "login", r, "data-demo-role", "demo-chip")
	if r := b.post("/api/auth/demo_login", map[string]string{"as": "admin"}); r.code != 404 && r.code != 405 {
		t.Fatalf("one-click login on an ordinary site: %d %s", r.code, r.body)
	}
}
