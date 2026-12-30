package core_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestEmailTemplates(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())

	tpls, err := c.GetEmailTemplates()
	noErr(t, err)
	if len(tpls) != len(core.DefaultEmailTemplates) {
		t.Fatalf("installed %d templates, want %d", len(tpls), len(core.DefaultEmailTemplates))
	}

	// An edited template survives a re-install.
	noErr(t, c.SaveEmailTemplate(models.EmailTemplate{ID: core.TplResetPassword, Subject: "Custom {{ .SiteName }}", Body: "<p>{{ .Name }}</p>"}))
	noErr(t, c.InstallDefaultEmailTemplates())
	subject, body, err := c.RenderEmail(core.TplResetPassword, map[string]any{"SiteName": "Invigil", "Name": "<b>Eve</b>"})
	noErr(t, err)
	if subject != "Custom Invigil" {
		t.Fatalf("subject = %q", subject)
	}
	// Bodies are HTML templates: values are escaped.
	if strings.Contains(body, "<b>Eve</b>") || !strings.Contains(body, "&lt;b&gt;Eve") {
		t.Fatalf("body was not escaped: %q", body)
	}

	wantCode(t, c.SaveEmailTemplate(models.EmailTemplate{ID: "x", Subject: "", Body: "b"}), 400)
	wantCode(t, c.SaveEmailTemplate(models.EmailTemplate{ID: "x", Subject: "{{ .Open", Body: "b"}), 400)
	wantCode(t, c.SaveEmailTemplate(models.EmailTemplate{ID: "x", Subject: "s", Body: "{{ if }}"}), 400)

	_, _, err = c.RenderEmail("missing", nil)
	wantCode(t, err, 404)
}

