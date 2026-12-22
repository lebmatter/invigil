package web_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/web"
)

func (b *browser) au(fn string, body any) resp { return b.post("/api/auth/"+fn, body) }

// auditActions lists the actions of the audit log entries b sees under args.
func auditActions(t *testing.T, b *browser, args map[string]any) []string {
	t.Helper()
	page := obj(t, must(t, b.post("/api/audit/get_audit_log", args)))
	out := []string{}
	for _, x := range arr(t, page["rows"]) {
		out = append(out, obj(t, x)["action"].(string))
	}
	return out
}

// tokenEnv is an admin env with team Risk managed by risk@example.com and
// granted questions:write and exams:read.
func tokenEnv(t *testing.T) (*adminEnv, *browser) {
	t.Helper()
	e := newAdminEnv(t)
	must(t, e.admin.ad("save_team", map[string]any{"team_name": "Risk"}))
	e.user("risk@example.com", pw)
	must(t, e.admin.ad("add_team_manager", map[string]any{"team": "Risk", "email": "risk@example.com"}))
	return e, e.login("risk@example.com", pw)
}

func TestTokensOnProfile(t *testing.T) {
	e, risk := tokenEnv(t)

	// No grant yet: the profile has no token section for the manager.
	if r := risk.get("/profile"); r.code != 200 || strings.Contains(r.body, "apiTokensPage") {
		t.Fatalf("profile before grant: %d", r.code)
	}
	if r := e.cand.get("/profile"); strings.Contains(r.body, "apiTokensPage") {
		t.Fatal("candidate sees tokens")
	}

	// The admin grants the team.
	for name, body := range map[string]map[string]any{
		"unknown permission": {"team": "Risk", "enabled": true, "permissions": []string{"users:delete"}},
		"nothing granted":    {"team": "Risk", "enabled": true},
		"bad ttl":            {"team": "Risk", "enabled": true, "permissions": []string{"exams:read"}, "max_ttl_days": 365},
		"unknown team":       {"team": "Ghost", "enabled": true, "permissions": []string{"exams:read"}},
	} {
		body["channel"] = "mcp"
		if r := e.admin.ad("set_team_grant", body); r.code < 400 || r.code >= 500 {
			t.Errorf("set_team_grant with %s: %d %s", name, r.code, r.body)
		}
	}
	g := obj(t, must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "mcp",
		"team": "Risk", "enabled": true, "permissions": []string{"questions:write", "exams:read"}, "max_ttl_days": 30,
	})))
	if g["enabled"] != true || len(arr(t, g["permissions"])) != 2 {
		t.Fatalf("grant: %v", g)
	}
	all := obj(t, must(t, e.admin.ad("get_team_grants", map[string]any{})))
	mcpOpts := obj(t, obj(t, all["channels"])["mcp"])
	if mcpOpts["enabled"] != true || len(arr(t, all["grants"])) != 1 || len(arr(t, mcpOpts["permissions"])) < 10 {
		t.Fatalf("grants: %v", all)
	}
	wantPage(t, "profile with tokens", risk.get("/profile"), "apiTokensPage", "/static/js/tokens.js")

	opts := obj(t, must(t, risk.au("get_token_options", map[string]any{})))
	if opts["mcp_url"] != "http://invigil.test/mcp" || len(arr(t, opts["grants"])) != 1 {
		t.Fatalf("options: %v", opts)
	}

	// Making a token: refused beyond the grant, then made and shown once.
	if r := risk.au("create_token", map[string]any{"label": "x", "team": "Risk", "permissions": []string{"exams:write"}, "ttl_days": 30}); r.code != 403 {
		t.Fatalf("beyond grant: %d %s", r.code, r.body)
	}
	if r := risk.au("create_token", map[string]any{"label": "x", "team": "Risk", "permissions": []string{"exams:read"}, "ttl_days": 90}); r.code != 400 {
		t.Fatalf("too long: %d %s", r.code, r.body)
	}
	made := obj(t, must(t, risk.au("create_token", map[string]any{
		"label": "Claude", "team": "Risk", "permissions": []string{"questions:read", "exams:read"}, "ttl_days": 30,
	})))
	raw, _ := made["token"].(string)
	rec := obj(t, made["record"])
	if !strings.HasPrefix(raw, "inv_pat_") || rec["hint"] != raw[len(raw)-4:] || rec["team_id"] != "Risk" {
		t.Fatalf("made: %v", made)
	}
	if strings.Contains(risk.au("get_tokens", map[string]any{}).body, raw) {
		t.Fatal("the token is listed in full")
	}
	list := arr(t, must(t, risk.au("get_tokens", map[string]any{})))
	if len(list) != 1 {
		t.Fatalf("tokens: %v", list)
	}
	id := obj(t, list[0])["id"].(string)

	// Others cannot see or revoke it; the admin sees and may revoke it.
	if n := len(arr(t, must(t, e.mgr.au("get_tokens", map[string]any{})))); n != 0 {
		t.Fatalf("another manager sees %d tokens", n)
	}
	if r := e.mgr.au("revoke_token", map[string]any{"id": id}); r.code != 404 {
		t.Fatalf("another manager revokes: %d", r.code)
	}
	if r := e.mgr.au("create_token", map[string]any{"label": "x", "team": "Risk", "permissions": []string{"exams:read"}, "ttl_days": 7}); r.code != 403 {
		t.Fatalf("non-member makes a token: %d", r.code)
	}
	ad := obj(t, must(t, e.admin.ad("get_tokens", map[string]any{})))
	if ad["total"] != float64(1) {
		t.Fatalf("admin tokens: %v", ad)
	}
	if n := obj(t, must(t, e.admin.ad("get_tokens", map[string]any{"search": "nobody"})))["total"]; n != float64(0) {
		t.Fatalf("search: %v", n)
	}
	for team, want := range map[string]float64{"Risk": 1, "Ris": 0} {
		if n := obj(t, must(t, e.admin.ad("get_tokens", map[string]any{"team": team})))["total"]; n != want {
			t.Fatalf("tokens of team %s: %v", team, n)
		}
	}
	// The tokens are in the team dialog; their old page leads there.
	teams := e.admin.get("/admin/teams")
	wantPage(t, "tokens in the team dialog", teams, `data-table="tokens"`, `/audit?entity=token&team=`)
	wantNot(t, "sidebar", teams, `href="/admin/tokens"`)
	if r := e.admin.get("/admin/tokens"); r.code != 302 || r.hdr.Get("Location") != "/admin/teams" {
		t.Fatalf("/admin/tokens: %d %q", r.code, r.hdr.Get("Location"))
	}
	must(t, risk.au("revoke_token", map[string]any{"id": id}))
	if n := len(arr(t, must(t, risk.au("get_tokens", map[string]any{})))); n != 0 {
		t.Fatalf("revoked still listed: %d", n)
	}
	ad = obj(t, must(t, e.admin.ad("get_tokens", map[string]any{"all": true})))
	if ad["total"] != float64(1) {
		t.Fatalf("admin all tokens: %v", ad)
	}

	// Token changes are in the audit log, made in the browser.
	if got := strings.Join(auditActions(t, e.admin, map[string]any{"entity": "token", "channel": "web"}), ","); got != "revoke_token,create_token" {
		t.Fatalf("audit: %v", got)
	}
	if got := auditActions(t, e.admin, map[string]any{"entity": "grant"}); len(got) != 1 || got[0] != "set_team_grant" {
		t.Fatalf("grant audit: %v", got)
	}
	if got := auditActions(t, e.admin, map[string]any{"entity": "token", "search": "create_"}); len(got) != 1 {
		t.Fatalf("audit search: %v", got)
	}

	// Tokens are session calls: the CSRF check applies.
	body := map[string]any{"label": "x", "team": "Risk", "permissions": []string{"exams:read"}, "ttl_days": 7}
	if r := risk.postWith("/api/auth/create_token", body, ""); r.code == 200 {
		t.Fatal("made without CSRF")
	}
	if r := risk.postWith("/api/auth/create_token", body, "forged-token-value-0000000000000"); r.code != 403 {
		t.Fatalf("forged CSRF: %d", r.code)
	}
}

