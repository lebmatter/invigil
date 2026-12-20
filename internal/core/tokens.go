package core

import (
	"database/sql"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// MCP access.
//
// An admin grants a set of permissions to an exam team. The managers of
// that team (and admins) may then make personal API tokens for that team,
// each holding some of the grant's permissions and lasting at most the
// grant's longest lifetime. Every call made with a token is checked again:
// the token must be live, its user enabled and still in charge of the team,
// the grant still enabled, and the call's permission in both the token and
// the grant. What a token may then touch is narrowed further by its Scope,
// which is the team alone (see MCPScope).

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
	PermPIIRead          = "pii:read"
)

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
	{PermPIIRead, "See candidates' names and emails (masked otherwise)"},
}

// PermissionNames lists every permission's name, in catalogue order.
func PermissionNames() []string {
	out := make([]string, len(Permissions))
	for i, p := range Permissions {
		out[i] = p.Name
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

// cleanPerms validates permissions and returns them deduplicated, in
// catalogue order.
func cleanPerms(perms []string) ([]string, error) {
	seen := map[string]bool{}
	out := []string{}
	for _, p := range perms {
		p = strings.TrimSpace(p)
		if !ValidPermission(p) {
			return nil, Invalid("Unknown permission %q", p)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Slice(out, func(i, j int) bool { return permIndex[out[i]] < permIndex[out[j]] })
	return out, nil
}

// TokenTTLDays are the lifetimes a token may have, and a grant's longest.
var TokenTTLDays = []int{7, 30, 90}

func validTTL(days int) bool {
	for _, d := range TokenTTLDays {
		if d == days {
			return true
		}
	}
	return false
}

const (
	// TokenPrefix starts every API token, so it is recognised (and found
	// by secret scanners) wherever it is pasted.
	TokenPrefix = "inv_pat_"
	// maxActiveTokens is the most live tokens one user may hold.
	maxActiveTokens = 10
	maxTokenLabel   = 100
)

// Unauthorized is a 401.
func Unauthorized(format string, args ...any) *Error {
	return Errorf(http.StatusUnauthorized, format, args...)
}

// --- grants ------------------------------------------------------------------

// GrantInput is what an admin sets on a team.
type GrantInput struct {
	Permissions []string `json:"permissions"`
	Enabled     bool     `json:"enabled"`
	MaxTTLDays  int      `json:"max_ttl_days"`
}

// GetMCPGrant returns a team's grant; a team without one gets a disabled,
// empty grant.
func (c *Core) GetMCPGrant(team string) (*models.MCPGrant, error) {
	var g models.MCPGrant
	err := c.q.GetMCPGrant.Get(&g, team)
	if err == nil {
		return &g, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if _, err := c.GetTeam(team); err != nil {
		return nil, err
	}
	return &models.MCPGrant{TeamID: team, Permissions: pq.StringArray{}, MaxTTLDays: 30}, nil
}

// QueryMCPGrants returns every team's grant that has been set.
func (c *Core) QueryMCPGrants() ([]models.MCPGrant, error) {
	out := []models.MCPGrant{}
	return out, c.q.QueryMCPGrants.Select(&out)
}

// SetMCPGrant sets a team's grant; by is the admin (0 for none). Tokens already made keep their
// permissions, but every call is checked against the grant as it is now,
// so narrowing or disabling a grant takes effect at once.
func (c *Core) SetMCPGrant(by int64, team string, in GrantInput) (*models.MCPGrant, error) {
	perms, err := cleanPerms(in.Permissions)
	if err != nil {
		return nil, err
	}
	if in.MaxTTLDays == 0 {
		in.MaxTTLDays = 30
	}
	if !validTTL(in.MaxTTLDays) {
		return nil, Invalid("The longest token lifetime must be 7, 30 or 90 days")
	}
	if in.Enabled && len(perms) == 0 {
		return nil, Invalid("Choose at least one permission, or turn MCP access off")
	}
	var who *int64
	if by != 0 {
		who = &by
	}
	var g models.MCPGrant
	if err := c.q.UpsertMCPGrant.Get(&g, team, pq.StringArray(perms), in.Enabled, in.MaxTTLDays, who, c.now()); err != nil {
		if isForeignKeyViolation(err) {
			return nil, NotFound("Team")
		}
		return nil, err
	}
	return &g, nil
}

// MintableGrants returns the enabled grants of the teams u may make tokens
// for: any team for an admin, the teams they manage for a manager.
func (c *Core) MintableGrants(u *models.User) ([]models.MCPGrant, error) {
	all, err := c.QueryMCPGrants()
	if err != nil {
		return nil, err
	}
	out := []models.MCPGrant{}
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

// TokenInput is what a user asks for when making a token.
type TokenInput struct {
	Label       string   `json:"label"`
	Team        string   `json:"team"`
	Permissions []string `json:"permissions"`
	TTLDays     int      `json:"ttl_days"`
}

// CreateToken makes an API token for u. The token is returned once and
// never kept.
func (c *Core) CreateToken(u *models.User, in TokenInput) (string, *models.APIToken, error) {
	label := strings.TrimSpace(in.Label)
	if label == "" {
		return "", nil, Invalid("Give the token a name")
	}
	if len([]rune(label)) > maxTokenLabel {
		return "", nil, Invalid("The token name must be at most %d characters", maxTokenLabel)
	}
	team := strings.TrimSpace(in.Team)
	if team == "" {
		return "", nil, Invalid("Choose a team")
	}
	if !inChargeOf(u, team) {
		return "", nil, Forbidden("You do not manage the team %s", team)
	}
	g, err := c.GetMCPGrant(team)
	if err != nil {
		return "", nil, err
	}
	if !g.Enabled || len(g.Permissions) == 0 {
		return "", nil, Forbidden("The team %s has no MCP access", team)
	}
	perms, err := cleanPerms(in.Permissions)
	if err != nil {
		return "", nil, err
	}
	if len(perms) == 0 {
		return "", nil, Invalid("Choose at least one permission")
	}
	allowed := expandPerms(g.Permissions)
	for _, p := range perms {
		if !allowed[p] {
			return "", nil, Forbidden("The team %s does not grant %s", team, p)
		}
	}
	if !validTTL(in.TTLDays) {
		return "", nil, Invalid("A token lasts 7, 30 or 90 days")
	}
	if in.TTLDays > g.MaxTTLDays {
		return "", nil, Invalid("Tokens for the team %s last at most %d days", team, g.MaxTTLDays)
	}

	now := c.now()
	var n int
	if err := c.q.CountActiveAPITokens.Get(&n, u.ID, now); err != nil {
		return "", nil, err
	}
	if n >= maxActiveTokens {
		return "", nil, Conflict("You already have %d tokens. Revoke one first", maxActiveTokens)
	}

	raw := TokenPrefix + NewToken()
	id := NewID(16)
	if _, err := c.q.InsertAPIToken.Exec(id, u.ID, team, label, HashToken(raw), raw[len(raw)-4:],
		pq.StringArray(perms), now.Add(time.Duration(in.TTLDays)*24*time.Hour), now); err != nil {
		if isForeignKeyViolation(err) {
			return "", nil, NotFound("Team")
		}
		return "", nil, err
	}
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
	out := []models.APIToken{}
	if err := c.q.QueryAPITokens.Select(&out, f.UserID, f.All, c.now(), f.Offset, f.Limit, strings.TrimSpace(f.Search)); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// RevokeToken revokes a token of u's own, or anyone's when u is an admin.
func (c *Core) RevokeToken(u *models.User, id string) error {
	t, err := c.getToken(id)
	if err != nil {
		return err
	}
	if t.UserID != u.ID && !u.HasRole(models.RoleAdmin) {
		return NotFound("Token")
	}
	if t.RevokedAt != nil {
		return nil
	}
	_, err = c.q.RevokeAPIToken.Exec(id, u.ID, c.now())
	return err
}

// RevokeUserTokens revokes every token of a user, as when their password
// changes. by is who did it, 0 for the system.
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

// AuthenticateToken checks a raw token and works out what its caller may do
// now. ip is recorded as where the token was last used.
func (c *Core) AuthenticateToken(raw, ip string) (*Caller, error) {
	bad := Unauthorized("Invalid or expired token")
	if !strings.HasPrefix(raw, TokenPrefix) || len(raw) > 128 {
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
	if !t.Active(now) {
		return nil, bad
	}
	u, err := c.GetUser(t.UserID)
	if err != nil {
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
	g, err := c.GetMCPGrant(t.TeamID)
	if err != nil {
		if ErrCode(err) == http.StatusNotFound {
			return nil, Forbidden("The team %s no longer exists", t.TeamID)
		}
		return nil, err
	}
	if !g.Enabled {
		return nil, Forbidden("MCP access is off for the team %s", t.TeamID)
	}
	granted := expandPerms(g.Permissions)
	perms := map[string]bool{}
	for p := range expandPerms(t.Permissions) {
		if granted[p] {
			perms[p] = true
		}
	}
	// Evaluating needs an evaluating role still.
	if !u.HasRole(models.RoleEvaluator, models.RoleManager, models.RoleAdmin) {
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
	_, err := c.q.InsertAudit.Exec(c.now(), uid, tid, in.Team, in.Channel, in.Action, in.Target, in.Outcome, in.IP)
	return err
}

// AuditFilter narrows the audit log.
type AuditFilter struct {
	UserID  int64
	TokenID string
	Outcome string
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
	if err := c.q.QueryAudit.Select(&out, f.UserID, f.TokenID, f.Outcome, f.Offset, f.Limit, strings.TrimSpace(f.Search)); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}