// Every email is sent in the site's layout: its name, its accent colour
// and its contact address frame the template's body.
func TestEmailLayout(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	_, body, err := c.RenderEmail(core.TplCertificate, map[string]any{"Name": "Eve", "ExamName": "Basics", "Link": "https://x.test/c"})
	noErr(t, err)
	for _, want := range []string{"<!DOCTYPE html>", "#5b5bf0", `class="button" href="https://x.test/c"`, "Sent by Invigil."} {
		if !strings.Contains(body, want) {
			t.Fatalf("body lacks %q: %s", want, body)
		}
	}

	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{Name: "Acme <Exams>", ContactEmail: "help@example.com", AccentColor: "#AA3300"}}))
	_, body, err = c.RenderEmail(core.TplCertificate, map[string]any{"Name": "Eve"})
	noErr(t, err)
	for _, want := range []string{"#aa3300", "Acme &lt;Exams&gt;", `href="mailto:help@example.com"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("body lacks %q: %s", want, body)
		}
	}
	if strings.Contains(body, "#5b5bf0") {
		t.Fatal("the default accent shows beside the site's own")
	}

	layout, marker, err := c.EmailLayoutPreview()
	noErr(t, err)
	if strings.Count(layout, marker) != 1 {
		t.Fatalf("preview layout should hold the marker once: %s", layout)
	}
}

// A template still on the body an earlier release installed moves to the
// current default; an edited one stays as it is.
func TestEmailTemplateUpgrade(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	noErr(t, c.SaveEmailTemplate(models.EmailTemplate{ID: core.TplCertificate, Subject: "Your certificate for {{ .ExamName }}", Body: `<p>Hello {{ .Name }},</p>
<p>Congratulations on passing <strong>{{ .ExamName }}</strong>.</p>
<p><a href="{{ .Link }}">View your certificate</a>.</p>`}))
	noErr(t, c.SaveEmailTemplate(models.EmailTemplate{ID: core.TplResetPassword, Subject: "Reset", Body: "<p>Mine</p>"}))
	noErr(t, c.InstallDefaultEmailTemplates())

	tpls, err := c.GetEmailTemplates()
	noErr(t, err)
	got := map[string]string{}
	for _, tp := range tpls {
		got[tp.ID] = tp.Body
	}
	for _, d := range core.DefaultEmailTemplates {
		if d.ID == core.TplCertificate && got[d.ID] != d.Body {
			t.Fatalf("unedited certificate template was not upgraded: %s", got[d.ID])
		}
	}
	if got[core.TplResetPassword] != "<p>Mine</p>" {
		t.Fatalf("edited template was overwritten: %s", got[core.TplResetPassword])
	}
}

func TestSubjectIsSingleLine(t *testing.T) {
	c := setup(t)
	noErr(t, c.SaveEmailTemplate(models.EmailTemplate{ID: "t", Subject: "Hi {{ .Name }}", Body: "x"}))
	subject, _, err := c.RenderEmail("t", map[string]any{"Name": "A\r\nBcc: evil@example.com"})
	noErr(t, err)
	if strings.ContainsAny(subject, "\r\n") {
		t.Fatalf("subject contains a line break (header injection): %q", subject)
	}
}

func TestOutbox(t *testing.T) {
	c := setup(t)

	_, err := c.QueueEmail("not an address", "s", "b")
	wantCode(t, err, 400)

	id1, err := c.QueueEmail("A@Example.com", "one", "<p>1</p>")
	noErr(t, err)
	id2, err := c.QueueEmail("b@example.com", "two", "<p>2</p>")
	noErr(t, err)

	var got []string
	sent, failed, err := c.ProcessOutbox(10, func(m models.OutboxMail) error {
		got = append(got, m.Recipient)
		if m.ID == id2 {
			return errors.New("smtp down")
		}
		return nil
	})
	noErr(t, err)
	if sent != 1 || failed != 1 || len(got) != 2 || got[0] != "a@example.com" {
		t.Fatalf("sent=%d failed=%d got=%v", sent, failed, got)
	}

	m1, err := c.GetOutboxMail(id1)
	noErr(t, err)
	if m1.Status != "Sent" || m1.Attempts != 1 {
		t.Fatalf("mail 1: %+v", m1)
	}
	m2, _ := c.GetOutboxMail(id2)
	if m2.Status != "Pending" || m2.Attempts != 1 || m2.LastError != "smtp down" {
		t.Fatalf("mail 2 should stay pending for retry: %+v", m2)
	}

	// The failed mail waits out its retry delay; the sent one is never sent twice.
	sent, failed, err = c.ProcessOutbox(10, func(models.OutboxMail) error { return nil })
	noErr(t, err)
	if sent != 0 || failed != 0 {
		t.Fatalf("a mail was retried at once: sent=%d failed=%d", sent, failed)
	}
	// Each failure pushes the next attempt further out, until it is given up on.
	for i, wait := range []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour} {
		clock.Advance(wait - time.Second)
		if _, failed, _ := c.ProcessOutbox(10, func(models.OutboxMail) error { return nil }); failed != 0 {
			t.Fatalf("retry %d ran before its delay was over", i+1)
		}
		clock.Advance(time.Second)
		_, failed, err := c.ProcessOutbox(10, func(m models.OutboxMail) error {
			if m.ID == id1 {
				t.Fatal("sent mail was picked up again")
			}
			return errors.New(strings.Repeat("x", 600))
		})
		noErr(t, err)
		if failed != 1 {
			t.Fatalf("retry %d: failed=%d", i+1, failed)
		}
	}
	m2, _ = c.GetOutboxMail(id2)
	if m2.Status != "Failed" || m2.Attempts != 5 {
		t.Fatalf("mail 2 should be failed after 5 attempts: %+v", m2)
	}
	if len(m2.LastError) > 500 {
		t.Fatal("error message not truncated")
	}
	clock.Advance(24 * time.Hour)

	_, err = c.GetOutboxMail(99999)
	wantCode(t, err, 404)

	sent, failed, err = c.ProcessOutbox(10, func(models.OutboxMail) error { return nil })
	noErr(t, err)
	if sent != 0 || failed != 0 {
		t.Fatal("empty outbox reported work")
	}
}

// A claimed mail is hidden from other workers, and comes back if the worker
// that claimed it never reports on it.
func TestOutboxLease(t *testing.T) {
	c := setup(t)
	for _, to := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		_, err := c.QueueEmail(to, "s", "b")
		noErr(t, err)
	}
	select {
	case <-c.MailQueued():
	default:
		t.Fatal("queueing mail did not wake the worker")
	}

	first, err := c.ClaimOutbox(2)
	noErr(t, err)
	second, err := c.ClaimOutbox(10)
	noErr(t, err)
	if len(first) != 2 || len(second) != 1 || first[0].Recipient != "a@example.com" || second[0].Recipient != "c@example.com" {
		t.Fatalf("claims overlap or are out of order: %v / %v", first, second)
	}
	noErr(t, c.FinishOutbox(first[0], nil))
	noErr(t, c.FinishOutbox(second[0], nil))

	// first[1] is never finished: its worker died.
	if again, _ := c.ClaimOutbox(10); len(again) != 0 {
		t.Fatalf("a leased mail was handed out again: %v", again)
	}
	clock.Advance(10*time.Minute + time.Second)
	again, err := c.ClaimOutbox(10)
	noErr(t, err)
	if len(again) != 1 || again[0].ID != first[1].ID {
		t.Fatalf("the abandoned mail did not come back: %v", again)
	}
}

func TestSendPasswordLink(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	u := mkUser(t, c, "link@example.com")

	for _, invite := range []bool{true, false} {
		noErr(t, c.SendPasswordLink(u, invite))
	}

	var mails []models.OutboxMail
	_, _, err := c.ProcessOutbox(10, func(m models.OutboxMail) error {
		mails = append(mails, m)
		return nil
	})
	noErr(t, err)
	if len(mails) != 2 {
		t.Fatalf("queued %d mails, want 2", len(mails))
	}
	if !strings.Contains(mails[0].Subject, "Set up your Invigil account") ||
		!strings.Contains(mails[1].Subject, "Reset your Invigil password") {
		t.Fatalf("unexpected subjects: %q / %q", mails[0].Subject, mails[1].Subject)
	}

	// The emailed link carries a working token.
	body := mails[1].Body
	i := strings.Index(body, "http://invigil.test/set-password?token=")
	if i < 0 {
		t.Fatalf("no set-password link in body: %s", body)
	}
	link := body[i:]
	link = link[:strings.Index(link, `"`)]
	pu, err := url.Parse(link)
	noErr(t, err)
	tu, err := c.PasswordTokenUser(pu.Query().Get("token"))
	noErr(t, err)
	if tu.ID != u.ID {
		t.Fatal("emailed token belongs to a different user")
	}

	// Without templates installed the send fails cleanly.
	c2 := setup(t)
	u2 := mkUser(t, c2, "nolink@example.com")
	wantCode(t, c2.SendPasswordLink(u2, false), 404)
	wantCode(t, c2.SendPasswordLink(&models.User{ID: 4242, Email: "x@example.com"}, false), 404)
}