func TestTokensWhenMCPOff(t *testing.T) {
	old := mcpConfig
	mcpConfig = web.MCPConfig{}
	t.Cleanup(func() { mcpConfig = old })
	e, risk := tokenEnv(t)
	must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "mcp", "team": "Risk", "enabled": true, "permissions": []string{"exams:read"}}))
	if r := risk.get("/profile"); strings.Contains(r.body, "apiTokensPage") {
		t.Fatal("token section shown with MCP off")
	}
	if r := risk.au("create_token", map[string]any{"label": "x", "team": "Risk", "permissions": []string{"exams:read"}, "ttl_days": 7}); r.code != 403 {
		t.Fatalf("made with MCP off: %d", r.code)
	}
}

// mcpCall posts one JSON-RPC message to /mcp with a bearer token and no
// CSRF token, as an agent does.
func mcpCall(b *browser, token, body string) resp {
	req, _ := http.NewRequest("POST", b.e.srv.URL+"/mcp", bytes.NewReader([]byte(body)))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return b.do(req)
}

func TestMCPEndpoint(t *testing.T) {
	e, risk := tokenEnv(t)
	must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "mcp", "team": "Risk", "enabled": true, "permissions": []string{"questions:read"}}))
	made := obj(t, must(t, risk.au("create_token", map[string]any{
		"label": "Claude", "team": "Risk", "permissions": []string{"questions:read"}, "ttl_days": 7,
	})))
	tok := made["token"].(string)

	// Bearer only: no CSRF token is needed, and the session cookie alone
	// gets nowhere.
	ping := `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`
	r := mcpCall(e.guest, tok, ping)
	if r.code != 200 || !strings.Contains(r.body, "list_categories") || strings.Contains(r.body, "create_category") {
		t.Fatalf("tools/list: %d %s", r.code, r.body)
	}
	if r := mcpCall(risk, "", ping); r.code != 401 {
		t.Fatalf("session only: %d", r.code)
	}
	r = mcpCall(e.guest, tok, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_categories","arguments":{}}}`)
	if r.code != 200 || !strings.Contains(r.body, `"isError":false`) {
		t.Fatalf("call: %d %s", r.code, r.body)
	}
	log := obj(t, must(t, e.admin.post("/api/audit/get_audit_log", map[string]any{"search": "list_categories"})))
	entries := arr(t, log["rows"])
	if len(entries) != 1 || obj(t, entries[0])["channel"] != "mcp" || obj(t, entries[0])["token_label"] != "Claude" ||
		obj(t, entries[0])["kind"] != "call" {
		t.Fatalf("audit: %v", entries)
	}
}

