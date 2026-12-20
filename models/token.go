package models

import (
	"time"

	"github.com/lib/pq"
)

// TeamGrant is what a team's tokens of one channel (mcp or api) may do.
type TeamGrant struct {
	TeamID      string         `db:"team_id" json:"team_id"`
	Channel     string         `db:"channel" json:"channel"`
	Permissions pq.StringArray `db:"permissions" json:"permissions"`
	Enabled     bool           `db:"enabled" json:"enabled"`
	MaxTTLDays  int            `db:"max_ttl_days" json:"max_ttl_days"`
	UpdatedAt   time.Time      `db:"updated_at" json:"updated_at"`
}

// APIToken is an API token: personal (a user's, for MCP) or the team's
// own (for the REST API, no user). The token itself is never kept: only
// its hash, and Hint, its last four characters, to tell tokens apart.
type APIToken struct {
	ID             string         `db:"id" json:"id"`
	Kind           string         `db:"kind" json:"kind"`
	Channel        string         `db:"channel" json:"channel"`
	UserID         *int64         `db:"user_id" json:"user_id"`
	UserEmail      string         `db:"user_email" json:"user"`
	CreatedByEmail string         `db:"created_by_email" json:"created_by"`
	TeamID         string         `db:"team_id" json:"team_id"`
	Label          string         `db:"label" json:"label"`
	Hint           string         `db:"hint" json:"hint"`
	Permissions    pq.StringArray `db:"permissions" json:"permissions"`
	ExpiresAt      time.Time      `db:"expires_at" json:"expires_at"`
	CreatedAt      time.Time      `db:"created_at" json:"created_at"`
	LastUsedAt     *time.Time     `db:"last_used_at" json:"last_used_at"`
	LastUsedIP     string         `db:"last_used_ip" json:"last_used_ip"`
	RevokedAt      *time.Time     `db:"revoked_at" json:"revoked_at"`

	// Total is the unpaginated row count, set by list queries.
	Total int `db:"total" json:"-"`
}

// Active reports whether the token is neither revoked nor expired at now.
func (t *APIToken) Active(now time.Time) bool {
	return t.RevokedAt == nil && now.Before(t.ExpiresAt)
}

// AuditEntry is one call made with an API token.
type AuditEntry struct {
	ID         int64     `db:"id" json:"id"`
	At         time.Time `db:"at" json:"at"`
	UserID     *int64    `db:"user_id" json:"user_id"`
	UserEmail  string    `db:"user_email" json:"user"`
	TokenID    string    `db:"token_id" json:"token_id"`
	TokenLabel string    `db:"token_label" json:"token_label"`
	TeamID     string    `db:"team_id" json:"team_id"`
	Channel    string    `db:"channel" json:"channel"`
	Action     string    `db:"action" json:"action"`
	Target     string    `db:"target" json:"target"`
	Outcome    string    `db:"outcome" json:"outcome"`
	IP         string    `db:"ip" json:"ip"`

	Total int `db:"total" json:"-"`
}

// Audit outcomes.
const (
	AuditOK     = "ok"
	AuditDenied = "denied"
	AuditError  = "error"
)
