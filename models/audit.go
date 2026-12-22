package models

import (
	"encoding/json"
	"time"
)

// Kinds of audit log rows.
const (
	// AuditCall is a call made with an API token: every read, and every
	// call that was denied or failed. A successful change is a change row.
	AuditCall = "call"
	// AuditChange is a change, with the fields it changed.
	AuditChange = "change"
	// AuditAccess is a sensitive read: an export, a recording watched.
	AuditAccess = "access"
)

// AuditRow is one row of the audit log as a viewer sees it: people are
// named only as the viewer may see them, and the address only for admins.
type AuditRow struct {
	ID        int64     `db:"id" json:"id"`
	At        time.Time `db:"at" json:"at"`
	Kind      string    `db:"kind" json:"kind"`
	Channel   string    `db:"channel" json:"channel"`
	Action    string    `db:"action" json:"action"`
	Outcome   string    `db:"outcome" json:"outcome"`
	Entity    string    `db:"entity" json:"entity"`
	EntityID  string    `db:"entity_id" json:"entity_id"`
	Target    string    `db:"target" json:"target"`
	RequestID string    `db:"request_id" json:"request_id"`

	// Who: a user, a token (a personal token also has its user), or
	// neither for the system itself.
	ActorID    *int64 `db:"actor_id" json:"actor_id"`
	ActorEmail string `db:"actor_email" json:"actor_email"`
	ActorName  string `db:"actor_name" json:"actor_name"`
	TokenID    string `db:"token_id" json:"token_id"`
	TokenLabel string `db:"token_label" json:"token_label"`

	// The person the row is about, when it is about one: the user changed,
	// or the candidate of an attempt.
	SubjectID    *int64 `db:"subject_id" json:"subject_id"`
	SubjectEmail string `db:"subject_email" json:"subject_email"`
	SubjectName  string `db:"subject_name" json:"subject_name"`

	Team    string `db:"owner_team" json:"team"`
	Partner string `db:"owner_partner" json:"partner"`
	IP      string `db:"ip" json:"ip,omitempty"`

	Changes json.RawMessage `db:"changes" json:"changes"`
	Meta    json.RawMessage `db:"meta" json:"meta"`
}
