package core

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// API tokens: MCP access and the REST API.
//
// An admin grants a set of permissions to an exam team, per channel:
//
//   - mcp: the managers of the team (and admins) make personal tokens for
//     it, for AI agents. A personal token lives as long as its user is
//     enabled and in charge of the team.
//   - api: admins make team tokens for it, for integrations (an ERP, an
//     LMS). A team token belongs to the team, not to a person.
//
// A token holds some of its channel's grant and lasts at most the grant's
// longest lifetime. Every call made with a token is checked again: the
// token must be live, its team still granted on its channel, its user (if
// any) enabled and still in charge of the team, and the call's permission
// in both the token and the grant. What a token may then touch is narrowed
// further by its Scope, the team alone (see TeamScope).

// Permissions a token can hold.
const (
	PermQuestionsRead    = "questions:read"
	PermQuestionsWrite   = "questions:write"
	PermExamsRead        = "exams:read"
	PermExamsWrite       = "exams:write"
	PermSchedulesRead    = "schedules:read"
	PermSchedulesWrite   = "schedules:write"
	PermUsersRead        = "users:read"
	PermUsersWrite       = "users:write"
	PermSubmissionsRead  = "submissions:read"
	PermSubmissionsWrite = "submissions:write"
	PermResultsRead      = "results:read"
	PermEvaluationsRead  = "evaluations:read"
	PermEvaluationsWrite = "evaluations:write"
	PermCandidatesCreate = "candidates:create"
	PermPIIRead          = "pii:read"
	PermAuditRead        = "audit:read"
)

// Channels: what a grant and its tokens are for.
const (
	ChannelMCP = "mcp"
	ChannelAPI = "api"
)

// Token kinds.
const (
	TokenPersonal = "personal"
	TokenTeam     = "team"
)

// ValidChannel reports whether ch is a channel.
func ValidChannel(ch string) bool { return ch == ChannelMCP || ch == ChannelAPI }

// channelName is how a channel is called in messages.
func channelName(ch string) string {
	if ch == ChannelAPI {
		return "API"
	}
	return "MCP"
}

// Permission is one entry of the catalogue, with what it allows.
type Permission struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// Permissions is the catalogue, in the order the UI shows it.
var Permissions = []Permission{
	{PermQuestionsRead, "Read question categories and questions"},
	{PermQuestionsWrite, "Create and edit question categories and questions"},
	{PermExamsRead, "Read exams and their question selection"},
	{PermExamsWrite, "Create, edit and duplicate exams"},
	{PermSchedulesRead, "Read schedules and their examiners"},
	{PermSchedulesWrite, "Create and edit schedules"},
	{PermUsersRead, "Read the candidates registered for schedules"},
	{PermUsersWrite, "Register existing candidates for schedules, by email"},
	{PermSubmissionsRead, "Read submissions and their answers (no recordings)"},
	{PermSubmissionsWrite, "Grant extra time and reassign proctors and evaluators"},
	{PermResultsRead, "Read results and analytics"},
	{PermEvaluationsRead, "Read the evaluations assigned to you"},
	{PermEvaluationsWrite, "Mark and finish the evaluations assigned to you"},
	{PermCandidatesCreate, "Create candidate accounts for new emails (never changes an existing account)"},
	{PermPIIRead, "See candidates' names and emails (masked otherwise)"},
	{PermAuditRead, "Read the team's audit log: who changed what, and who exported results"},
}

// offered reports whether a channel offers a permission. A team token has
// no person to be assigned papers, so the API has no evaluations; agents
// do not create accounts.
func offered(ch, p string) bool {
	switch ch {
	case ChannelAPI:
		return p != PermEvaluationsRead && p != PermEvaluationsWrite
	case ChannelMCP:
		return p != PermCandidatesCreate
	}
	return false
}

// ChannelPermissions is the catalogue a channel offers, in order.
func ChannelPermissions(ch string) []Permission {
	out := []Permission{}
	for _, p := range Permissions {
		if offered(ch, p.Name) {
			out = append(out, p)
		}
	}
	return out
}

// PermissionNames lists the names of the permissions a channel offers, in
// catalogue order.
func PermissionNames(ch string) []string {
	out := []string{}
	for _, p := range ChannelPermissions(ch) {
		out = append(out, p.Name)
	}
	return out
}

var permIndex = func() map[string]int {
	m := map[string]int{}
	for i, p := range Permissions {
		m[p.Name] = i
	}
	return m
}()

// ValidPermission reports whether p is in the catalogue.
func ValidPermission(p string) bool {
	_, ok := permIndex[p]
	return ok
}

