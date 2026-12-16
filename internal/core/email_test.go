package core_test

import (
	"errors"
	"net/url"
	"strings"
	"testing"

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

	// A sent mail is never sent twice; the failed one is retried until it is given up on.
	for i := 0; i < 10; i++ {
		_, _, err := c.ProcessOutbox(10, func(m models.OutboxMail) error {
			if m.ID == id1 {
				t.Fatal("sent mail was picked up again")
			}
			return errors.New(strings.Repeat("x", 600))
		})
		noErr(t, err)
	}
	m2, _ = c.GetOutboxMail(id2)
	if m2.Status != "Failed" || m2.Attempts != 5 {
		t.Fatalf("mail 2 should be failed after 5 attempts: %+v", m2)
	}
	if len(m2.LastError) > 500 {
		t.Fatal("error message not truncated")
	}

	_, err = c.GetOutboxMail(99999)
	wantCode(t, err, 404)

	sent, failed, err = c.ProcessOutbox(10, func(models.OutboxMail) error { return nil })
	noErr(t, err)
	if sent != 0 || failed != 0 {
		t.Fatal("empty outbox reported work")
	}
}

func TestSendPasswordLink(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	u := mkUser(t, c, "link@example.com")

	for _, invite := range []bool{true, false} {
		noErr(t, c.SendPasswordLink(u, "Invigil", invite))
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
	wantCode(t, c2.SendPasswordLink(u2, "Invigil", false), 404)
	wantCode(t, c2.SendPasswordLink(&models.User{ID: 4242, Email: "x@example.com"}, "Invigil", false), 404)
}
