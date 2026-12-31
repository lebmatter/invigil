package web_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func (b *browser) ad(fn string, body any) resp { return b.post("/api/admin/"+fn, body) }

type adminEnv struct {
	*studioEnv
	admin *browser
	root  *models.User
}

func newAdminEnv(t *testing.T) *adminEnv {
	t.Helper()
	s := newStudioEnv(t)
	root := s.user("root@example.com", pw, models.RoleAdmin)
	return &adminEnv{studioEnv: s, admin: s.adm(), root: root}
}

// Calls of the admin API; all of them are for admins only.
var adminCalls = []string{"get_certificate", "get_exams", "get_exam_options", "get_categories", "get_category", "save_category", "get_questions", "get_question", "move_question", "create_question", "get_users", "get_user", "create_user", "update_user", "set_user_enabled", "set_user_roles",
	"send_password_link", "import_users", "get_user_import", "get_settings", "test_storage", "get_storage_report", "save_settings", "get_email_templates", "save_email_template",
	"get_demo_exams", "import_demo_exam", "get_demo_quizzes", "import_demo_quiz", "get_outbox", "get_outbox_message",
	"get_partners", "save_partner", "delete_partner", "get_partner_users", "add_partner_user", "remove_partner_user",
	"get_teams", "save_team", "delete_team", "get_team_managers", "add_team_manager", "remove_team_manager",
	"get_team_grants", "get_team_grant", "set_team_grant", "create_team_token", "get_tokens", "revoke_token",
	"archive", "delete", "delete_impact", "bulk_archive", "bulk_delete", "bulk_delete_impact"}

func TestAdminAccess(t *testing.T) {
	e := newAdminEnv(t)

	if r := e.guest.get("/admin"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	// Managers work in the studio; the admin page is not theirs.
	for name, b := range map[string]*browser{"candidate": e.cand, "partner": e.acme, "manager": e.mgr} {
		for _, path := range []string{"/admin", "/admin/users", "/admin/schedules", "/admin/schedules/x"} {
			if r := b.get(path); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
				t.Errorf("%s opens %s: %d", name, path, r.code)
			}
		}
		for _, fn := range adminCalls {
			if r := b.ad(fn, map[string]any{}); r.code != 403 {
				t.Errorf("%s calls admin.%s: %d", name, fn, r.code)
			}
		}
	}
	if r := e.guest.ad("get_users", map[string]any{}); r.code != 401 {
		t.Errorf("guest calls admin.get_users: %d", r.code)
	}

	r := e.admin.get("/admin/users")
	wantPage(t, "admin", r, "Partners", "Email templates", "adminUserModal", "Site settings", `"candidate"`, `"evaluator"`,
		"/static/js/admin.js", "/static/css/console.css", `data-app="admin"`, `href="/admin/settings"`, `href="/studio"`)
	wantNot(t, "admin", r, "bootstrap", "data-bs-")
	if !regexp.MustCompile(`tab:\s*"users"`).MatchString(r.body) {
		t.Errorf("admin page data: tab is wrong")
	}
	if r.hdr.Get("Cache-Control") != "no-store" {
		t.Errorf("admin page is cacheable")
	}
	wantPage(t, "first section", e.admin.get("/admin"), `tab: "schedules"`)
	// The overview is part of the dashboard now.
	if r := e.admin.get("/admin/overview"); r.code != 302 || r.hdr.Get("Location") != "/studio" {
		t.Errorf("/admin/overview: %d %q", r.code, r.hdr.Get("Location"))
	}
	if r := e.admin.ad("get_overview", map[string]any{}); r.code != 404 {
		t.Errorf("admin.get_overview is still there: %d", r.code)
	}

	// Schedules and submissions can be opened on one item; nothing else can.
	r = e.admin.get("/admin/schedules/Batch%20A")
	if !regexp.MustCompile(`tab:\s*"schedules"`).MatchString(r.body) || !regexp.MustCompile(`item:\s*"Batch A"`).MatchString(r.body) {
		t.Errorf("a schedule's address does not open it: %d", r.code)
	}
	// Names with a comma or a percent sign, however the address escapes them.
	for path, want := range map[string]string{
		"/admin/schedules/World%20Capitals%2C%20open%20now": "World Capitals, open now",
		"/admin/schedules/World%20Capitals,%20open%20now":   "World Capitals, open now",
		"/admin/schedules/100%25%20done%2C%20yes":           "100% done, yes",
		"/admin/schedules/100%25%20done":                    "100% done",
	} {
		r := e.admin.get(path)
		if !strings.Contains(r.body, `item: "`+want+`"`) {
			t.Errorf("%s does not open %q: %d", path, want, r.code)
		}
	}
	wantPage(t, "an exam's tab", e.admin.get("/admin/exams/new/questions"), `item: "new"`, `view: "questions"`)
	wantPage(t, "a team's tab", e.admin.get("/admin/teams/Ops%20team/tokens"), `item: "Ops team"`, `view: "tokens"`)
	wantPage(t, "a user's tab", e.admin.get("/admin/users/7/submissions"), `item: "7"`, `view: "submissions"`)
	wantPage(t, "a partner's tab", e.admin.get("/admin/partners/Acme/members"), `item: "Acme"`, `view: "members"`)
	wantPage(t, "a certificate's tab", e.admin.get("/admin/certificates/CERT-ABC/verifications"), `item: "CERT-ABC"`, `view: "verifications"`, `id="certificate-page"`)
	wantPage(t, "a payment's page", e.admin.get("/admin/payments/7"), `item: "7"`, `id="payment-page"`)
	wantPage(t, "a certificate template's exams", e.admin.get("/admin/certificate-templates/Default%20Certificate/exams"), `item: "Default Certificate"`, `view: "exams"`, `id="cert-template-page"`)
	wantPage(t, "an email's page", e.admin.get("/admin/email/invite"), `item: "invite"`, `id="email-page"`)
	wantPage(t, "a team's access", e.admin.get("/admin/teams/Ops%20team/access"), `item: "Ops team"`, `view: "access"`)
	for _, path := range []string{"/admin/nope", "/admin/audit/7", "/admin/settings/app/x"} {
		if r := e.admin.get(path); r.code != 302 || r.hdr.Get("Location") != "/admin" {
			t.Errorf("%s: %d", path, r.code)
		}
	}

	// A record's tab has an address of its own; an unknown one is the first.
	r = e.admin.get("/admin/submissions/SUB-1/recordings")
	if !strings.Contains(r.body, `item: "SUB-1"`) || !strings.Contains(r.body, `view: "recordings"`) {
		t.Errorf("a submission's tab does not open it: %d", r.code)
	}
	wantPage(t, "schedule's actions", e.admin.get("/admin/schedules/Batch%20A/actions"), `item: "Batch A"`, `view: "actions"`)
	for path, to := range map[string]string{
		"/admin/submissions/SUB-1/nope":     "/admin/submissions/SUB-1",
		"/admin/schedules/Batch%20A/nope":   "/admin/schedules/Batch%20A",
		"/admin/schedules/a%2Fb/recordings": "/admin/schedules/a%2Fb",
		"/admin/payments/7/refunds":         "/admin/payments/7",
		// Tabs folded into Details (or, for an email, its one view).
		"/admin/exams/E1/payment":     "/admin/exams/E1",
		"/admin/exams/E1/proctoring":  "/admin/exams/E1",
		"/admin/users/7/roles":        "/admin/users/7",
		"/admin/teams/Ops/sharing":    "/admin/teams/Ops",
		"/admin/teams/Ops/mcp":        "/admin/teams/Ops",
		"/admin/email/invite/preview": "/admin/email/invite",
	} {
		if r := e.admin.get(path); r.code != 302 || r.hdr.Get("Location") != to {
			t.Errorf("%s: %d %q, want %q", path, r.code, r.hdr.Get("Location"), to)
		}
	}
}

