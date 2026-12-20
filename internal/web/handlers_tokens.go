package web

import (
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// API tokens: MCP access and the REST API.
//
// A user manages their own tokens from the profile page; an admin sets each
// team's grant and sees every token and the audit log. All of these are
// session calls behind the CSRF check: a token can never make or revoke a
// token.

// auditChannelWeb marks audit entries of token changes made in the browser.
const auditChannelWeb = "web"

func (a *App) tokenRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.POST("/api/auth/get_token_options", a.apiTokenOptions, login)
	g.POST("/api/auth/get_tokens", a.apiTokens, login)
	g.POST("/api/auth/create_token", a.apiCreateToken, login)
	g.POST("/api/auth/revoke_token", a.apiRevokeToken, login)
}

func (a *App) adminTokenRoutes(o *echo.Group) {
	o.POST("/get_team_grants", a.adTeamGrants)
	o.POST("/get_team_grant", a.adTeamGrant)
	o.POST("/set_team_grant", a.adSetTeamGrant)
	o.POST("/create_team_token", a.adCreateTeamToken)
	o.POST("/get_tokens", a.adTokens)
	o.POST("/revoke_token", a.adRevokeToken)
	o.POST("/get_audit_log", a.adAuditLog)
}

// mcpURL is the address agents connect to.
func (a *App) mcpURL() string { return a.cfg.RootURL + "/mcp" }

// showTokens reports whether the profile page offers API tokens to u: MCP
// is on and u may make a token for some team, or still holds one.
func (a *App) showTokens(u *models.User) bool {
	if !a.cfg.MCP.Enabled || !u.HasRole(models.RoleAdmin, models.RoleManager) {
		return false
	}
	grants, err := a.core.MintableGrants(u)
	if err == nil && len(grants) > 0 {
		return true
	}
	_, n, err := a.core.QueryTokens(core.TokenFilter{UserID: u.ID, Limit: 1})
	return err == nil && n > 0
}

func (a *App) apiTokenOptions(c echo.Context) error {
	grants, err := a.core.MintableGrants(auth.User(c))
	if err != nil {
		return err
	}
	if !a.cfg.MCP.Enabled {
		grants = []models.TeamGrant{}
	}
	return ok(c, map[string]any{
		"enabled":     a.cfg.MCP.Enabled,
		"mcp_url":     a.mcpURL(),
		"permissions": core.ChannelPermissions(core.ChannelMCP),
		"ttl_days":    core.TokenTTLDays(core.ChannelMCP),
		"grants":      grants,
	})
}

func (a *App) apiTokens(c echo.Context) error {
	list, _, err := a.core.QueryTokens(core.TokenFilter{UserID: auth.User(c).ID})
	return reply(c)(list, err)
}