// implied returns the permission a write implies (its read), or "".
func implied(p string) string {
	if r, ok := strings.CutSuffix(p, ":write"); ok {
		return r + ":read"
	}
	return ""
}

// expandPerms returns a set of permissions with the reads their writes imply.
func expandPerms(perms []string) map[string]bool {
	out := map[string]bool{}
	for _, p := range perms {
		if !ValidPermission(p) {
			continue
		}
		out[p] = true
		if r := implied(p); r != "" {
			out[r] = true
		}
	}
	return out
}

// cleanPerms validates permissions for a channel and returns them
// deduplicated, in catalogue order.
func cleanPerms(ch string, perms []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if !ValidPermission(p) {
			return nil, Invalid("Unknown permission %q", p)
		}
		if !offered(ch, p) {
			return nil, Invalid("%s is not offered over %s", p, channelName(ch))
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return permIndex[out[i]] < permIndex[out[j]] })
	return out, nil
}

// TokenTTLDays are the lifetimes a token of a channel may have, and its
// grant's longest. Integrations run for terms, agents for tasks.
func TokenTTLDays(ch string) []int {
	if ch == ChannelAPI {
		return []int{30, 90, 180, 365}
	}
	return []int{7, 30, 90}
}

func validTTL(ch string, days int) bool {
	for _, d := range TokenTTLDays(ch) {
		if d == days {
			return true
		}
	}
	return false
}

