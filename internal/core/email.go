package core

import (
	"bytes"
	"html/template"
	"sort"
	"strconv"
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
	TplExamReminder   = "exam-reminder"

	TplTrainingAssigned = "training-assigned"
	TplTrainingReminder = "training-reminder"
	TplTrainingOverdue  = "training-overdue"
	TplTrainingDueAgain = "training-due-again"
)

const maxMailAttempts = 5

// DefaultEmailTemplates are installed on first run and editable afterwards.
// Subjects are text templates; bodies are HTML templates (auto-escaped),
// sent inside emailLayout, which styles a.button, .details and .muted.
var DefaultEmailTemplates = []models.EmailTemplate{
	{
		ID:      TplSetPassword,
		Subject: "Set up your {{ .SiteName }} account",
		Body: `<p>Hello {{ .Name }},</p>
<p>An account has been created for you on {{ .SiteName }}. Set a password to sign in.</p>
<p><a class="button" href="{{ .Link }}">Set your password</a></p>
<p class="muted">This link is valid for {{ .ValidFor }}.</p>`,
	},
	{
		ID:      TplResetPassword,
		Subject: "Reset your {{ .SiteName }} password",
		Body: `<p>Hello {{ .Name }},</p>
<p>We received a request to reset your password.</p>
<p><a class="button" href="{{ .Link }}">Choose a new password</a></p>
<p class="muted">This link is valid for {{ .ValidFor }}. If you did not ask for this, you can ignore this email.</p>`,
	},
	{
		ID:      TplExamAssignment,
		Subject: "You have an upcoming exam: {{ .ExamName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>You have been registered for an exam.</p>
<div class="details"><strong>{{ .ExamName }}</strong><br>{{ if .Flexible }}Opens: {{ .ExamDate }}, {{ .ExamTime }}<br>Start it by: {{ .ClosesAt }}{{ else }}Date: {{ .ExamDate }}<br>Time: {{ .ExamTime }}{{ end }}<br>Duration: {{ .Duration }}</div>
{{ if .SetPasswordLink }}<p>This is a new account. <a href="{{ .SetPasswordLink }}">Set your password</a> before the exam.</p>{{ end }}
<p><a class="button" href="{{ .LoginLink }}">Sign in to see your exams</a></p>`,
	},
	{
		ID:      TplExamReminder,
		Subject: "Reminder: {{ .ExamName }} {{ if .Flexible }}opens{{ else }}starts{{ end }} at {{ .ExamTime }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>Your exam {{ if .Flexible }}opens{{ else }}starts{{ end }} in about an hour.</p>
<div class="details"><strong>{{ .ExamName }}</strong><br>{{ if .Flexible }}Opens: {{ .ExamDate }}, {{ .ExamTime }}<br>Start it by: {{ .ClosesAt }}{{ else }}Date: {{ .ExamDate }}<br>Time: {{ .ExamTime }}{{ end }}<br>Duration: {{ .Duration }}</div>
<p>Sign in a few minutes early so you are ready on time.</p>
<p><a class="button" href="{{ .LoginLink }}">Go to your exams</a></p>`,
	},
	{
		ID:      TplTrainingAssigned,
		Subject: "New training: {{ .TrainingName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>A training has been assigned to you.</p>
<div class="details"><strong>{{ .TrainingName }}</strong><br>{{ .Slides }}{{ if .Minutes }}, about {{ .Minutes }} minutes{{ end }}{{ if .DueDate }}<br>Due by: {{ .DueDate }}{{ end }}</div>
<p><a class="button" href="{{ .Link }}">Start the training</a></p>
<p class="muted">You can stop at any time and pick up where you left off.</p>`,
	},
	{
		ID:      TplTrainingReminder,
		Subject: "Reminder: {{ .TrainingName }} is due {{ .DueDate }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>A training assigned to you is due soon and is not complete yet.</p>
<div class="details"><strong>{{ .TrainingName }}</strong><br>Due by: {{ .DueDate }}{{ if .Done }}<br>Done: {{ .Done }}{{ end }}</div>
<p><a class="button" href="{{ .Link }}">{{ if .Done }}Continue{{ else }}Start{{ end }} the training</a></p>`,
	},
	{
		ID:      TplTrainingOverdue,
		Subject: "Overdue: {{ .TrainingName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>A training assigned to you was due on {{ .DueDate }} and is not complete yet. Please complete it as soon as you can.</p>
<div class="details"><strong>{{ .TrainingName }}</strong>{{ if .Done }}<br>Done: {{ .Done }}{{ end }}</div>
<p><a class="button" href="{{ .Link }}">{{ if .Done }}Continue{{ else }}Start{{ end }} the training</a></p>`,
	},
	{
		ID:      TplTrainingDueAgain,
		Subject: "Time to take {{ .TrainingName }} again",
		Body: `<p>Hello {{ .Name }},</p>
<p>Your completion of a training ran out on {{ .ExpiredOn }}. Please take it again to keep it current.</p>
<div class="details"><strong>{{ .TrainingName }}</strong><br>{{ .Slides }}{{ if .Minutes }}, about {{ .Minutes }} minutes{{ end }}</div>
<p><a class="button" href="{{ .Link }}">Take the training</a></p>`,
	},
	{
		ID:      TplCertificate,
		Subject: "Your certificate for {{ .ExamName }}",
		Body: `<p>Hello {{ .Name }},</p>
<p>Congratulations on {{ if .Training }}completing{{ else }}passing{{ end }} <strong>{{ .ExamName }}</strong>.</p>
<p><a class="button" href="{{ .Link }}">View your certificate</a></p>`,
	},
}

// earlierDefaultBodies are bodies an earlier release installed by default.
// A stored template that still has one was never edited, so it is moved to
// the current default.
var earlierDefaultBodies = map[string][]string{
	TplSetPassword: {`<p>Hello {{ .Name }},</p>
<p>An account has been created for you on {{ .SiteName }}.</p>
<p><a href="{{ .Link }}">Set your password</a> to sign in. This link is valid for {{ .ValidFor }}.</p>`},
	TplResetPassword: {`<p>Hello {{ .Name }},</p>
<p>We received a request to reset your password.</p>
<p><a href="{{ .Link }}">Choose a new password</a>. This link is valid for {{ .ValidFor }}.</p>
<p>If you did not ask for this, you can ignore this email.</p>`},
	TplExamAssignment: {`<p>Hello {{ .Name }},</p>
<p>You have been registered for <strong>{{ .ExamName }}</strong>.</p>
<p>Date: {{ .ExamDate }}<br>Time: {{ .ExamTime }}</p>
{{ if .SetPasswordLink }}<p>This is a new account. <a href="{{ .SetPasswordLink }}">Set your password</a> before the exam.</p>{{ end }}
<p><a href="{{ .LoginLink }}">Sign in</a> to see your exams.</p>`, `<p>Hello {{ .Name }},</p>
<p>You have been registered for an exam.</p>
<div class="details"><strong>{{ .ExamName }}</strong><br>Date: {{ .ExamDate }}<br>Time: {{ .ExamTime }}</div>
{{ if .SetPasswordLink }}<p>This is a new account. <a href="{{ .SetPasswordLink }}">Set your password</a> before the exam.</p>{{ end }}
<p><a class="button" href="{{ .LoginLink }}">Sign in to see your exams</a></p>`},
	TplCertificate: {`<p>Hello {{ .Name }},</p>
<p>Congratulations on passing <strong>{{ .ExamName }}</strong>.</p>
<p><a href="{{ .Link }}">View your certificate</a>.</p>`, `<p>Hello {{ .Name }},</p>
<p>Congratulations on passing <strong>{{ .ExamName }}</strong>.</p>
<p><a class="button" href="{{ .Link }}">View your certificate</a></p>`},
}

// InstallDefaultEmailTemplates inserts the default templates that are
// missing and moves unedited ones (earlierDefaultBodies) to the current
// default. Edited templates are not overwritten.
func (c *Core) InstallDefaultEmailTemplates() error {
	for _, t := range DefaultEmailTemplates {
		if _, err := c.q.InsertEmailTemplateDefault.Exec(t.ID, t.Subject, t.Body); err != nil {
			return err
		}
		for _, old := range earlierDefaultBodies[t.ID] {
			if _, err := c.q.UpgradeEmailTemplateDefault.Exec(t.ID, t.Body, old); err != nil {
				return err
			}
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
	tr := c.track("email_template", "save_email_template", t.ID)
	_, err := c.q.UpsertEmailTemplate.Exec(t.ID, t.Subject, t.Body)
	tr.done(err)
	return err
}

// RenderEmail renders a stored template with data into a subject and an
// HTML body in the site's email layout.
func (c *Core) RenderEmail(id string, data map[string]any) (subject, body string, err error) {
	data = c.withSiteDefaults(data)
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
	body, err = c.wrapEmail(subject, template.HTML(bb.String()))
	if err != nil {
		return "", "", err
	}
	return subject, body, nil
}

// Outbox priorities: what is due goes out most urgent first, then oldest.
// A bulk send (a thousand registrations) so never holds back a password
// link or a reminder.
const (
	PriorityUrgent = 0
	PriorityNormal = 1
	PriorityBulk   = 2
)

// templatePriority is the priority of each template's mail; any other is
// normal.
var templatePriority = map[string]int{
	TplSetPassword:    PriorityUrgent,
	TplResetPassword:  PriorityUrgent,
	TplExamReminder:   PriorityUrgent,
	TplCertificate:    PriorityNormal,
	TplExamAssignment: PriorityBulk,

	TplTrainingAssigned: PriorityBulk,
	TplTrainingReminder: PriorityBulk,
	TplTrainingOverdue:  PriorityBulk,
	TplTrainingDueAgain: PriorityBulk,
}

// TemplatePriority is the priority a template's mail is queued with.
func TemplatePriority(id string) int {
	if p, ok := templatePriority[id]; ok {
		return p
	}
	return PriorityNormal
}

// QueueEmail puts a mail in the outbox, at normal priority, and wakes the
// mailer worker, which delivers it.
func (c *Core) QueueEmail(to, subject, body string) (int64, error) {
	return c.queueEmail(to, subject, body, nil, PriorityNormal)
}

// queueEmail queues a mail. certificate names the certificate it is about,
// which the mailer attaches as a PDF when it can (MailAttachments).
func (c *Core) queueEmail(to, subject, body string, certificate *string, priority int) (int64, error) {
	to, err := NormalizeEmail(to)
	if err != nil {
		return 0, err
	}
	var id int64
	if err := c.q.InsertOutbox.Get(&id, to, subject, body, c.now(), certificate, OutboxEmail, priority); err != nil {
		return 0, err
	}
	wake(c.mailWake)
	return id, nil
}

// MailQueued signals that there is new mail in the outbox. It is a hint for
// the worker in this process; mail queued by another process is found on the
// worker's next timed pass.
func (c *Core) MailQueued() <-chan struct{} { return c.mailWake }

// wake signals ch unless a signal is already waiting.
func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

// QueueTemplate renders a template and queues it.
func (c *Core) QueueTemplate(id, to string, data map[string]any) (int64, error) {
	subject, body, err := c.RenderEmail(id, data)
	if err != nil {
		return 0, err
	}
	return c.queueEmail(to, subject, body, nil, TemplatePriority(id))
}

// GetOutboxMail returns a queued mail by id.
func (c *Core) GetOutboxMail(id int64) (*models.OutboxMail, error) {
	var m models.OutboxMail
	if err := c.q.GetOutbox.Get(&m, id); err != nil {
		return nil, notFoundOr(err, "Mail")
	}
	return &m, nil
}

// mailLease is how long a claimed mail stays hidden from other workers. It
// only has to outlast the sending of one batch.
const mailLease = 10 * time.Minute

// mailRetryDelays are the waits after the first, second, ... failed attempt.
var mailRetryDelays = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour}

// ClaimOutbox leases up to batch due emails to the caller, most urgent
// first, then oldest;
// messages of other types are left to their own workers. Each
// must be given to FinishOutbox once it has been tried; one that is not
// (the process died) becomes due again when the lease runs out, so a mail
// can in rare cases be delivered twice but is never lost.
func (c *Core) ClaimOutbox(batch int) ([]models.OutboxMail, error) {
	now := c.now()
	var mails []models.OutboxMail
	if err := c.q.ClaimOutbox.Select(&mails, now, now.Add(mailLease), batch, OutboxEmail); err != nil {
		return nil, err
	}
	sort.Slice(mails, func(i, j int) bool {
		if mails[i].Priority != mails[j].Priority {
			return mails[i].Priority < mails[j].Priority
		}
		return mails[i].ID < mails[j].ID
	})
	return mails, nil
}

// FinishOutbox records the outcome of sending a claimed mail. A mail that
// failed is retried after a growing delay until it has failed
// maxMailAttempts times.
func (c *Core) FinishOutbox(m models.OutboxMail, sendErr error) error {
	if sendErr == nil {
		_, err := c.q.MarkOutboxSent.Exec(m.ID, c.now())
		return err
	}
	msg := sendErr.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	delay := mailRetryDelays[min(max(m.Attempts, 0), len(mailRetryDelays)-1)]
	_, err := c.q.MarkOutboxFailed.Exec(m.ID, msg, maxMailAttempts, c.now().Add(delay))
	return err
}

// maxDeferral is how long after it was queued a mail may still be put back
// for a provider that asks to slow down. Past it, a refusal counts as a
// failed try, so a mail that is never taken is given up on in the end.
const maxDeferral = 24 * time.Hour

// DeferOutbox puts back a claimed mail the provider would not take yet: it
// is tried again after wait, and the refusal does not count as a try.
func (c *Core) DeferOutbox(m models.OutboxMail, wait time.Duration, sendErr error) error {
	if !m.QueuedAt.IsZero() && c.now().Sub(m.QueuedAt) > maxDeferral {
		return c.FinishOutbox(m, sendErr)
	}
	msg := sendErr.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err := c.q.DeferOutbox.Exec(m.ID, c.now().Add(wait), msg)
	return err
}

// ProcessOutbox claims up to batch due mails and sends them one after the
// other with send. The mailer worker sends concurrently with ClaimOutbox and
// FinishOutbox instead; this is for tests and one-off runs.
func (c *Core) ProcessOutbox(batch int, send func(models.OutboxMail) error) (sent, failed int, err error) {
	mails, err := c.ClaimOutbox(batch)
	if err != nil {
		return 0, 0, err
	}
	for _, m := range mails {
		serr := send(m)
		if serr != nil {
			failed++
		} else {
			sent++
		}
		if err := c.FinishOutbox(m, serr); err != nil {
			return sent, failed, err
		}
	}
	return sent, failed, nil
}

// PasswordLinkTTL values for the two kinds of set-password email.
const (
	InviteLinkTTL = 7 * 24 * time.Hour
	ResetLinkTTL  = time.Hour
)

// SendPasswordLink emails the user a single-use link to set a password.
// invite selects the welcome wording and the longer validity.
func (c *Core) SendPasswordLink(u *models.User, invite bool) error {
	ttl, tpl, validFor := ResetLinkTTL, TplResetPassword, "1 hour"
	if invite {
		ttl, tpl, validFor = InviteLinkTTL, TplSetPassword, "7 days"
	}
	token, err := c.CreatePasswordToken(u.ID, ttl)
	if err != nil {
		return err
	}
	c.event("user", "send_password_link", strconv.FormatInt(u.ID, 10), map[string]any{"invite": invite})
	_, err = c.QueueTemplate(tpl, u.Email, map[string]any{
		"Name":     u.FullName,
		"Link":     c.opt.RootURL + "/set-password?token=" + token,
		"ValidFor": validFor,
	})
	return err
}
