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

	// Partners.
	InsertPartner     *sqlx.Stmt `query:"insert-partner"`
	UpdatePartner     *sqlx.Stmt `query:"update-partner"`
	GetPartner        *sqlx.Stmt `query:"get-partner"`
	QueryPartners     *sqlx.Stmt `query:"query-partners"`
	DeletePartner     *sqlx.Stmt `query:"delete-partner"`
	GetPartnerUserIDs *sqlx.Stmt `query:"get-partner-user-ids"`
	AddPartnerUser    *sqlx.Stmt `query:"add-partner-user"`
	RemovePartnerUser *sqlx.Stmt `query:"remove-partner-user"`

	// Question categories.
	InsertCategory  *sqlx.Stmt `query:"insert-category"`
	GetCategory     *sqlx.Stmt `query:"get-category"`
	QueryCategories *sqlx.Stmt `query:"query-categories"`
	UpdateCategory  *sqlx.Stmt `query:"update-category"`
	DeleteCategory  *sqlx.Stmt `query:"delete-category"`

	// Questions.
	InsertQuestion         *sqlx.NamedStmt `query:"insert-question"`
	UpdateQuestion         *sqlx.NamedStmt `query:"update-question"`
	GetQuestion            *sqlx.Stmt      `query:"get-question"`
	QueryCategoryQuestions *sqlx.Stmt      `query:"query-category-questions"`
	DeleteQuestion         *sqlx.Stmt      `query:"delete-question"`
	GetHelpQuiz            *sqlx.Stmt      `query:"get-help-quiz"`
	DeleteHelpQuiz         *sqlx.Stmt      `query:"delete-help-quiz"`
	InsertHelpQuiz         *sqlx.Stmt      `query:"insert-help-quiz"`
	PickQuestionIDs        *sqlx.Stmt      `query:"pick-question-ids"`
	QueryCategoryBreakdown *sqlx.Stmt      `query:"query-category-breakdown"`

	// Exams.
	InsertExam                 *sqlx.NamedStmt `query:"insert-exam"`
	UpdateExam                 *sqlx.NamedStmt `query:"update-exam"`
	GetExam                    *sqlx.Stmt      `query:"get-exam"`
	ExamIDExists               *sqlx.Stmt      `query:"exam-id-exists"`
	QueryExams                 *sqlx.Stmt      `query:"query-exams"`
	DeleteExam                 *sqlx.Stmt      `query:"delete-exam"`
	GetExamCategorySettings    *sqlx.Stmt      `query:"get-exam-category-settings"`
	DeleteExamCategorySettings *sqlx.Stmt      `query:"delete-exam-category-settings"`
	InsertExamCategorySetting  *sqlx.Stmt      `query:"insert-exam-category-setting"`
	GetExamQuestions           *sqlx.Stmt      `query:"get-exam-questions"`
	DeleteExamQuestions        *sqlx.Stmt      `query:"delete-exam-questions"`
	InsertExamQuestion         *sqlx.Stmt      `query:"insert-exam-question"`
	DeleteExamQuestion         *sqlx.Stmt      `query:"delete-exam-question"`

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
