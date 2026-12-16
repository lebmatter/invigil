package store

import (
	"reflect"

	"github.com/jmoiron/sqlx"
)

// Queries holds one prepared statement per named query in queries.sql.
type Queries struct {
	// Users.
	InsertUser           *sqlx.Stmt `query:"insert-user"`
	GetUser              *sqlx.Stmt `query:"get-user"`
	GetUserByEmail       *sqlx.Stmt `query:"get-user-by-email"`
	GetUserByOIDCSubject *sqlx.Stmt `query:"get-user-by-oidc-subject"`
	QueryUsers           *sqlx.Stmt `query:"query-users"`
	UpdateUserProfile    *sqlx.Stmt `query:"update-user-profile"`
	SetUserEnabled       *sqlx.Stmt `query:"set-user-enabled"`
	SetUserPassword      *sqlx.Stmt `query:"set-user-password"`
	SetUserOIDCSubject   *sqlx.Stmt `query:"set-user-oidc-subject"`
	TouchUserLogin       *sqlx.Stmt `query:"touch-user-login"`
	AddUserRole          *sqlx.Stmt `query:"add-user-role"`
	RemoveUserRole       *sqlx.Stmt `query:"remove-user-role"`
	DeleteUserRoles      *sqlx.Stmt `query:"delete-user-roles"`
	CountUsersWithRole   *sqlx.Stmt `query:"count-users-with-role"`

	// Password tokens.
	InsertPasswordToken      *sqlx.Stmt `query:"insert-password-token"`
	ConsumePasswordToken     *sqlx.Stmt `query:"consume-password-token"`
	PeekPasswordToken        *sqlx.Stmt `query:"peek-password-token"`
	DeleteUserPasswordTokens *sqlx.Stmt `query:"delete-user-password-tokens"`

	// Settings.
	GetSetting *sqlx.Stmt `query:"get-setting"`
	SetSetting *sqlx.Stmt `query:"set-setting"`

	// Email.
	GetEmailTemplate           *sqlx.Stmt `query:"get-email-template"`
	QueryEmailTemplates        *sqlx.Stmt `query:"query-email-templates"`
	UpsertEmailTemplate        *sqlx.Stmt `query:"upsert-email-template"`
	InsertEmailTemplateDefault *sqlx.Stmt `query:"insert-email-template-default"`
	InsertOutbox               *sqlx.Stmt `query:"insert-outbox"`
	NextOutbox                 *sqlx.Stmt `query:"next-outbox"`
	MarkOutboxSent             *sqlx.Stmt `query:"mark-outbox-sent"`
	MarkOutboxFailed           *sqlx.Stmt `query:"mark-outbox-failed"`
	GetOutbox                  *sqlx.Stmt `query:"get-outbox"`

	// names of every query found in queries.sql.
	names map[string]struct{}
}

// Unbound returns the names of queries present in queries.sql that have no
// field in Queries. A non-empty result means dead SQL or a missing field.
func (q *Queries) Unbound() []string {
	bound := map[string]struct{}{}
	t := reflect.TypeOf(*q)
	for i := 0; i < t.NumField(); i++ {
		if tag := t.Field(i).Tag.Get("query"); tag != "" {
			bound[tag] = struct{}{}
		}
	}
	var out []string
	for name := range q.names {
		if _, ok := bound[name]; !ok {
			out = append(out, name)
		}
	}
	return out
}
