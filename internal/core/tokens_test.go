package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// grantTeam makes a team with a manager and grants it perms.
func grantTeam(t *testing.T, c *core.Core, name string, perms ...string) *models.User {
	t.Helper()
	m := mkTeam(t, c, name)
	_, err := c.SetMCPGrant(0, name, core.GrantInput{Permissions: perms, Enabled: true, MaxTTLDays: 30})
	noErr(t, err)
	return m
}

func mkToken(t *testing.T, c *core.Core, u *models.User, team string, perms ...string) string {
	t.Helper()
	raw, _, err := c.CreateToken(u, core.TokenInput{Label: "agent", Team: team, Permissions: perms, TTLDays: 30})
	noErr(t, err)
	return raw
}

func TestMCPGrants(t *testing.T) {
	c := setup(t)
	mkTeam(t, c, "Risk")

	// No grant yet: a disabled, empty one.
	g, err := c.GetMCPGrant("Risk")
	noErr(t, err)
	if g.Enabled || len(g.Permissions) != 0 || g.MaxTTLDays != 30 {
		t.Fatalf("default grant: %+v", g)
	}
	_, err = c.GetMCPGrant("nope")
	wantCode(t, err, 404)

	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{"questions:delete"}, Enabled: true})
	wantCode(t, err, 400)
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Enabled: true})
	wantCode(t, err, 400)
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermExamsRead}, Enabled: true, MaxTTLDays: 365})
	wantCode(t, err, 400)
	_, err = c.SetMCPGrant(0, "nope", core.GrantInput{Permissions: []string{core.PermExamsRead}, Enabled: true})
	wantCode(t, err, 404)

	// Deduplicated and in catalogue order.
	g, err = c.SetMCPGrant(0, "Risk", core.GrantInput{
		Permissions: []string{core.PermPIIRead, core.PermQuestionsWrite, core.PermPIIRead}, Enabled: true, MaxTTLDays: 7,
	})
	noErr(t, err)
	if strings.Join(g.Permissions, ",") != "questions:write,pii:read" || !g.Enabled || g.MaxTTLDays != 7 {
		t.Fatalf("grant: %+v", g)
	}
	// Turned off with nothing chosen is fine.
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{})
	noErr(t, err)
	list, err := c.QueryMCPGrants()
	noErr(t, err)
	if len(list) != 1 || list[0].Enabled {
		t.Fatalf("grants: %+v", list)
	}
}

func TestCreateToken(t *testing.T) {
	c := setup(t)
	m := grantTeam(t, c, "Risk", core.PermQuestionsWrite, core.PermExamsRead)
	other := grantTeam(t, c, "Ops", core.PermExamsRead)
	cand := mkUser(t, c, "cand@example.com", models.RoleCandidate)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)

	in := func(mut func(*core.TokenInput)) core.TokenInput {
		v := core.TokenInput{Label: "agent", Team: "Risk", Permissions: []string{core.PermQuestionsRead}, TTLDays: 30}
		mut(&v)
		return v
	}
	cases := []struct {
		name string
		u    *models.User
		in   core.TokenInput
		code int
	}{
		{"no label", m, in(func(v *core.TokenInput) { v.Label = " " }), 400},
		{"long label", m, in(func(v *core.TokenInput) { v.Label = strings.Repeat("x", 101) }), 400},
		{"no team", m, in(func(v *core.TokenInput) { v.Team = "" }), 400},
		{"not my team", other, in(func(v *core.TokenInput) {}), 403},
		{"candidate", cand, in(func(v *core.TokenInput) {}), 403},
		{"unknown perm", m, in(func(v *core.TokenInput) { v.Permissions = []string{"users:delete"} }), 400},
		{"no perms", m, in(func(v *core.TokenInput) { v.Permissions = nil }), 400},
		{"beyond grant", m, in(func(v *core.TokenInput) { v.Permissions = []string{core.PermPIIRead} }), 403},
		{"write not granted", m, in(func(v *core.TokenInput) { v.Permissions = []string{core.PermExamsWrite} }), 403},
		{"bad ttl", m, in(func(v *core.TokenInput) { v.TTLDays = 365 }), 400},
		{"beyond max ttl", m, in(func(v *core.TokenInput) { v.TTLDays = 90 }), 400},
		{"team without grant", admin, in(func(v *core.TokenInput) { v.Team = "None" }), 404},
	}
	for _, tc := range cases {
		_, _, err := c.CreateToken(tc.u, tc.in)
		if err == nil || core.ErrCode(err) != tc.code {
			t.Errorf("%s: got %v, want %d", tc.name, err, tc.code)
		}
	}

	// questions:read is implied by the granted questions:write.
	raw, tok, err := c.CreateToken(m, in(func(v *core.TokenInput) {
		v.Permissions = []string{core.PermExamsRead, core.PermQuestionsRead}
	}))
	noErr(t, err)
	if !strings.HasPrefix(raw, core.TokenPrefix) || len(raw) != len(core.TokenPrefix)+43 {
		t.Fatalf("token %q", raw)
	}
	if tok.Hint != raw[len(raw)-4:] || tok.TeamID != "Risk" || tok.UserID != m.ID ||
		strings.Join(tok.Permissions, ",") != "questions:read,exams:read" ||
		!tok.ExpiresAt.Equal(clock.Now().Add(30*24*time.Hour)) {
		t.Fatalf("token: %+v", tok)
	}

	// An admin may make one for any granted team.
	mkToken(t, c, admin, "Ops", core.PermExamsRead)

	// A disabled grant makes no tokens.
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermExamsRead}})
	noErr(t, err)
	_, _, err = c.CreateToken(m, in(func(v *core.TokenInput) { v.Permissions = []string{core.PermExamsRead} }))
	wantCode(t, err, 403)
	grants, err := c.MintableGrants(m)
	noErr(t, err)
	if len(grants) != 0 {
		t.Fatalf("mintable: %+v", grants)
	}
	grants, err = c.MintableGrants(admin)
	noErr(t, err)
	if len(grants) != 1 || grants[0].TeamID != "Ops" {
		t.Fatalf("admin mintable: %+v", grants)
	}
}