func TestAdminUsers(t *testing.T) {
	e := newAdminEnv(t)

	list := obj(t, must(t, e.admin.ad("get_users", map[string]any{})))
	if list["total"] != float64(5) || len(arr(t, list["users"])) != 5 || list["page"] != float64(1) {
		t.Fatalf("users: %v", list)
	}
	if strings.Contains(e.admin.ad("get_users", map[string]any{}).body, "password") {
		t.Fatal("user list carries password fields")
	}
	list = obj(t, must(t, e.admin.ad("get_users", map[string]any{"search": "mgr", "role": "manager"})))
	if list["total"] != float64(1) {
		t.Fatalf("search: %v", list)
	}
	if r := e.admin.ad("get_users", map[string]any{"role": "wizard"}); r.code != 400 {
		t.Fatalf("unknown role filter: %d", r.code)
	}

	// Create: the invite mail goes out, the account has no password yet.
	u := obj(t, must(t, e.admin.ad("create_user", map[string]any{
		"email": "New.Proctor@Example.com", "first_name": "New", "last_name": "Proctor", "roles": []string{"proctor", "evaluator"},
	})))
	id := u["id"]
	if u["email"] != "new.proctor@example.com" || u["full_name"] != "New Proctor" || len(arr(t, u["roles"])) != 2 {
		t.Fatalf("created: %v", u)
	}
	var mails int
	if err := tdb.Get(&mails, `SELECT COUNT(*) FROM outbox WHERE recipient = 'new.proctor@example.com'`); err != nil || mails != 1 {
		t.Fatalf("invite mails: %d %v", mails, err)
	}
	must(t, e.admin.ad("create_user", map[string]any{"email": "quiet@example.com", "send_invite": 0}))
	if err := tdb.Get(&mails, `SELECT COUNT(*) FROM outbox WHERE recipient = 'quiet@example.com'`); err != nil || mails != 0 {
		t.Fatalf("mail sent without an invite: %d %v", mails, err)
	}
	for name, body := range map[string]map[string]any{
		"duplicate":    {"email": "new.proctor@example.com"},
		"bad email":    {"email": "not-an-address"},
		"unknown role": {"email": "x@example.com", "roles": []string{"wizard"}},
	} {
		if r := e.admin.ad("create_user", body); r.code != 400 && r.code != 409 {
			t.Errorf("create with %s: %d %s", name, r.code, r.body)
		}
	}

	// One user, for their page: roles included, no password.
	one := e.admin.ad("get_user", map[string]any{"user": id})
	if u1 := obj(t, must(t, one)); u1["email"] != "new.proctor@example.com" || len(arr(t, u1["roles"])) != 2 {
		t.Fatalf("get_user: %v", u1)
	}
	if strings.Contains(one.body, "password") {
		t.Fatal("get_user carries password fields")
	}
	if r := e.admin.ad("get_user", map[string]any{"user": 999999}); r.code != 404 {
		t.Fatalf("get_user of no one: %d", r.code)
	}

	// Edit names and roles.
	u = obj(t, must(t, e.admin.ad("update_user", map[string]any{"user": id, "first_name": "Renamed", "last_name": "Person"})))
	if u["full_name"] != "Renamed Person" {
		t.Fatalf("renamed: %v", u)
	}
	u = obj(t, must(t, e.admin.ad("set_user_roles", map[string]any{"user": id, "roles": []string{"manager"}})))
	if rs := arr(t, u["roles"]); len(rs) != 1 || rs[0] != "manager" {
		t.Fatalf("roles: %v", u)
	}
	if r := e.admin.ad("set_user_roles", map[string]any{"user": id, "roles": []string{"wizard"}}); r.code != 400 {
		t.Fatalf("unknown role: %d", r.code)
	}
	for _, fn := range []string{"update_user", "set_user_roles", "set_user_enabled", "send_password_link"} {
		if r := e.admin.ad(fn, map[string]any{"user": 999999, "roles": []string{}}); r.code != 404 {
			t.Errorf("%s on an unknown user: %d", fn, r.code)
		}
		if r := e.admin.ad(fn, map[string]any{"roles": []string{}}); r.code != 400 {
			t.Errorf("%s without a user: %d", fn, r.code)
		}
	}

	// Disabling locks the account out; a disabled account gets no link.
	proctor := e.env.browser()
	must(t, e.admin.ad("send_password_link", map[string]any{"user": id}))
	if err := tdb.Get(&mails, `SELECT COUNT(*) FROM outbox WHERE recipient = 'new.proctor@example.com'`); err != nil || mails != 2 {
		t.Fatalf("password link mails: %d %v", mails, err)
	}
	must(t, e.admin.ad("set_user_enabled", map[string]any{"user": id, "enabled": 0}))
	if r := e.admin.ad("send_password_link", map[string]any{"user": id}); r.code != 400 {
		t.Fatalf("link for a disabled account: %d", r.code)
	}
	must(t, e.admin.ad("set_user_enabled", map[string]any{"user": id, "enabled": 1}))
	_ = proctor

	mgr, err := e.core.GetUserByEmail("mgr@example.com")
	if err != nil {
		t.Fatal(err)
	}
	must(t, e.admin.ad("set_user_enabled", map[string]any{"user": mgr.ID, "enabled": 0}))
	if r := e.mgr.get("/admin"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("a disabled manager still gets in: %d %s", r.code, r.hdr.Get("Location"))
	}

	// An admin cannot lock themselves out, and the last admin stays one.
	if r := e.admin.ad("set_user_enabled", map[string]any{"user": e.root.ID, "enabled": 0}); r.code != 400 {
		t.Fatalf("self-disable: %d", r.code)
	}
	if r := e.admin.ad("set_user_roles", map[string]any{"user": e.root.ID, "roles": []string{"manager"}}); r.code != 400 {
		t.Fatalf("dropping own admin role: %d", r.code)
	}
	must(t, e.admin.ad("set_user_roles", map[string]any{"user": e.root.ID, "roles": []string{"admin", "manager"}}))
	second := e.user("second@example.com", pw, models.RoleAdmin)
	other := e.login("second@example.com", pw)
	must(t, other.ad("set_user_roles", map[string]any{"user": e.root.ID, "roles": []string{"manager"}}))
	if r := e.admin.ad("get_users", map[string]any{}); r.code != 403 {
		t.Fatalf("a demoted admin still lists users: %d", r.code)
	}
	// second is now the only admin: nobody can remove or disable that.
	third := e.user("third@example.com", pw, models.RoleAdmin)
	must(t, other.ad("set_user_roles", map[string]any{"user": third.ID, "roles": []string{}}))
	if err := e.core.SetUserRoles(second.ID, []string{}); err == nil {
		t.Fatal("the last admin lost the role")
	}
}

