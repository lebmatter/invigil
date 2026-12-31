package core_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The outbox list: what was queued, whether and when it went out, and
// the message with its password links hidden.
func TestOutboxList(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	u, err := c.CreateUser(core.NewUser{Email: "eve@example.com", FirstName: "Eve", LastName: "Adams", Roles: []string{models.RoleCandidate}})
	noErr(t, err)
	noErr(t, c.SendPasswordLink(u, true))
	_, err = c.QueueEmail("Nobody@Example.com", "Hello there", "<p>Hi</p>")
	noErr(t, err)
	_, err = c.QueueEmail("bounce@example.com", "Will fail", "<p>No</p>")
	noErr(t, err)

	// The first two go out; the third fails once and waits for a retry.
	_, _, err = c.ProcessOutbox(10, func(m models.OutboxMail) error {
		if m.Recipient == "bounce@example.com" {
			return errors.New("550 mailbox unavailable")
		}
		return nil
	})
	noErr(t, err)

	all, total, err := c.QueryOutbox(core.OutboxFilter{}, 0, 0)
	noErr(t, err)
	if total != 3 || len(all) != 3 {
		t.Fatalf("listed %d of %d, want 3", len(all), total)
	}
	// Newest first, without bodies.
	if all[0].Recipient != "bounce@example.com" || all[2].Recipient != "eve@example.com" || all[0].Body != "" {
		t.Fatalf("order: %+v", all)
	}
	bounce, eve := all[0], all[2]
	if bounce.Status != core.OutboxPending || bounce.Attempts != 1 || bounce.SentAt != nil || !strings.Contains(bounce.LastError, "550") {
		t.Fatalf("failed mail: %+v", bounce)
	}
	if eve.Status != core.OutboxSent || eve.SentAt == nil || eve.Attempts != 1 || eve.UserID == nil || *eve.UserID != u.ID || eve.UserName != "Eve Adams" {
		t.Fatalf("sent mail: %+v", eve)
	}
	// An address without an account has no user; addresses are kept lower case.
	if all[1].UserID != nil || all[1].Recipient != "nobody@example.com" {
		t.Fatalf("mail to no account: %+v", all[1])
	}

	sent, _, err := c.QueryOutbox(core.OutboxFilter{Status: core.OutboxSent}, 0, 0)
	noErr(t, err)
	if len(sent) != 2 {
		t.Fatalf("sent: %d", len(sent))
	}
	found, _, err := c.QueryOutbox(core.OutboxFilter{Search: "hello"}, 0, 0)
	noErr(t, err)
	if len(found) != 1 || found[0].Subject != "Hello there" {
		t.Fatalf("search: %+v", found)
	}
	theirs, _, err := c.QueryOutbox(core.OutboxFilter{Recipient: "EVE@example.com"}, 0, 0)
	noErr(t, err)
	if len(theirs) != 1 || theirs[0].ID != eve.ID {
		t.Fatalf("by recipient: %+v", theirs)
	}
	byName, _, err := c.QueryOutbox(core.OutboxFilter{Sort: core.Sort{By: "recipient"}}, 0, 0)
	noErr(t, err)
	if byName[0].Recipient != "bounce@example.com" || byName[2].Recipient != "nobody@example.com" {
		t.Fatalf("sorted by recipient: %+v", byName)
	}
	_, _, err = c.QueryOutbox(core.OutboxFilter{Status: "Bounced"}, 0, 0)
	wantCode(t, err, 400)
	// Every message so far is an email; a type the site does not send is refused.
	emails, _, err := c.QueryOutbox(core.OutboxFilter{Type: core.OutboxEmail}, 0, 0)
	noErr(t, err)
	if len(emails) != 3 || emails[0].Type != core.OutboxEmail {
		t.Fatalf("emails: %+v", emails)
	}
	_, _, err = c.QueryOutbox(core.OutboxFilter{Type: "whatsapp"}, 0, 0)
	wantCode(t, err, 400)

	// One mail's page has the body, its set-password token hidden.
	m, err := c.GetOutboxMessage(eve.ID)
	noErr(t, err)
	if !strings.Contains(m.Body, "/set-password?token=hidden") || m.Subject != eve.Subject {
		t.Fatalf("body: %s", m.Body)
	}
	stored, err := c.GetOutboxMail(eve.ID)
	noErr(t, err)
	if strings.Contains(stored.Body, "token=hidden") {
		t.Fatal("hiding the token changed the stored mail")
	}
	_, err = c.GetOutboxMessage(eve.ID + 1000)
	wantCode(t, err, 404)
	_, err = c.GetOutboxMessage(0)
	wantCode(t, err, 404)
}

func TestHideOutboxTokens(t *testing.T) {
	for in, want := range map[string]string{
		`<a href="https://x.test/set-password?token=abc_DEF-123">`: `<a href="https://x.test/set-password?token=hidden">`,
		`<a href="https://x.test/p?a=1&amp;token=abc&amp;b=2">`:    `<a href="https://x.test/p?a=1&amp;token=hidden&amp;b=2">`,
		"see https://x.test/set-password?token=abc\nthanks":        "see https://x.test/set-password?token=hidden\nthanks",
		`<a href="https://x.test/certificate/CERT-1">`:             `<a href="https://x.test/certificate/CERT-1">`,
		`<p>Your token=abc is not a link</p>`:                      `<p>Your token=abc is not a link</p>`,
	} {
		if got := core.HideOutboxTokens(in); got != want {
			t.Errorf("HideOutboxTokens(%q) = %q, want %q", in, got, want)
		}
	}
}