func (a *App) apiCreateToken(c echo.Context) error {
	if !a.cfg.MCP.Enabled {
		return core.Forbidden("MCP access is turned off on this site")
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u := auth.User(c)
	if !a.core.Limiter().Allow("mktoken:"+u.Email, 20, time.Hour) {
		return core.TooMany()
	}
	ttl, err := in.int("ttl_days", 0)
	if err != nil {
		return err
	}
	var perms []string
	if in.has("permissions") {
		if err := in.decode("permissions", &perms); err != nil {
			return err
		}
	}
	raw, tok, err := a.core.CreateToken(u, core.TokenInput{
		Label: in.str("label"), Team: in.str("team"), Permissions: perms, TTLDays: ttl,
	})
	if err != nil {
		return err
	}
	a.auditWeb(c, tok.TeamID, "create_token", tok.ID)
	return ok(c, map[string]any{"token": raw, "record": tok, "mcp_url": a.mcpURL()})
}

func (a *App) apiRevokeToken(c echo.Context) error {
	return a.revokeToken(c)
}

func (a *App) revokeToken(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	id := in.str("id")
	if err := a.core.RevokeToken(auth.User(c), id); err != nil {
		return err
	}
	a.auditWeb(c, "", "revoke_token", id)
	return ok(c, "ok")
}

// auditWeb records a token change made in the browser. A failure to record
// is logged, not shown: the change itself has been made.
func (a *App) auditWeb(c echo.Context, team, action, target string) {
	err := a.core.Audit(core.AuditInput{
		UserID: auth.User(c).ID, Team: team, Channel: auditChannelWeb,
		Action: action, Target: target, Outcome: models.AuditOK, IP: c.RealIP(),
	})
	if err != nil {
		a.lo.Printf("error: audit %s: %v", action, err)
	}
}

// --- admin --------------------------------------------------------------------

// channelOptions is what the admin page offers for each channel.
func (a *App) channelOptions() map[string]any {
	opts := map[string]any{}
	for _, ch := range []string{core.ChannelMCP, core.ChannelAPI} {
		opts[ch] = map[string]any{
			"enabled":     a.channelEnabled(ch),
			"permissions": core.ChannelPermissions(ch),
			"ttl_days":    core.TokenTTLDays(ch),
		}
	}
	return opts
}

// channelEnabled reports whether a channel is turned on in the config.
func (a *App) channelEnabled(ch string) bool {
	if ch == core.ChannelAPI {
		return a.cfg.API.Enabled
	}
	return a.cfg.MCP.Enabled
}

func (a *App) adTeamGrants(c echo.Context) error {
	grants, err := a.core.QueryTeamGrants("")
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"channels": a.channelOptions(), "grants": grants})
}

func (a *App) adTeamGrant(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.core.GetTeamGrant(in.str("team"), in.str("channel")))
}

func (a *App) adSetTeamGrant(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	ttl, err := in.int("max_ttl_days", 0)
	if err != nil {
		return err
	}
	var perms []string
	if in.has("permissions") {
		if err := in.decode("permissions", &perms); err != nil {
			return err
		}
	}
	team, ch := in.str("team"), in.str("channel")
	g, err := a.core.SetTeamGrant(auth.User(c).ID, team, ch, core.GrantInput{
		Permissions: perms, Enabled: in.flag("enabled"), MaxTTLDays: ttl,
	})
	if err != nil {
		return err
	}
	a.auditWeb(c, team, "set_"+ch+"_grant", team)
	return ok(c, g)
}

// adCreateTeamToken makes a team's integration token for the REST API.
func (a *App) adCreateTeamToken(c echo.Context) error {
	if !a.cfg.API.Enabled {
		return core.Forbidden("The REST API is turned off on this site")
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u := auth.User(c)
	if !a.core.Limiter().Allow("mktoken:"+u.Email, 20, time.Hour) {
		return core.TooMany()
	}
	ttl, err := in.int("ttl_days", 0)
	if err != nil {
		return err
	}
	var perms []string
	if in.has("permissions") {
		if err := in.decode("permissions", &perms); err != nil {
			return err
		}
	}
	raw, tok, err := a.core.CreateTeamToken(u, core.TokenInput{
		Label: in.str("label"), Team: in.str("team"), Permissions: perms, TTLDays: ttl,
	})
	if err != nil {
		return err
	}
	a.auditWeb(c, tok.TeamID, "create_team_token", tok.ID)
	return ok(c, map[string]any{"token": raw, "record": tok, "api_url": a.cfg.RootURL + "/api/v1"})
}

func (a *App) adTokens(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	list, total, err := a.core.QueryTokens(core.TokenFilter{All: in.flag("all"), Kind: in.str("kind"), Search: in.str("search"), Offset: p.offset(), Limit: p.Size})
	if err != nil {
		return err
	}
	return p.reply(c, "tokens", list, total)
}

func (a *App) adRevokeToken(c echo.Context) error {
	return a.revokeToken(c)
}

func (a *App) adAuditLog(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	list, total, err := a.core.QueryAudit(core.AuditFilter{
		TokenID: in.str("token_id"), Outcome: in.str("outcome"), Channel: in.str("channel"), Search: in.str("search"), Offset: p.offset(), Limit: p.Size,
	})
	if err != nil {
		return err
	}
	return p.reply(c, "entries", list, total)
}