func TestAdminPartners(t *testing.T) {
	e := newAdminEnv(t)

	if n := len(arr(t, must(t, e.admin.ad("get_partners", map[string]any{})))); n != 2 {
		t.Fatalf("partners: %d", n)
	}
	p := obj(t, must(t, e.admin.ad("save_partner", map[string]any{"partner_name": "Gamma", "description": "Third", "is_active": 1})))
	if p["name"] != "Gamma" || p["is_active"] != true {
		t.Fatalf("created: %v", p)
	}
	p = obj(t, must(t, e.admin.ad("save_partner", map[string]any{"name": "Gamma", "partner_name": "Gamma", "description": "Edited", "is_active": 0})))
	if p["description"] != "Edited" || p["is_active"] != false {
		t.Fatalf("updated: %v", p)
	}
	for name, body := range map[string]map[string]any{
		"no name":       {"partner_name": " "},
		"duplicate":     {"partner_name": "Acme"},
		"remote logo":   {"partner_name": "Delta", "logo": "https://example.com/x.png"},
		"script logo":   {"partner_name": "Delta", "logo": "javascript:alert(1)"},
		"unknown saved": {"name": "Nope", "partner_name": "Nope"},
	} {
		if r := e.admin.ad("save_partner", body); r.code < 400 || r.code >= 500 {
			t.Errorf("save_partner with %s: %d %s", name, r.code, r.body)
		}
	}

	// Members: adding grants the partner role, removing takes it away.
	e.user("joiner@example.com", pw)
	m := obj(t, must(t, e.admin.ad("add_partner_user", map[string]any{"partner": "Gamma", "email": "joiner@example.com"})))
	joiner := e.login("joiner@example.com", pw)
	if r := joiner.get("/studio"); r.code != 200 {
		t.Fatalf("a new member cannot open the studio: %d", r.code)
	}
	members := arr(t, must(t, e.admin.ad("get_partner_users", map[string]any{"partner": "Gamma"})))
	if len(members) != 1 || members[0].(map[string]any)["name"] != "joiner@example.com" {
		t.Fatalf("members: %v", members)
	}
	if r := e.admin.ad("add_partner_user", map[string]any{"partner": "Acme", "email": "joiner@example.com"}); r.code != 409 && r.code != 400 {
		t.Fatalf("a user in two partners: %d", r.code)
	}
	if r := e.admin.ad("add_partner_user", map[string]any{"partner": "Gamma", "email": "ghost@example.com"}); r.code != 404 {
		t.Fatalf("unknown member: %d", r.code)
	}
	if r := e.admin.ad("get_partner_users", map[string]any{"partner": "Nope"}); r.code != 404 {
		t.Fatalf("unknown partner: %d", r.code)
	}
	must(t, e.admin.ad("remove_partner_user", map[string]any{"partner": "Gamma", "user": m["id"]}))
	if r := joiner.get("/studio"); r.code == 200 {
		t.Fatalf("a removed member still opens the studio: %d", r.code)
	}

	must(t, e.admin.ad("delete_partner", map[string]any{"partner": "Gamma"}))
	if r := e.admin.ad("delete_partner", map[string]any{"partner": "Gamma"}); r.code != 404 {
		t.Fatalf("deleting twice: %d", r.code)
	}
}