func ttlList(ch string) string {
	d := TokenTTLDays(ch)
	parts := make([]string, len(d))
	for i, n := range d {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " or " + parts[len(parts)-1]
}

const (
	// TokenPrefix starts every personal token and TeamTokenPrefix every
	// team token, so each is recognised (and found by secret scanners)
	// wherever it is pasted.
	TokenPrefix     = "inv_pat_"
	TeamTokenPrefix = "inv_tok_"
	// maxActiveTokens is the most live tokens one user may hold, and
	// maxTeamTokens the most live team tokens of one team.
	maxActiveTokens = 10
	maxTeamTokens   = 20
	maxTokenLabel   = 100
)

// Unauthorized is a 401.
func Unauthorized(format string, args ...any) *Error {
	return Errorf(http.StatusUnauthorized, format, args...)
}

// --- grants ------------------------------------------------------------------

// GrantInput is what an admin sets on a team for a channel.
type GrantInput struct {
	Permissions []string `json:"permissions"`
	Enabled     bool     `json:"enabled"`
	MaxTTLDays  int      `json:"max_ttl_days"`
}

func badChannel(ch string) error { return Invalid("Unknown channel %q", ch) }

// GetTeamGrant returns a team's grant for a channel; without one it is a
// disabled, empty grant.
func (c *Core) GetTeamGrant(team, ch string) (*models.TeamGrant, error) {
	if !ValidChannel(ch) {
		return nil, badChannel(ch)
	}
	var g models.TeamGrant
	err := c.q.GetTeamGrant.Get(&g, team, ch)
	if err == nil {
		return &g, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if _, err := c.GetTeam(team); err != nil {
		return nil, err
	}
	return &models.TeamGrant{TeamID: team, Channel: ch, Permissions: pq.StringArray{}, MaxTTLDays: TokenTTLDays(ch)[1]}, nil
}

// QueryTeamGrants returns the grants that have been set for a channel ("" =
// both).
func (c *Core) QueryTeamGrants(ch string) ([]models.TeamGrant, error) {
	if ch != "" && !ValidChannel(ch) {
		return nil, badChannel(ch)
	}
	out := []models.TeamGrant{}
	return out, c.q.QueryTeamGrants.Select(&out, ch)
}

// SetTeamGrant sets a team's grant for a channel; by is the admin (0 for
// none). Tokens already made keep their permissions, but every call is
// checked against the grant as it is now, so narrowing or disabling a grant
// takes effect at once.
func (c *Core) SetTeamGrant(by int64, team, ch string, in GrantInput) (r0 *models.TeamGrant, err error) {
	t := c.trackKey("grant", "set_team_grant", team, ch)
	defer func() { t.done(err) }()
	if !ValidChannel(ch) {
		return nil, badChannel(ch)
	}
	perms, err := cleanPerms(ch, in.Permissions)
	if err != nil {
		return nil, err
	}
	if in.MaxTTLDays == 0 {
		in.MaxTTLDays = TokenTTLDays(ch)[1]
	}
	if !validTTL(ch, in.MaxTTLDays) {
		return nil, Invalid("The longest token lifetime must be %s days", ttlList(ch))
	}
	if in.Enabled && len(perms) == 0 {
		return nil, Invalid("Choose at least one permission, or turn %s access off", channelName(ch))
	}
	var who *int64
	if by != 0 {
		who = &by
	}
	var g models.TeamGrant
	if err := c.q.UpsertTeamGrant.Get(&g, team, ch, pq.StringArray(perms), in.Enabled, in.MaxTTLDays, who, c.now()); err != nil {
		if isForeignKeyViolation(err) {
			return nil, NotFound("Team")
		}
		return nil, err
	}
	return &g, nil
}

// MintableGrants returns the enabled MCP grants of the teams u may make
// personal tokens for: any team for an admin, the teams they manage for a
// manager.
func (c *Core) MintableGrants(u *models.User) ([]models.TeamGrant, error) {
	all, err := c.QueryTeamGrants(ChannelMCP)
	if err != nil {
		return nil, err
	}
	out := []models.TeamGrant{}
	for _, g := range all {
		if g.Enabled && len(g.Permissions) > 0 && inChargeOf(u, g.TeamID) {
			out = append(out, g)
		}
	}
	return out, nil
}

// inChargeOf reports whether u may act for a team through a token: an
// enabled admin, or an enabled manager of that team.
func inChargeOf(u *models.User, team string) bool {
	if u == nil || !u.Enabled {
		return false
	}
	if u.HasRole(models.RoleAdmin) {
		return true
	}
	return u.HasRole(models.RoleManager) && in(u.Teams, team)
}

// --- tokens ------------------------------------------------------------------

// TokenInput is what is asked for when making a token.
type TokenInput struct {
	Label       string   `json:"label"`
	Team        string   `json:"team"`
	Permissions []string `json:"permissions"`
	TTLDays     int      `json:"ttl_days"`
}

// checkTokenInput checks a token request against its team's grant for the
// channel, and returns the label, the team and the permissions to keep.
func (c *Core) checkTokenInput(ch string, in TokenInput) (string, string, []string, *models.TeamGrant, error) {
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return "", "", nil, nil, Invalid("Give the token a name")
	}
	if len([]rune(label)) > maxTokenLabel {
		return "", "", nil, nil, Invalid("The token name must be at most %d characters", maxTokenLabel)
	}
	team := strings.TrimSpace(in.Team)
	if team == "" {
		return "", "", nil, nil, Invalid("Choose a team")
	}
	g, err := c.GetTeamGrant(team, ch)
	if err != nil {
		return "", "", nil, nil, err
	}
	if !g.Enabled || len(g.Permissions) == 0 {
		return "", "", nil, nil, Forbidden("The team %s has no %s access", team, channelName(ch))
	}
	perms, err := cleanPerms(ch, in.Permissions)
	if err != nil {
		return "", "", nil, nil, err
	}
	if len(perms) == 0 {
		return "", "", nil, nil, Invalid("Choose at least one permission")
	}
	allowed := expandPerms(g.Permissions)
	for _, p := range perms {
		if !allowed[p] {
			return "", "", nil, nil, Forbidden("The team %s does not grant %s", team, p)
		}
	}
	if !validTTL(ch, in.TTLDays) {
		return "", "", nil, nil, Invalid("A token lasts %s days", ttlList(ch))
	}
	if in.TTLDays > g.MaxTTLDays {
		return "", "", nil, nil, Invalid("Tokens for the team %s last at most %d days", team, g.MaxTTLDays)
	}
	return label, team, perms, g, nil
}

// CreateToken makes a personal MCP token for u. The token is returned once
// and never kept.
func (c *Core) CreateToken(u *models.User, in TokenInput) (string, *models.APIToken, error) {
	if team := strings.TrimSpace(in.Team); team != "" && !inChargeOf(u, team) {
		return "", nil, Forbidden("You do not manage the team %s", team)
	}
	label, team, perms, _, err := c.checkTokenInput(ChannelMCP, in)
	if err != nil {
		return "", nil, err
	}
	var n int
	if err := c.q.CountActiveAPITokens.Get(&n, u.ID, c.now()); err != nil {
		return "", nil, err
	}
	if n >= maxActiveTokens {
		return "", nil, Conflict("You already have %d tokens. Revoke one first", maxActiveTokens)
	}
	return c.insertToken(TokenPersonal, ChannelMCP, TokenPrefix, &u.ID, u.ID, team, label, perms, in.TTLDays)
}

// CreateTeamToken makes a team's integration token for the REST API. Only
// an admin makes one. The token is returned once and never kept.
func (c *Core) CreateTeamToken(admin *models.User, in TokenInput) (string, *models.APIToken, error) {
	if admin == nil || !admin.Enabled || !admin.HasRole(models.RoleAdmin) {
		return "", nil, Forbidden("")
	}
	label, team, perms, _, err := c.checkTokenInput(ChannelAPI, in)
	if err != nil {
		return "", nil, err
	}
	var n int
	if err := c.q.CountActiveTeamTokens.Get(&n, team, c.now()); err != nil {
		return "", nil, err
	}
	if n >= maxTeamTokens {
		return "", nil, Conflict("The team %s already has %d tokens. Revoke one first", team, maxTeamTokens)
	}
	return c.insertToken(TokenTeam, ChannelAPI, TeamTokenPrefix, nil, admin.ID, team, label, perms, in.TTLDays)
}

func (c *Core) insertToken(kind, ch, prefix string, user *int64, by int64, team, label string, perms []string, days int) (string, *models.APIToken, error) {
	now := c.now()
	raw := prefix + NewToken()
	id := NewID(16)
	if _, err := c.q.InsertAPIToken.Exec(id, kind, ch, user, by, team, label, HashToken(raw), raw[len(raw)-4:],
		pq.StringArray(perms), now.Add(time.Duration(days)*24*time.Hour), now); err != nil {
		if isForeignKeyViolation(err) {
			return "", nil, NotFound("Team")
		}
		return "", nil, err
	}
	action := "create_token"
	if kind == TokenTeam {
		action = "create_team_token"
	}
	tr := c.track("token", action, "")
	tr.setID(id)
	tr.done(nil)
	t, err := c.getToken(id)
	if err != nil {
		return "", nil, err
	}
	return raw, t, nil
}

func (c *Core) getToken(id string) (*models.APIToken, error) {
	var t models.APIToken
	if err := c.q.GetAPIToken.Get(&t, id); err != nil {
		return nil, notFoundOr(err, "Token")
	}
	return &t, nil
}

// TokenFilter narrows a token list.
type TokenFilter struct {
	// UserID is the owner; 0 lists everyone's.
	UserID int64
	// Kind is personal or team ("" = both).
	Kind string
	// Team is the one team whose tokens to list ("" = every team).
	Team string
	// All includes revoked and expired tokens.
	All bool
	// Search matches the label, the user's email or the team.
	Search        string
	Offset, Limit int
}

// QueryTokens lists tokens, newest first.
func (c *Core) QueryTokens(f TokenFilter) ([]models.APIToken, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	if f.Kind != "" && f.Kind != TokenPersonal && f.Kind != TokenTeam {
		return nil, 0, Invalid("Unknown token kind %q", f.Kind)
	}
	out := []models.APIToken{}
	if err := c.q.QueryAPITokens.Select(&out, f.UserID, f.All, c.now(), f.Offset, f.Limit, strings.TrimSpace(f.Search), f.Kind, f.Team); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// RevokeToken revokes a personal token of u's own, or any token when u is
// an admin.
func (c *Core) RevokeToken(u *models.User, id string) error {
	t, err := c.getToken(id)
	if err != nil {
		return err
	}
	own := t.UserID != nil && *t.UserID == u.ID
	if !own && !u.HasRole(models.RoleAdmin) {
		return NotFound("Token")
	}
	if t.RevokedAt != nil {
		return nil
	}
	tr := c.track("token", "revoke_token", id)
	_, err = c.q.RevokeAPIToken.Exec(id, u.ID, c.now())
	tr.done(err)
	return err
}

// RevokeUserTokens revokes every personal token of a user, as when their
// password changes. by is who did it, 0 for the system.
func (c *Core) RevokeUserTokens(userID, by int64) error {
	var who *int64
	if by != 0 {
		who = &by
	}
	_, err := c.q.RevokeUserAPITokens.Exec(userID, who, c.now())
	return err
}

// Caller is who is calling with a token, and what they may do now.
type Caller struct {
	// User is the owner of a personal token; nil for a team token.
	User  *models.User
	Token *models.APIToken
	// Perms are the token's permissions that its team's grant still
	// allows, with the reads their writes imply.
	Perms map[string]bool
}

// Can reports whether the caller holds a permission.
func (cl *Caller) Can(perm string) bool { return cl != nil && cl.Perms[perm] }

// Team is the team the caller's token is bound to.
func (cl *Caller) Team() string { return cl.Token.TeamID }

// UserID is the owner of a personal token, 0 for a team token.
func (cl *Caller) UserID() int64 {
	if cl.User == nil {
		return 0
	}
	return cl.User.ID
}

// Scope is the strict scope the caller works in: its team.
func (cl *Caller) Scope() Scope { return TeamScope(cl.Team(), cl.UserID()) }

// AuthenticateToken checks a raw token for a channel and works out what its
// caller may do now. ip is recorded as where the token was last used.
func (c *Core) AuthenticateToken(raw, ch, ip string) (*Caller, error) {
	bad := Unauthorized("Invalid or expired token")
	prefix := TokenPrefix
	if ch == ChannelAPI {
		prefix = TeamTokenPrefix
	}
	if len(raw) > 128 || !strings.HasPrefix(raw, prefix) {
		if strings.HasPrefix(raw, TokenPrefix) || strings.HasPrefix(raw, TeamTokenPrefix) {
			return nil, Unauthorized("This token is not for %s; make one for it", channelName(ch))
		}
		return nil, bad
	}
	var t models.APIToken
	if err := c.q.GetAPITokenByHash.Get(&t, HashToken(raw)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, bad
		}
		return nil, err
	}
	now := c.now()
	if !t.Active(now) || t.Channel != ch {
		return nil, bad
	}
	var u *models.User
	if t.Kind == TokenPersonal {
		if t.UserID == nil {
			return nil, bad
		}
		var err error
		if u, err = c.GetUser(*t.UserID); err != nil {
			if ErrCode(err) == http.StatusNotFound {
				return nil, bad
			}
			return nil, err
		}
		if !u.Enabled {
			return nil, bad
		}
		if !inChargeOf(u, t.TeamID) {
			return nil, Forbidden("You no longer manage the team %s", t.TeamID)
		}
	}
	g, err := c.GetTeamGrant(t.TeamID, ch)
	if err != nil {
		if ErrCode(err) == http.StatusNotFound {
			return nil, Forbidden("The team %s no longer exists", t.TeamID)
		}
		return nil, err
	}
	if !g.Enabled {
		return nil, Forbidden("%s access is off for the team %s", channelName(ch), t.TeamID)
	}
	granted := expandPerms(g.Permissions)
	perms := map[string]bool{}
	for p := range expandPerms(t.Permissions) {
		if granted[p] && offered(ch, p) {
			perms[p] = true
		}
	}
	// Evaluating needs a person with an evaluating role still.
	if u == nil || !u.HasRole(models.RoleEvaluator, models.RoleManager, models.RoleAdmin) {
		delete(perms, PermEvaluationsRead)
		delete(perms, PermEvaluationsWrite)
	}
	if len(perms) == 0 {
		return nil, Forbidden("This token has no permission its team still grants")
	}
	if _, err := c.q.TouchAPIToken.Exec(t.ID, ip, now); err != nil {
		return nil, err
	}
	return &Caller{User: u, Token: &t, Perms: perms}, nil
}

// SubmissionInTeam checks that a submission belongs to an exam of team. A
// submission of another team, or of none, is not found, so a token cannot
// learn that it exists.
func (c *Core) SubmissionInTeam(id, team string) error {
	t, err := c.submissionTeam(id)
	if err != nil {
		return err
	}
	if t == nil || *t != team {
		return NotFound("Exam submission")
	}
	return nil
}

// --- audit -------------------------------------------------------------------

// AuditInput is one call to record.
type AuditInput struct {
	UserID  int64
	TokenID string
	Team    string
	Channel string
	Action  string
	Target  string
	Outcome string
	IP      string
	// RequestID joins the call to the changes it made.
	RequestID string
}

// Audit records a call made with a token.
func (c *Core) Audit(in AuditInput) error {
	var uid *int64
	if in.UserID != 0 {
		uid = &in.UserID
	}
	var tid *string
	if in.TokenID != "" {
		tid = &in.TokenID
	}
	if len(in.Target) > 200 {
		in.Target = in.Target[:200]
	}
	_, err := c.q.InsertAudit.Exec(c.now(), uid, tid, in.Team, in.Channel, in.Action, in.Target, in.Outcome, in.IP, in.RequestID)
	return err
}

// AuditFilter narrows the audit log.
type AuditFilter struct {
	UserID  int64
	TokenID string
	Outcome string
	Channel string
	// Search matches the user's email, the token's label, the action or
	// what it was on.
	Search        string
	Offset, Limit int
}

// QueryAudit lists the audit log, newest first.
func (c *Core) QueryAudit(f AuditFilter) ([]models.AuditEntry, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	out := []models.AuditEntry{}
	if err := c.q.QueryAudit.Select(&out, f.UserID, f.TokenID, f.Outcome, f.Offset, f.Limit, strings.TrimSpace(f.Search), f.Channel); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}
