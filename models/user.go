// Package models holds the data structures shared across Invigil.
package models

import (
	"time"

	"github.com/lib/pq"
)

// Roles a user can hold.
const (
	RoleAdmin     = "admin"
	RoleManager   = "manager"
	RolePartner   = "partner"
	RoleProctor   = "proctor"
	RoleEvaluator = "evaluator"
	RoleCandidate = "candidate"
)

// AllRoles lists every valid role.
var AllRoles = []string{RoleAdmin, RoleManager, RolePartner, RoleProctor, RoleEvaluator, RoleCandidate}

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool {
	for _, v := range AllRoles {
		if v == r {
			return true
		}
	}
	return false
}

// User is an account. PasswordHash and OIDCSubject never leave the server.
type User struct {
	ID           int64          `db:"id" json:"id"`
	Email        string         `db:"email" json:"email"`
	FirstName    string         `db:"first_name" json:"first_name"`
	LastName     string         `db:"last_name" json:"last_name"`
	FullName     string         `db:"full_name" json:"full_name"`
	PasswordHash string         `db:"password_hash" json:"-"`
	OIDCSubject  string         `db:"oidc_subject" json:"-"`
	Enabled      bool           `db:"enabled" json:"enabled"`
	LastLogin    *time.Time     `db:"last_login" json:"last_login"`
	CreatedAt    time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time      `db:"updated_at" json:"updated_at"`
	Roles        pq.StringArray `db:"roles" json:"roles"`
	PartnerID    string         `db:"partner_id" json:"partner"`
	// Teams are the exam teams the user manages. QuestionTeams and
	// ResultTeams add the teams that share their questions or results
	// with one of those.
	Teams         pq.StringArray `db:"teams" json:"teams"`
	QuestionTeams pq.StringArray `db:"question_teams" json:"-"`
	ResultTeams   pq.StringArray `db:"result_teams" json:"-"`

	// Total is the unpaginated row count, set by list queries.
	Total int `db:"total" json:"-"`
}

// HasRole reports whether the user holds any of the given roles.
func (u *User) HasRole(roles ...string) bool {
	if u == nil {
		return false
	}
	for _, have := range u.Roles {
		for _, want := range roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// IsStaff reports whether the user is an admin or a manager. An admin runs
// the whole installation; what a manager may touch is narrowed by their
// exam teams (see core.Scope).
func (u *User) IsStaff() bool { return u.HasRole(RoleAdmin, RoleManager) }

// Settings are the non-secret, admin-editable application settings.
type Settings struct {
	// AllowedEmailDomains restricts new accounts to these domains. Empty allows any.
	AllowedEmailDomains []string `json:"allowed_email_domains"`
	LinkedinShareText   string   `json:"linkedin_share_text"`
	XShareText          string   `json:"x_share_text"`
	DefaultTextModel    string   `json:"default_text_model"`
	DefaultImageModel   string   `json:"default_image_model"`
}

// EmailTemplate is an editable subject/body pair rendered with Go templates.
type EmailTemplate struct {
	ID      string `db:"id" json:"id"`
	Subject string `db:"subject" json:"subject"`
	Body    string `db:"body" json:"body"`
}

// OutboxMail is a queued email.
type OutboxMail struct {
	ID        int64  `db:"id" json:"id"`
	Recipient string `db:"recipient" json:"recipient"`
	Subject   string `db:"subject" json:"subject"`
	Body      string `db:"body" json:"body"`
	Status    string `db:"status" json:"status"`
	Attempts  int    `db:"attempts" json:"attempts"`
	LastError string `db:"last_error" json:"last_error"`
}