func TestAdminSettingsAndEmail(t *testing.T) {
	e := newAdminEnv(t)

	got := obj(t, must(t, e.admin.ad("get_settings", map[string]any{})))
	conf := obj(t, got["configured"])
	if conf["ai"] != true || conf["smtp"] != false {
		t.Fatalf("configured: %v", conf)
	}
	// The stored key is never sent back; only status flags are.
	if strings.Contains(e.admin.ad("get_settings", map[string]any{}).body, "test-key") {
		t.Fatal("settings response contains the AI key")
	}
	gotSettings := obj(t, got["settings"])
	if ai := obj(t, gotSettings["ai"]); ai["api_key"] != "" || obj(t, got["secrets"])["ai"] == nil {
		t.Fatalf("AI settings leaked a key or lost its status: %v", got)
	}

	resp := obj(t, must(t, e.admin.ad("save_settings", map[string]any{
		"allowed_email_domains": "Example.com, example.org", "x_share_text": " I passed {exam_name} ", "default_text_model": "some/model",
	})))
	s := obj(t, resp["settings"])
	if d := arr(t, s["allowed_email_domains"]); len(d) != 2 || d[0] != "example.com" || s["x_share_text"] != "I passed {exam_name}" {
		t.Fatalf("saved: %v", s)
	}
	// Nested integration settings are saved, validated and masked on return.
	email := map[string]any{
		"adapter": "smtp",
		"smtp": map[string]any{"host": "smtp.example.com", "port": 587, "username": "mailer", "password": "smtp-secret",
			"from": "Invigil <noreply@example.com>", "tls": "starttls"},
		"gmail": map[string]any{}, "microsoft": map[string]any{},
	}
	aiSec := map[string]any{"provider": "openai", "api_key": "sk-test-secret", "base_url": ""}
	paySec := map[string]any{"key_id": "rzp_test_123", "key_secret": "rzp-secret"}
	storageSec := map[string]any{"bucket": "invigil-test", "region": "garage", "endpoint": "http://garage:3900",
		"public_endpoint": "https://media.example.com", "access_key": "ak", "secret_key": "storage-secret",
		"admin_endpoint": "http://garage:3903", "admin_token": "garage-admin-secret"}
	resp = obj(t, must(t, e.admin.ad("save_settings", map[string]any{
		"allowed_email_domains": "example.com, example.org", "linkedin_share_text": "", "x_share_text": "", "default_text_model": "", "default_image_model": "",
		"email": email, "ai": aiSec, "payments": paySec, "storage": storageSec, "recording_retention_days": 90,
		"oidc": map[string]any{"enabled": false, "provider_url": "", "client_id": "", "client_secret": "", "provider_name": "SSO", "auto_create": false},
	})))
	if c := obj(t, resp["configured"]); c["smtp"] != true || c["storage"] != true || c["ai"] != true || c["payments"] != true || c["oidc"] != false {
		t.Fatalf("configured after save: %v", c)
	}
	body := e.admin.ad("get_settings", map[string]any{}).body
	for _, secret := range []string{"smtp-secret", "sk-test-secret", "rzp-secret", "storage-secret", "garage-admin-secret"} {
		if strings.Contains(body, secret) {
			t.Errorf("settings response leaked %q", secret)
		}
	}
	// Blank masked fields keep the saved secrets instead of clearing them.
	email["smtp"] = map[string]any{"host": "smtp.example.com", "port": 587, "username": "mailer", "password": "",
		"from": "Invigil <noreply@example.com>", "tls": "starttls"}
	must(t, e.admin.ad("save_settings", map[string]any{
		"allowed_email_domains": "example.com, example.org", "linkedin_share_text": "", "x_share_text": "", "default_text_model": "", "default_image_model": "",
		"email": email,
	}))
	stored, err := e.core.GetSettings()
	if err != nil || stored.Email == nil || stored.Email.SMTP.Password != "smtp-secret" {
		t.Fatalf("blank password cleared the saved one: %+v %v", stored.Email, err)
	}
	// The retention was kept, and saving without it leaves it alone.
	if stored.RecordingRetentionDays != 90 {
		t.Fatalf("retention = %d, want 90", stored.RecordingRetentionDays)
	}
	// Blank storage secrets keep the saved ones too; the admin token only
	// for the same admin API.
	blank := map[string]any{}
	for k, v := range storageSec {
		blank[k] = v
	}
	blank["access_key"], blank["secret_key"], blank["admin_token"] = "", "", ""
	must(t, e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "example.com, example.org", "storage": blank}))
	if stored, _ := e.core.GetSettings(); stored.Storage.SecretKey != "storage-secret" || stored.Storage.AdminToken != "garage-admin-secret" {
		t.Fatalf("blank storage secrets cleared the saved ones: %+v", stored.Storage)
	}
	blank["admin_endpoint"] = "http://10.0.0.9:3903"
	if r := e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "example.com, example.org", "storage": blank}); r.code != 400 {
		t.Fatalf("a saved admin token was reused for another admin API: %d %s", r.code, r.body)
	}
	// Invalid integration settings are refused.
	for name, body := range map[string]map[string]any{
		"smtp tls":                          {"allowed_email_domains": "", "email": map[string]any{"adapter": "smtp", "smtp": map[string]any{"host": "h", "port": 587, "from": "a@b.c", "tls": "bogus"}}},
		"storage keys":                      {"allowed_email_domains": "", "storage": map[string]any{"bucket": "b", "endpoint": "http://127.0.0.1:3900"}},
		"storage over http to the internet": {"allowed_email_domains": "", "storage": map[string]any{"bucket": "b", "endpoint": "http://s3.example.com", "access_key": "a", "secret_key": "b"}},
		"retention zero":                    {"allowed_email_domains": "", "recording_retention_days": 0},
		"retention too long":                {"allowed_email_domains": "", "recording_retention_days": 3651},
		"retention not a number":            {"allowed_email_domains": "", "recording_retention_days": "a year"},
		"outbox retention zero":             {"allowed_email_domains": "", "outbox_retention_days": 0},
		"mail rate too slow":                {"allowed_email_domains": "", "email": map[string]any{"adapter": "smtp", "rate_per_minute": 5}},
		"mail rate too fast":                {"allowed_email_domains": "", "email": map[string]any{"adapter": "smtp", "rate_per_minute": 6001}},
		"outbox retention too long":         {"allowed_email_domains": "", "outbox_retention_days": 3651},
		"oidc fields":                       {"allowed_email_domains": "", "oidc": map[string]any{"enabled": true}},
		"ai url":                            {"allowed_email_domains": "", "ai": map[string]any{"provider": "custom", "base_url": "http://insecure.example"}},
		"payments":                          {"allowed_email_domains": "", "payments": map[string]any{"key_id": "only-one"}},
	} {
		if r := e.admin.ad("save_settings", body); r.code != 400 {
			t.Errorf("save_settings with %s: %d %s", name, r.code, r.body)
		}
	}
	// The domain rule now applies to new accounts.
	if r := e.admin.ad("create_user", map[string]any{"email": "x@elsewhere.net", "send_invite": 0}); r.code != 400 {
		t.Fatalf("account outside the allowed domains: %d", r.code)
	}
	for name, body := range map[string]map[string]any{
		"bad domain": {"allowed_email_domains": "a@b.com"},
		"long text":  {"x_share_text": strings.Repeat("x", 1001)},
	} {
		if r := e.admin.ad("save_settings", body); r.code != 400 {
			t.Errorf("save_settings with %s: %d", name, r.code)
		}
	}

	tpls := arr(t, must(t, e.admin.ad("get_email_templates", map[string]any{})))
	if len(tpls) < 2 {
		t.Fatalf("templates: %v", tpls)
	}
	saved := obj(t, must(t, e.admin.ad("save_email_template", map[string]any{
		"id": "reset-password", "subject": "Reset for {{ .SiteName }}", "body": "<p>Hello {{ .Name }}: {{ .Link }}</p>",
	})))
	if saved["subject"] != "Reset for {{ .SiteName }}" {
		t.Fatalf("saved template: %v", saved)
	}
	subject, html, err := e.core.RenderEmail("reset-password", map[string]any{"SiteName": "Invigil", "Name": "<b>Ann</b>", "Link": "http://x"})
	if err != nil || subject != "Reset for Invigil" || !strings.Contains(html, "&lt;b&gt;Ann") {
		t.Fatalf("rendered: %q %q %v", subject, html, err)
	}
	for name, body := range map[string]map[string]any{
		"unknown id":   {"id": "made-up", "subject": "s", "body": "b"},
		"empty body":   {"id": "reset-password", "subject": "s", "body": ""},
		"broken body":  {"id": "reset-password", "subject": "s", "body": "{{ .Name"},
		"long subject": {"id": "reset-password", "subject": strings.Repeat("s", 301), "body": "b"},
	} {
		if r := e.admin.ad("save_email_template", body); r.code != 400 && r.code != 404 {
			t.Errorf("save_email_template with %s: %d", name, r.code)
		}
	}
}