func TestMCPEndpointOff(t *testing.T) {
	old := mcpConfig
	mcpConfig = web.MCPConfig{}
	t.Cleanup(func() { mcpConfig = old })
	e := newEnv(t)
	if r := mcpCall(e.browser(), "inv_pat_x", `{"jsonrpc":"2.0","id":1,"method":"ping"}`); r.code != 404 || !strings.Contains(r.body, "turned off") {
		t.Fatalf("MCP off: %d %s", r.code, r.body)
	}
}

func TestTeamTokensByAdmin(t *testing.T) {
	e, risk := tokenEnv(t)
	all := obj(t, must(t, e.admin.ad("get_team_grants", map[string]any{})))
	api := obj(t, obj(t, all["channels"])["api"])
	if api["enabled"] != true || len(arr(t, api["ttl_days"])) != 4 {
		t.Fatalf("api options: %v", api)
	}
	if r := e.admin.ad("set_team_grant", map[string]any{"channel": "smtp", "team": "Risk", "enabled": true, "permissions": []string{"exams:read"}}); r.code != 400 {
		t.Fatalf("unknown channel: %d", r.code)
	}
	body := map[string]any{"label": "Moodle", "team": "Risk", "permissions": []string{"results:read"}, "ttl_days": 365}
	if r := e.admin.ad("create_team_token", body); r.code != 403 {
		t.Fatalf("without API access: %d %s", r.code, r.body)
	}
	must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "api", "team": "Risk", "enabled": true,
		"permissions": []string{"results:read", "users:write"}, "max_ttl_days": 365}))
	g := obj(t, must(t, e.admin.ad("get_team_grant", map[string]any{"team": "Risk", "channel": "api"})))
	if g["enabled"] != true || g["max_ttl_days"] != float64(365) {
		t.Fatalf("api grant: %v", g)
	}
	made := obj(t, must(t, e.admin.ad("create_team_token", body)))
	rec := obj(t, made["record"])
	if !strings.HasPrefix(made["token"].(string), "inv_tok_") || made["api_url"] != "http://invigil.test/api/v1" ||
		rec["kind"] != "team" || rec["user_id"] != nil {
		t.Fatalf("made: %v", made)
	}
	// A manager cannot reach the admin call.
	if r := risk.ad("create_team_token", body); r.code != 403 {
		t.Fatalf("manager made a team token: %d", r.code)
	}
	list := obj(t, must(t, e.admin.ad("get_tokens", map[string]any{"kind": "team"})))
	if len(arr(t, list["tokens"])) != 1 {
		t.Fatalf("team tokens: %v", list)
	}
	if got := auditActions(t, e.admin, map[string]any{"channel": "web", "search": "create_team_token"}); len(got) != 1 {
		t.Fatalf("audit: %v", got)
	}
}