func TestTokenCap(t *testing.T) {
	c := setup(t)
	m := grantTeam(t, c, "Risk", core.PermExamsRead)
	var last *models.APIToken
	for i := 0; i < 10; i++ {
		_, tok, err := c.CreateToken(m, core.TokenInput{Label: "t", Team: "Risk", Permissions: []string{core.PermExamsRead}, TTLDays: 7})
		noErr(t, err)
		last = tok
	}
	_, _, err := c.CreateToken(m, core.TokenInput{Label: "t", Team: "Risk", Permissions: []string{core.PermExamsRead}, TTLDays: 7})
	wantCode(t, err, 409)
	// A revoked token no longer counts.
	noErr(t, c.RevokeToken(m, last.ID))
	mkToken(t, c, m, "Risk", core.PermExamsRead)
	list, total, err := c.QueryTokens(core.TokenFilter{UserID: m.ID})
	noErr(t, err)
	if total != 10 || len(list) != 10 {
		t.Fatalf("active tokens: %d", total)
	}
	_, total, err = c.QueryTokens(core.TokenFilter{All: true})
	noErr(t, err)
	if total != 11 {
		t.Fatalf("all tokens: %d", total)
	}
}

func TestAuthenticateToken(t *testing.T) {
	c := setup(t)
	m := grantTeam(t, c, "Risk", core.PermQuestionsWrite, core.PermExamsRead, core.PermEvaluationsRead)
	raw := mkToken(t, c, m, "Risk", core.PermQuestionsWrite, core.PermExamsRead)

	cl, err := c.AuthenticateToken(raw, "10.0.0.1")
	noErr(t, err)
	if cl.User.ID != m.ID || cl.Team() != "Risk" || !cl.Can(core.PermQuestionsRead) || !cl.Can(core.PermQuestionsWrite) ||
		!cl.Can(core.PermExamsRead) || cl.Can(core.PermExamsWrite) || cl.Can(core.PermEvaluationsRead) {
		t.Fatalf("caller: %+v", cl.Perms)
	}
	tok, _, err := c.QueryTokens(core.TokenFilter{UserID: m.ID})
	noErr(t, err)
	if tok[0].LastUsedAt == nil || tok[0].LastUsedIP != "10.0.0.1" {
		t.Fatalf("last use: %+v", tok[0])
	}

	for _, bad := range []string{"", "nope", core.TokenPrefix + "x", raw + "x", strings.Repeat("x", 200)} {
		_, err := c.AuthenticateToken(bad, "")
		wantCode(t, err, 401)
	}

	// Narrowing the grant narrows the token at its next call.
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermQuestionsRead, core.PermExamsRead}, Enabled: true, MaxTTLDays: 30})
	noErr(t, err)
	cl, err = c.AuthenticateToken(raw, "")
	noErr(t, err)
	if cl.Can(core.PermQuestionsWrite) || !cl.Can(core.PermQuestionsRead) {
		t.Fatalf("narrowed: %+v", cl.Perms)
	}
	// Nothing left in common: refused.
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermPIIRead}, Enabled: true, MaxTTLDays: 30})
	noErr(t, err)
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 403)
	// A disabled grant refuses.
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermExamsRead}, MaxTTLDays: 30})
	noErr(t, err)
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 403)
	_, err = c.SetMCPGrant(0, "Risk", core.GrantInput{Permissions: []string{core.PermExamsRead}, Enabled: true, MaxTTLDays: 30})
	noErr(t, err)
	_, err = c.AuthenticateToken(raw, "")
	noErr(t, err)

	// A manager taken off the team is refused.
	noErr(t, c.RemoveTeamManager("Risk", m.ID))
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 403)
	noErr(t, c.AddTeamManager("Risk", m.ID))
	_, err = c.AuthenticateToken(raw, "")
	noErr(t, err)

	// A disabled user is refused.
	noErr(t, c.SetUserEnabled(m.ID, false))
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 401)
	noErr(t, c.SetUserEnabled(m.ID, true))

	// Expiry.
	clock.Advance(30*24*time.Hour + time.Second)
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 401)
}