func TestAdminImportUsers(t *testing.T) {
	e := newAdminEnv(t)
	before := obj(t, must(t, e.admin.ad("get_users", map[string]any{})))["total"].(float64)

	for name, text := range map[string]string{
		"empty":     "",
		"no rows":   "email,first_name\n",
		"no email":  "name,first_name\nA,B\n",
		"bad quote": "email\n\"open@example.com\n",
		"too many":  "email\n" + strings.Repeat("x@example.com\n", core.MaxImportUsers+1),
	} {
		if r := e.admin.ad("import_users", map[string]any{"csv": text}); r.code != 400 {
			t.Errorf("%s: %d %s", name, r.code, r.body)
		}
	}

	text := "\ufeffEmail, First_Name ,last_name,roles\n" +
		"Asha@Example.com,Asha,Rao,proctor evaluator\n" +
		"plain@example.com\n" +
		"\n" +
		"mgr@example.com,Someone,Else,admin\n" +
		"not-an-address,X,Y,\n" +
		"wiz@example.com,W,Z,wizard\n"
	// No import yet: there is nothing to show, which is not an error.
	if r := must(t, e.admin.ad("get_user_import", map[string]any{})); r != nil {
		t.Fatalf("latest import before any: %v", r)
	}
	if r := e.admin.ad("get_user_import", map[string]any{"id": 12345}); r.code != 404 {
		t.Fatalf("unknown import: %d", r.code)
	}

	// The call only queues the import; the worker creates the users.
	r := obj(t, must(t, e.admin.ad("import_users", map[string]any{"csv": text})))
	if r["status"] != "Pending" || r["total"] != float64(5) || r["processed"] != float64(0) {
		t.Fatalf("queued import: %v", r)
	}
	if _, has := r["csv"]; has {
		t.Fatal("the answer carries the uploaded file")
	}
	if got := obj(t, must(t, e.admin.ad("get_users", map[string]any{})))["total"]; got != before {
		t.Fatalf("users were created inside the request: %v", got)
	}
	runImport := func() {
		t.Helper()
		if ran, err := e.core.RunNextUserImport(context.Background(), t.Logf); !ran || err != nil {
			t.Fatalf("running the import: %v %v", ran, err)
		}
	}
	runImport()
	r = obj(t, must(t, e.admin.ad("get_user_import", map[string]any{"id": r["id"]})))
	failed := arr(t, r["failures"])
	if r["status"] != "Done" || r["created"] != float64(2) || r["existing"] != float64(1) || r["failed"] != float64(2) || len(failed) != 2 {
		t.Fatalf("import: %v", r)
	}
	if f := obj(t, failed[0]); f["line"] != float64(6) || f["email"] != "not-an-address" || f["error"] == "" {
		t.Fatalf("first failure: %v", f)
	}
	if obj(t, failed[1])["line"] != float64(7) {
		t.Fatalf("second failure: %v", failed[1])
	}
	// Without an id the latest import is reported.
	if latest := obj(t, must(t, e.admin.ad("get_user_import", map[string]any{}))); latest["id"] != r["id"] {
		t.Fatalf("latest import: %v", latest)
	}
	if got := obj(t, must(t, e.admin.ad("get_users", map[string]any{})))["total"]; got != before+2 {
		t.Fatalf("users after import: %v, before %v", got, before)
	}
	u, err := e.core.GetUserByEmail("asha@example.com")
	if err != nil || u.FullName != "Asha Rao" || len(u.Roles) != 2 {
		t.Fatalf("imported user: %+v %v", u, err)
	}
	if p, _ := e.core.GetUserByEmail("plain@example.com"); p == nil || len(p.Roles) != 1 || p.Roles[0] != models.RoleCandidate {
		t.Fatalf("a user without roles is not a candidate: %+v", p)
	}
	// An existing account keeps its roles: the import did not make the manager an admin.
	if m, _ := e.core.GetUserByEmail("mgr@example.com"); m.HasRole(models.RoleAdmin) {
		t.Fatal("import changed an existing user's roles")
	}
	// Each new user is invited; with send_invite off, nobody is.
	var mails []models.OutboxMail
	if _, _, err := e.core.ProcessOutbox(50, func(m models.OutboxMail) error { mails = append(mails, m); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(mails) != 2 {
		t.Fatalf("invites sent: %d", len(mails))
	}
	must(t, e.admin.ad("import_users", map[string]any{"csv": "email\nquiet@example.com\n", "send_invite": 0}))
	runImport()
	if _, err := e.core.GetUserByEmail("quiet@example.com"); err != nil {
		t.Fatalf("quiet user: %v", err)
	}
	mails = nil
	e.core.ProcessOutbox(50, func(m models.OutboxMail) error { mails = append(mails, m); return nil })
	if len(mails) != 0 {
		t.Fatalf("invite sent with send_invite off: %d", len(mails))
	}
}

func TestAdminTestStorage(t *testing.T) {
	e := newAdminEnv(t)
	r := obj(t, must(t, e.admin.ad("test_storage", map[string]any{})))
	if r["ok"] != true {
		t.Fatalf("storage check: %v", r)
	}
	e.bucket.Fail = true
	r = obj(t, must(t, e.admin.ad("test_storage", map[string]any{})))
	if r["ok"] != false || strings.Contains(r["message"].(string), "testutil") {
		t.Fatalf("failed storage check: %v", r)
	}
	// The reason is in the server log, not in the answer.
	if !strings.Contains(e.logs.String(), "storage check") {
		t.Fatal("the failure was not logged")
	}
}

// Every list of the admin page takes a page size and a sort column.
func TestAdminLists(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	seed(t, s.mgr, "Lists", 4)
	s.mkExam("Zeta exam", "Lists", "")
	s.mkExam("Alpha exam", "Lists", "")
	s.mkExam("Mid exam", "Lists", "")

	titles := func(body map[string]any) []string {
		t.Helper()
		out := []string{}
		for _, e := range arr(t, obj(t, must(t, adm.ad("get_exams", body)))["exams"]) {
			out = append(out, obj(t, e)["title"].(string))
		}
		return out
	}
	if got := titles(map[string]any{"sort": "title"}); len(got) != 3 || got[0] != "Alpha exam" || got[2] != "Zeta exam" {
		t.Fatalf("exams by title: %v", got)
	}
	if got := titles(map[string]any{"sort": "title", "dir": "desc"}); got[0] != "Zeta exam" {
		t.Fatalf("exams by title, descending: %v", got)
	}
	if got := titles(map[string]any{"search": "mid"}); len(got) != 1 || got[0] != "Mid exam" {
		t.Fatalf("exam search: %v", got)
	}
	page := obj(t, must(t, adm.ad("get_exams", map[string]any{"sort": "title", "page": 2, "page_size": 2})))
	if page["total"] != float64(3) || page["page"] != float64(2) || page["page_size"] != float64(2) || len(arr(t, page["exams"])) != 1 {
		t.Fatalf("second page of exams: %v", page)
	}
	// A page size out of range falls back to the usual one.
	if page := obj(t, must(t, adm.ad("get_exams", map[string]any{"page_size": 5000}))); page["page_size"] != float64(50) {
		t.Fatalf("page size: %v", page["page_size"])
	}
	if r := adm.ad("get_exams", map[string]any{"question_type": "Essay"}); r.code != 400 {
		t.Fatalf("unknown question type: %d", r.code)
	}

	opts := obj(t, must(t, adm.ad("get_exam_options", map[string]any{})))
	if cats := arr(t, opts["categories"]); len(cats) != 1 || cats[0] != "Lists" {
		t.Fatalf("exam options: %v", opts)
	}
	for _, k := range []string{"teams", "partners", "certificate_templates"} {
		arr(t, opts[k])
	}

	// Each list answers for each of its sort columns, both ways.
	lists := map[string][]string{
		"get_users":                     {"name", "email", "last_login", "enabled"},
		"get_submissions":               {"candidate", "exam", "schedule", "status", "result", "marks", "started"},
		"get_certificates":              {"name", "candidate", "exam", "issued", "expires", "emailed"},
		"get_payments":                  {"date", "candidate", "exam", "amount", "status", "order"},
		"get_certificate_verifications": {"when", "certificate", "result", "candidate", "exam", "verified_by"},
		"get_exams":                     {"title", "type", "team", "partner", "questions", "marks", "duration", "schedules", "public", "updated"},
		"get_categories":                {"name", "team", "partner", "questions", "exams", "reading", "created"},
		"get_questions":                 {"question", "category", "type", "mark", "difficulty", "team", "exams", "updated"},
	}
	for fn, cols := range lists {
		for _, col := range append(cols, "no-such-column") {
			for _, dir := range []string{"asc", "desc"} {
				if r := adm.ad(fn, map[string]any{"sort": col, "dir": dir, "page_size": 20}); r.code != 200 {
					t.Errorf("%s sorted by %s %s: %d %s", fn, col, dir, r.code, r.body)
				}
			}
		}
	}
	if r := adm.ad("get_users", map[string]any{"status": "asleep"}); r.code != 400 {
		t.Errorf("unknown user status: %d", r.code)
	}
	if got := obj(t, must(t, adm.ad("get_users", map[string]any{"status": "disabled"})))["total"]; got != float64(0) {
		t.Errorf("disabled users: %v", got)
	}
	if r := adm.ad("get_certificate_verifications", map[string]any{"result": "Maybe"}); r.code != 400 {
		t.Errorf("unknown verification result: %d", r.code)
	}
	must(t, adm.ad("get_certificate_verifications", map[string]any{"search": "abc", "result": "Valid"}))

	wantPage(t, "exams section", adm.get("/admin/exams"), `tab: "exams"`, `data-table="exams"`, `id="exam-page"`, `aria-label="Exam"`, `href="/admin/exams"`)
}

// The admin page lists every question category and question, and opens each
// as a page of its own.
func TestAdminQuestionBank(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	seed(t, s.mgr, "Bank", 3)
	seed(t, s.mgr, "Other", 1)

	page := obj(t, must(t, adm.ad("get_categories", map[string]any{"sort": "name"})))
	cats := arr(t, page["categories"])
	if page["total"] != float64(2) || obj(t, cats[0])["name"] != "Bank" || obj(t, cats[0])["question_count"] != float64(3) {
		t.Fatalf("categories: %v", page)
	}
	if got := obj(t, must(t, adm.ad("get_categories", map[string]any{"search": "oth"})))["total"]; got != float64(1) {
		t.Fatalf("category search: %v", got)
	}
	cat := obj(t, must(t, adm.ad("get_category", map[string]any{"name": "Bank"})))
	if cat["name"] != "Bank" || cat["question_count"] != float64(3) {
		t.Fatalf("category: %v", cat)
	}
	if r := adm.ad("get_category", map[string]any{"name": "Nope"}); r.code != 404 {
		t.Fatalf("missing category: %d", r.code)
	}

	page = obj(t, must(t, adm.ad("get_questions", map[string]any{"category": "Bank"})))
	qs := arr(t, page["questions"])
	if page["total"] != float64(3) || len(qs) != 3 {
		t.Fatalf("questions of Bank: %v", page)
	}
	row := obj(t, qs[0])
	if !strings.HasPrefix(row["text"].(string), "Bank question") || row["category"] != "Bank" {
		t.Fatalf("question row: %v", row)
	}
	if got := obj(t, must(t, adm.ad("get_questions", map[string]any{"search": "Other question"})))["total"]; got != float64(1) {
		t.Fatalf("question search: %v", got)
	}
	if r := adm.ad("get_questions", map[string]any{"difficulty": "Brutal"}); r.code != 400 {
		t.Fatalf("unknown difficulty: %d", r.code)
	}
	q := obj(t, must(t, adm.ad("get_question", map[string]any{"name": row["name"]})))
	if q["category"] != "Bank" || len(arr(t, q["options"])) != 2 || q["updated_at"] == nil {
		t.Fatalf("question: %v", q)
	}

	// Archiving a category takes its questions out of the list with it.
	must(t, adm.ad("archive", map[string]any{"kind": "category", "name": "Bank"}))
	page = obj(t, must(t, adm.ad("get_questions", map[string]any{})))
	if page["total"] != float64(1) || page["archived_total"] != float64(3) {
		t.Fatalf("questions after archiving Bank: %v", page)
	}
	if got := obj(t, must(t, adm.ad("get_categories", map[string]any{})))["archived_total"]; got != float64(1) {
		t.Fatalf("archived categories: %v", got)
	}

	wantPage(t, "categories section", adm.get("/admin/categories"), `tab: "categories"`, `data-table="categories"`, `id="category-page"`, `href="/admin/categories"`)
	wantPage(t, "questions section", adm.get("/admin/questions"), `tab: "questions"`, `data-table="questions"`, `id="question-page"`, `href="/admin/questions"`)
	wantPage(t, "a category's page", adm.get("/admin/categories/Bank/questions"), `item: "Bank"`, `view: "questions"`)
	wantPage(t, "a question's page", adm.get("/admin/questions/"+row["name"].(string)), `tab: "questions"`)
}

// An admin edits a category (name, team, help reading time) and a question
// (its text, options and category) from their pages.
func TestAdminEditQuestionBank(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	seed(t, s.mgr, "Edit me", 2)
	seed(t, s.mgr, "Elsewhere", 1)
	must(t, adm.ad("save_team", map[string]any{"team_name": "Red"}))

	cat := obj(t, must(t, adm.ad("save_category", map[string]any{
		"name": "Edit me", "title": "Edited", "team": "Red", "help_minimum_reading_time": 40,
	})))
	if cat["name"] != "Edited" || cat["team"] != "Red" || cat["help_minimum_reading_time"] != float64(40) || cat["question_count"] != float64(2) {
		t.Fatalf("saved category: %v", cat)
	}
	// Back out of the team; a name already taken changes nothing.
	cat = obj(t, must(t, adm.ad("save_category", map[string]any{"name": "Edited", "team": ""})))
	if cat["team"] != nil {
		t.Fatalf("out of its team: %v", cat)
	}
	if r := adm.ad("save_category", map[string]any{"name": "Edited", "title": "Elsewhere", "help_minimum_reading_time": 5}); r.code != 409 {
		t.Fatalf("a taken name: %d %s", r.code, r.body)
	}
	if got := obj(t, must(t, adm.ad("get_category", map[string]any{"name": "Edited"})))["help_minimum_reading_time"]; got != float64(40) {
		t.Fatalf("a refused save kept the reading time: %v", got)
	}
	if r := adm.ad("save_category", map[string]any{"name": "Edited", "help_minimum_reading_time": 99999}); r.code != 400 {
		t.Fatalf("reading time out of range: %d", r.code)
	}

	row := obj(t, arr(t, obj(t, must(t, adm.ad("get_questions", map[string]any{"category": "Edited"})))["questions"])[0])
	data := map[string]any{
		"question": "<p>Rewritten</p>", "category": "Elsewhere", "mark": 4, "difficulty": "Hard",
		"options": []map[string]any{{"text": "one", "is_correct": false}, {"text": "two", "is_correct": true}, {"text": "three"}},
	}
	must(t, adm.st("update_question", map[string]any{"name": row["name"], "data": jsonStr(data)}))
	must(t, adm.ad("move_question", map[string]any{"name": row["name"], "category": "Elsewhere"}))
	q := obj(t, must(t, adm.ad("get_question", map[string]any{"name": row["name"]})))
	opts := arr(t, q["options"])
	if q["question"] != "<p>Rewritten</p>" || q["category"] != "Elsewhere" || q["mark"] != float64(4) || len(opts) != 3 || obj(t, opts[1])["is_correct"] != true {
		t.Fatalf("saved question: %v", q)
	}
	if r := adm.st("update_question", map[string]any{"name": row["name"], "data": jsonStr(map[string]any{"options": []map[string]any{{"text": "only"}}})}); r.code != 400 {
		t.Fatalf("one option: %d", r.code)
	}
}

// An admin adds a category and a question from the admin page.
func TestAdminCreateQuestion(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	must(t, adm.st("create_category", map[string]any{"title": "Fresh", "team": ""}))
	data := map[string]any{
		"question": "<p>Brand new</p>", "category": "Fresh", "type": "User Input", "mark": 2,
		"possible_answers": []string{"yes"},
	}
	made := obj(t, must(t, adm.ad("create_question", map[string]any{"data": jsonStr(data)})))
	q := obj(t, must(t, adm.ad("get_question", map[string]any{"name": made["name"]})))
	if q["question"] != "<p>Brand new</p>" || q["type"] != "User Input" || q["category"] != "Fresh" || q["mark"] != float64(2) {
		t.Fatalf("created: %v", q)
	}
	if r := adm.ad("create_question", map[string]any{"data": jsonStr(map[string]any{"question": "x", "category": "Nowhere", "type": "Choices"})}); r.code < 400 {
		t.Fatalf("a missing category: %d", r.code)
	}
	if r := adm.ad("create_question", map[string]any{"data": jsonStr(map[string]any{"question": "", "category": "Fresh", "type": "Choices"})}); r.code != 400 {
		t.Fatalf("no text: %d", r.code)
	}
}

// The question list downloads as a CSV of the import template's columns,
// narrowed as the list is; only admins get it.
func TestAdminExportQuestions(t *testing.T) {
	e := newAdminEnv(t)
	seed(t, e.mgr, "Exported", 2)
	seed(t, e.mgr, "Left out", 1)
	r := e.admin.get("/api/admin/export_questions?category=Exported")
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/csv") ||
		!strings.Contains(r.hdr.Get("Content-Disposition"), `filename="questions-Exported.csv"`) {
		t.Fatalf("export: %d %v", r.code, r.hdr)
	}
	lines := strings.Split(strings.TrimSpace(r.body), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[0], "question,type,mark") || !strings.HasSuffix(lines[0], ",category") || strings.Contains(r.body, "Left out") {
		t.Fatalf("export body: %q", r.body)
	}
	if r := e.admin.get("/api/admin/export_questions?type=Essay"); r.code != 400 {
		t.Fatalf("unknown type: %d", r.code)
	}
	for name, b := range map[string]*browser{"manager": e.mgr, "partner": e.acme, "candidate": e.cand} {
		if r := b.get("/api/admin/export_questions"); r.code == 200 {
			t.Errorf("%s exports the questions", name)
		}
	}
}

// Questions archive and delete many at a time, from the admin page and the
// studio alike, each in the caller's scope.
func TestBulkQuestionCalls(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	seed(t, s.mgr, "Bulk", 3)
	var names []string
	for _, q := range arr(t, obj(t, must(t, adm.ad("get_questions", map[string]any{"category": "Bulk"})))["questions"]) {
		names = append(names, obj(t, q)["name"].(string))
	}
	im := obj(t, must(t, adm.ad("bulk_delete_impact", map[string]any{"kind": "question", "names": names})))
	if im["questions"] != float64(3) || im["archived"] != float64(0) {
		t.Fatalf("impact: %v", im)
	}
	if r := obj(t, must(t, adm.ad("bulk_archive", map[string]any{"kind": "question", "names": names[:2]}))); r["count"] != float64(2) {
		t.Fatalf("archived: %v", r)
	}
	if got := obj(t, must(t, adm.ad("get_questions", map[string]any{"category": "Bulk"})))["archived_total"]; got != float64(2) {
		t.Fatalf("archived listed: %v", got)
	}
	must(t, adm.ad("bulk_archive", map[string]any{"kind": "question", "names": names[:2], "archived": false}))
	if r := adm.ad("bulk_archive", map[string]any{"kind": "exam", "names": names}); r.code != 400 {
		t.Fatalf("another kind: %d", r.code)
	}
	// The studio's calls, for its own manager; a partner is refused.
	must(t, s.mgr.st("bulk_archive", map[string]any{"kind": "question", "names": names[:1]}))
	if r := s.acme.st("bulk_delete", map[string]any{"kind": "question", "names": names}); r.code != 403 {
		t.Fatalf("partner deletes the manager's questions: %d", r.code)
	}
	if r := obj(t, must(t, adm.ad("bulk_delete", map[string]any{"kind": "question", "names": names}))); r["count"] != float64(3) {
		t.Fatalf("deleted: %v", r)
	}
	if got := obj(t, must(t, adm.ad("get_questions", map[string]any{"category": "Bulk", "archived": "all"})))["total"]; got != float64(0) {
		t.Fatalf("left after delete: %v", got)
	}
}

// Question categories archive and delete many at a time, with their
// questions; a partner is refused any but its own.
func TestBulkCategoryCalls(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()
	seed(t, s.mgr, "Bulk one", 2)
	seed(t, s.mgr, "Bulk two", 1)
	seed(t, s.acme, "Acme only", 1)
	names := []string{"Bulk one", "Bulk two"}
	im := obj(t, must(t, adm.ad("bulk_delete_impact", map[string]any{"kind": "category", "names": names})))
	if im["count"] != float64(2) || im["questions"] != float64(3) {
		t.Fatalf("impact: %v", im)
	}
	if r := s.acme.st("bulk_archive", map[string]any{"kind": "category", "names": []string{"Acme only", "Bulk one"}}); r.code != 403 {
		t.Fatalf("partner archives the manager's category: %d", r.code)
	}
	must(t, s.mgr.st("bulk_archive", map[string]any{"kind": "category", "names": names}))
	if got := obj(t, must(t, adm.ad("get_categories", map[string]any{})))["archived_total"]; got != float64(2) {
		t.Fatalf("archived: %v", got)
	}
	if r := obj(t, must(t, adm.ad("bulk_delete", map[string]any{"kind": "category", "names": names}))); r["count"] != float64(2) {
		t.Fatalf("deleted: %v", r)
	}
	if got := obj(t, must(t, adm.ad("get_questions", map[string]any{"archived": "all"})))["total"]; got != float64(1) {
		t.Fatalf("questions left: %v", got)
	}
}
