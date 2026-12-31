package core_test

import (
	"errors"
	"strings"
	"testing"
	"time"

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

// The retention job deletes finished messages older than the setting,
// oldest first and a batch at a time, and keeps pending ones however old.
func TestPurgeOutbox(t *testing.T) {
	c := setup(t)
	queue := func(to string) {
		t.Helper()
		_, err := c.QueueEmail(to, "s", "b")
		noErr(t, err)
	}
	queue("old.sent@example.com")
	queue("old.failed@example.com")
	_, _, err := c.ProcessOutbox(10, func(m models.OutboxMail) error {
		if m.Recipient == "old.failed@example.com" {
			return errors.New("550")
		}
		return nil
	})
	noErr(t, err)
	// Give the failing one up.
	for i := 0; i < 4; i++ {
		clock.Advance(3 * time.Hour)
		_, _, err := c.ProcessOutbox(10, func(models.OutboxMail) error { return errors.New("550") })
		noErr(t, err)
	}
	// A pending message that never goes (no mailer to send it).
	queue("old.pending@example.com")

	// Within the 90 days of the default, nothing goes.
	clock.Advance(89 * 24 * time.Hour)
	queue("new.sent@example.com")
	_, _, err = c.ProcessOutbox(10, func(m models.OutboxMail) error {
		if m.Recipient == "old.pending@example.com" {
			return errors.New("later")
		}
		return nil
	})
	noErr(t, err)
	n, err := c.PurgeOutbox(100)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("purged %d within the retention", n)
	}

	clock.Advance(2 * 24 * time.Hour)
	// One a call: the oldest goes first.
	n, err = c.PurgeOutbox(1)
	noErr(t, err)
	left := func() []string {
		t.Helper()
		all, _, err := c.QueryOutbox(core.OutboxFilter{Sort: core.Sort{By: "recipient"}}, 0, 0)
		noErr(t, err)
		out := []string{}
		for _, m := range all {
			out = append(out, m.Recipient+":"+m.Status)
		}
		return out
	}
	if got := strings.Join(left(), " "); n != 1 || got != "new.sent@example.com:Sent old.failed@example.com:Failed old.pending@example.com:Pending" {
		t.Fatalf("after one: %d, %s", n, got)
	}
	n, err = c.PurgeOutbox(100)
	noErr(t, err)
	if got := strings.Join(left(), " "); n != 1 || got != "new.sent@example.com:Sent old.pending@example.com:Pending" {
		t.Fatalf("after all: %d, %s", n, got)
	}

	// A shorter retention takes the newer one too.
	noErr(t, c.SaveSettings(models.Settings{OutboxRetentionDays: 1}))
	n, err = c.PurgeOutbox(100)
	noErr(t, err)
	if got := strings.Join(left(), " "); n != 1 || got != "old.pending@example.com:Pending" {
		t.Fatalf("with a day's retention: %d, %s", n, got)
	}
	days, err := c.OutboxRetention()
	noErr(t, err)
	if days != 1 {
		t.Fatalf("retention = %d", days)
	}
}

// Due mail goes most urgent first, then oldest: a password link queued
// after a thousand registrations is sent before them.
func TestOutboxPriority(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	for _, to := range []string{"bulk1@example.com", "bulk2@example.com"} {
		_, err := c.QueueTemplate(core.TplExamAssignment, to, map[string]any{})
		noErr(t, err)
	}
	_, err := c.QueueEmail("normal@example.com", "s", "b")
	noErr(t, err)
	_, err = c.QueueTemplate(core.TplResetPassword, "urgent@example.com", map[string]any{})
	noErr(t, err)

	first, err := c.ClaimOutbox(2)
	noErr(t, err)
	rest, err := c.ClaimOutbox(10)
	noErr(t, err)
	got := []string{}
	for _, m := range append(first, rest...) {
		got = append(got, m.Recipient)
	}
	if strings.Join(got, " ") != "urgent@example.com normal@example.com bulk1@example.com bulk2@example.com" {
		t.Fatalf("order: %v", got)
	}
	if first[0].Priority != core.PriorityUrgent || rest[0].Priority != core.PriorityBulk || first[0].QueuedAt.IsZero() {
		t.Fatalf("claimed: %+v", first[0])
	}
	list, _, err := c.QueryOutbox(core.OutboxFilter{Sort: core.Sort{By: "priority"}}, 0, 0)
	noErr(t, err)
	if list[0].Priority != core.PriorityUrgent || list[3].Priority != core.PriorityBulk {
		t.Fatalf("sorted by priority: %+v", list)
	}
	for id, want := range map[string]int{core.TplSetPassword: 0, core.TplExamReminder: 0, core.TplCertificate: 1, core.TplExamAssignment: 2, "other": 1} {
		if got := core.TemplatePriority(id); got != want {
			t.Errorf("priority of %s = %d, want %d", id, got, want)
		}
	}
}

// A mail the provider would not take yet waits without the try counting,
// until it has waited a day; then a refusal counts.
func TestDeferOutbox(t *testing.T) {
	c := setup(t)
	id, err := c.QueueEmail("slow@example.com", "s", "b")
	noErr(t, err)
	mails, err := c.ClaimOutbox(1)
	noErr(t, err)
	noErr(t, c.DeferOutbox(mails[0], 2*time.Minute, errors.New("421 slow down")))
	m, err := c.GetOutboxMessage(id)
	noErr(t, err)
	if m.Status != core.OutboxPending || m.Attempts != 0 || m.LastError != "421 slow down" || !m.NextAttemptAt.Equal(clock.Now().Add(2*time.Minute)) {
		t.Fatalf("deferred: %+v", m)
	}
	if again, _ := c.ClaimOutbox(1); len(again) != 0 {
		t.Fatal("a deferred mail was claimed before its time")
	}
	clock.Advance(25 * time.Hour)
	mails, err = c.ClaimOutbox(1)
	noErr(t, err)
	noErr(t, c.DeferOutbox(mails[0], time.Minute, errors.New("421 slow down")))
	if m, _ := c.GetOutboxMessage(id); m.Attempts != 1 {
		t.Fatalf("a day on, the refusal did not count: %+v", m)
	}
}