func TestRevokeToken(t *testing.T) {
	c := setup(t)
	m := grantTeam(t, c, "Risk", core.PermExamsRead)
	other := mkUser(t, c, "other@example.com", models.RoleManager)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)
	raw := mkToken(t, c, m, "Risk", core.PermExamsRead)
	list, _, err := c.QueryTokens(core.TokenFilter{UserID: m.ID})
	noErr(t, err)
	id := list[0].ID

	// Someone else's token is not found; an admin may revoke it.
	wantCode(t, c.RevokeToken(other, id), 404)
	wantCode(t, c.RevokeToken(m, "nope"), 404)
	noErr(t, c.RevokeToken(admin, id))
	noErr(t, c.RevokeToken(m, id)) // already revoked: nothing to do
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 401)

	// A new password revokes every token.
	raw = mkToken(t, c, m, "Risk", core.PermExamsRead)
	noErr(t, c.SetPassword(m.ID, "a-new-password-1"))
	_, err = c.AuthenticateToken(raw, "")
	wantCode(t, err, 401)
}

func TestAudit(t *testing.T) {
	c := setup(t)
	m := grantTeam(t, c, "Risk", core.PermExamsRead)
	mkToken(t, c, m, "Risk", core.PermExamsRead)
	list, _, err := c.QueryTokens(core.TokenFilter{UserID: m.ID})
	noErr(t, err)
	tid := list[0].ID

	noErr(t, c.Audit(core.AuditInput{UserID: m.ID, TokenID: tid, Team: "Risk", Channel: "mcp", Action: "list_exams", Outcome: models.AuditOK, IP: "1.2.3.4"}))
	clock.Advance(time.Second)
	noErr(t, c.Audit(core.AuditInput{UserID: m.ID, TokenID: tid, Team: "Risk", Channel: "mcp", Action: "save_exam",
		Target: strings.Repeat("x", 300), Outcome: models.AuditDenied}))
	// Bad outcomes are refused by the table.
	if err := c.Audit(core.AuditInput{Channel: "mcp", Action: "x", Outcome: "maybe"}); err == nil {
		t.Fatal("bad outcome accepted")
	}

	rows, total, err := c.QueryAudit(core.AuditFilter{})
	noErr(t, err)
	if total != 2 || rows[0].Action != "save_exam" || len(rows[0].Target) != 200 || rows[0].TokenLabel != "agent" ||
		rows[0].UserEmail != m.Email || rows[1].IP != "1.2.3.4" {
		t.Fatalf("audit: %+v", rows)
	}
	_, total, err = c.QueryAudit(core.AuditFilter{Outcome: models.AuditDenied, TokenID: tid, UserID: m.ID})
	noErr(t, err)
	if total != 1 {
		t.Fatalf("filtered: %d", total)
	}
}

func TestPermissionCatalogue(t *testing.T) {
	for _, p := range core.Permissions {
		if !core.ValidPermission(p.Name) || p.Label == "" {
			t.Fatalf("bad entry %+v", p)
		}
	}
	if core.ValidPermission("questions:delete") {
		t.Fatal("delete is never a permission")
	}
}
