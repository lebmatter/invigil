package core

import (
	"bytes"
	"html/template"
	"strings"
	texttemplate "text/template"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Email template ids.
const (
	TplSetPassword    = "set-password"
	TplResetPassword  = "reset-password"
	TplExamAssignment = "exam-assignment"
	TplCertificate    = "certificate"
)

const maxMailAttempts = 5

// DefaultEmailTemplates are installed on first run and editable afterwards.
// Subjects are text templates; bodies are HTML templates (auto-escaped).
var DefaultEmailTemplates = []models.EmailTemplate{
	{
		ID:      TplSetPassword,
		Subject: "Set up your {{ .SiteName }} account",
		Body: `<p>Hello {{ .Name }},</p>
<p>An account has been created for you on {{ .SiteName }}.</p>
<p><a href="{{ .Link }}">Set your password</a> to sign in. This link is valid for {{ .ValidFor }}.</p>`,
	},
	{
		ID:      TplResetPassword,
		Subject: "Reset your {{ .SiteName }} password",
		Body: `<p>Hello {{ .Name }},</p>
<p>We received a request to reset your password.</p>
<p><a href="{{ .Link }}">Choose a new password</a>. This link is valid for {{ .ValidFor }}.</p>
<p>If you did not ask for this, you can ignore this email.</p>`,
	},
	{
		ID:      TplExamAssignment,
		Subject: "You have an upcoming exam: {{ .ExamName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>You have been registered for <strong>{{ .ExamName }}</strong>.</p>
<p>Date: {{ .ExamDate }}<br>Time: {{ .ExamTime }}</p>
{{ if .SetPasswordLink }}<p>This is a new account. <a href="{{ .SetPasswordLink }}">Set your password</a> before the exam.</p>{{ end }}
<p><a href="{{ .LoginLink }}">Sign in</a> to see your exams.</p>`,
	},
	{
		ID:      TplCertificate,
		Subject: "Your certificate for {{ .ExamName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>Congratulations on passing <strong>{{ .ExamName }}</strong>.</p>
<p><a href="{{ .Link }}">View your certificate</a>.</p>`,
	},
}

// InstallDefaultEmailTemplates inserts the default templates that are missing.
// Existing (possibly edited) templates are not overwritten.
func (c *Core) InstallDefaultEmailTemplates() error {
	for _, t := range DefaultEmailTemplates {
		if _, err := c.q.InsertEmailTemplateDefault.Exec(t.ID, t.Subject, t.Body); err != nil {
			return err
		}
	}
	return nil
}

// GetEmailTemplates lists all email templates.
func (c *Core) GetEmailTemplates() ([]models.EmailTemplate, error) {
	out := []models.EmailTemplate{}
	err := c.q.QueryEmailTemplates.Select(&out)
	return out, err
}

// SaveEmailTemplate updates a template after checking that it parses.
func (c *Core) SaveEmailTemplate(t models.EmailTemplate) error {
	if strings.TrimSpace(t.ID) == "" || strings.TrimSpace(t.Subject) == "" || strings.TrimSpace(t.Body) == "" {
		return Invalid("Template id, subject and body are required")
	}
	if _, err := texttemplate.New("s").Parse(t.Subject); err != nil {
		return Invalid("Subject template error: %v", err)
	}
	if _, err := template.New("b").Parse(t.Body); err != nil {
		return Invalid("Body template error: %v", err)
	}
	_, err := c.q.UpsertEmailTemplate.Exec(t.ID, t.Subject, t.Body)
	return err
}

// RenderEmail renders a stored template with data into a subject and HTML body.
func (c *Core) RenderEmail(id string, data map[string]any) (subject, body string, err error) {
	var t models.EmailTemplate
	if err := c.q.GetEmailTemplate.Get(&t, id); err != nil {
		return "", "", notFoundOr(err, "Email template")
	}
	st, err := texttemplate.New("s").Option("missingkey=zero").Parse(t.Subject)
	if err != nil {
		return "", "", err
	}
	bt, err := template.New("b").Option("missingkey=zero").Parse(t.Body)
	if err != nil {
		return "", "", err
	}
	var sb, bb bytes.Buffer
	if err := st.Execute(&sb, data); err != nil {
		return "", "", err
	}
	if err := bt.Execute(&bb, data); err != nil {
		return "", "", err
	}
	// A subject must be a single header line.
	subject = strings.Join(strings.Fields(sb.String()), " ")
	return subject, bb.String(), nil
}

// QueueEmail puts a mail in the outbox. The mailer worker delivers it.
func (c *Core) QueueEmail(to, subject, body string) (int64, error) {
	to, err := NormalizeEmail(to)
	if err != nil {
		return 0, err
	}
	var id int64
	err = c.q.InsertOutbox.Get(&id, to, subject, body)
	return id, err
}

// QueueTemplate renders a template and queues it.
func (c *Core) QueueTemplate(id, to string, data map[string]any) (int64, error) {
	subject, body, err := c.RenderEmail(id, data)
	if err != nil {
		return 0, err
	}
	return c.QueueEmail(to, subject, body)
}

// GetOutboxMail returns a queued mail by id.
func (c *Core) GetOutboxMail(id int64) (*models.OutboxMail, error) {
	var m models.OutboxMail
	if err := c.q.GetOutbox.Get(&m, id); err != nil {
		return nil, notFoundOr(err, "Mail")
	}
	return &m, nil
}

// ProcessOutbox sends up to batch pending mails with send. A mail that fails
// is retried on later calls until it has failed maxMailAttempts times.
func (c *Core) ProcessOutbox(batch int, send func(models.OutboxMail) error) (sent, failed int, err error) {
	tx, err := c.db.Beginx()
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()

	var mails []models.OutboxMail
	if err := tx.Stmtx(c.q.NextOutbox).Select(&mails, batch); err != nil {
		return 0, 0, err
	}
	for _, m := range mails {
		if serr := send(m); serr != nil {
			failed++
			msg := serr.Error()
			if len(msg) > 500 {
				msg = msg[:500]
			}
			if _, err := tx.Stmtx(c.q.MarkOutboxFailed).Exec(m.ID, msg, maxMailAttempts); err != nil {
				return sent, failed, err
			}
			continue
		}
		sent++
		if _, err := tx.Stmtx(c.q.MarkOutboxSent).Exec(m.ID); err != nil {
			return sent, failed, err
		}
	}
	return sent, failed, tx.Commit()
}

// PasswordLinkTTL values for the two kinds of set-password email.
const (
	InviteLinkTTL = 7 * 24 * time.Hour
	ResetLinkTTL  = time.Hour
)

// SendPasswordLink emails the user a single-use link to set a password.
// invite selects the welcome wording and the longer validity.
func (c *Core) SendPasswordLink(u *models.User, siteName string, invite bool) error {
	ttl, tpl, validFor := ResetLinkTTL, TplResetPassword, "1 hour"
	if invite {
		ttl, tpl, validFor = InviteLinkTTL, TplSetPassword, "7 days"
	}
	token, err := c.CreatePasswordToken(u.ID, ttl)
	if err != nil {
		return err
	}
	_, err = c.QueueTemplate(tpl, u.Email, map[string]any{
		"SiteName": siteName,
		"Name":     u.FullName,
		"Link":     c.opt.RootURL + "/set-password?token=" + token,
		"ValidFor": validFor,
	})
	return err
}