func TestTeamTokensWhenAPIOff(t *testing.T) {
	old := apiConfig
	apiConfig = web.APIConfig{}
	t.Cleanup(func() { apiConfig = old })
	e, _ := tokenEnv(t)
	must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "api", "team": "Risk", "enabled": true, "permissions": []string{"results:read"}, "max_ttl_days": 30}))
	if r := e.admin.ad("create_team_token", map[string]any{"label": "x", "team": "Risk", "permissions": []string{"results:read"}, "ttl_days": 30}); r.code != 403 {
		t.Fatalf("made with the API off: %d", r.code)
	}
}

// restCall sends a REST request with a bearer token and no CSRF token, as
// an integration does.
func restCall(b *browser, method, path, token string) resp {
	req, _ := http.NewRequest(method, b.e.srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return b.do(req)
}

func TestRESTEndpoint(t *testing.T) {
	e, _ := tokenEnv(t)
	must(t, e.admin.ad("set_team_grant", map[string]any{"channel": "api", "team": "Risk", "enabled": true, "permissions": []string{"exams:read"}, "max_ttl_days": 30}))
	made := obj(t, must(t, e.admin.ad("create_team_token", map[string]any{"label": "ERP", "team": "Risk", "permissions": []string{"exams:read"}, "ttl_days": 30})))
	tok := made["token"].(string)

	if r := restCall(e.admin, "GET", "/api/v1/me", tok); r.code != 200 || !strings.Contains(r.body, `"team":"Risk"`) {
		t.Fatalf("me: %d %s", r.code, r.body)
	}
	if r := restCall(e.admin, "GET", "/api/v1/exams", tok); r.code != 200 {
		t.Fatalf("exams: %d %s", r.code, r.body)
	}
	// The admin's session alone gets nowhere.
	if r := restCall(e.admin, "GET", "/api/v1/exams", ""); r.code != 401 {
		t.Fatalf("session only: %d", r.code)
	}
	// Revoked: refused at once.
	id := obj(t, made["record"])["id"].(string)
	must(t, e.admin.ad("revoke_token", map[string]any{"id": id}))
	if r := restCall(e.admin, "GET", "/api/v1/me", tok); r.code != 401 {
		t.Fatalf("revoked: %d", r.code)
	}
}

func TestRESTEndpointOff(t *testing.T) {
	old := apiConfig
	apiConfig = web.APIConfig{}
	t.Cleanup(func() { apiConfig = old })
	e, _ := tokenEnv(t)
	if r := restCall(e.admin, "GET", "/api/v1/me", "inv_tok_x"); r.code != 404 || !strings.Contains(r.body, "turned off") {
		t.Fatalf("off: %d %s", r.code, r.body)
	}
}
