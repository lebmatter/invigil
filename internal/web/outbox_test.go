package web_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

// The admin page's outbox: the list, one message's page, and the count of
// failed messages beside its link.
func TestAdminOutbox(t *testing.T) {
	e := newAdminEnv(t)
	must(t, e.admin.ad("send_password_link", map[string]any{"user": e.root.ID}))
	if _, err := e.core.QueueEmail("lost@example.com", "Never arrives", "<p>x</p>"); err != nil {
		t.Fatal(err)
	}
	// Five failures give a mail up; the retry waits are skipped by sending
	// each pass with the clock moved past them.
	for i := 0; i < 5; i++ {
		clock.Advance(3 * time.Hour)
		if _, _, err := e.core.ProcessOutbox(10, func(m models.OutboxMail) error {
			if m.Recipient == "lost@example.com" {
				return errors.New("550 no such user")
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}

	list := obj(t, must(t, e.admin.ad("get_outbox", map[string]any{})))
	rows := arr(t, list["outbox"])
	// The list says how long finished messages are kept: 90 days unless changed.
	if list["total"] != float64(2) || len(rows) != 2 || list["retention_days"] != float64(90) {
		t.Fatalf("list: %v", list)
	}
	lost, link := rows[0].(map[string]any), rows[1].(map[string]any)
	if lost["status"] != "Failed" || lost["attempts"] != float64(5) || lost["sent_at"] != nil || lost["user_id"] != nil {
		t.Fatalf("failed mail: %v", lost)
	}
	if link["type"] != "email" || link["priority"] != float64(0) || link["status"] != "Sent" || link["sent_at"] == nil || link["user_id"] != float64(e.root.ID) || link["body"] != nil {
		t.Fatalf("sent mail: %v", link)
	}
	failed := arr(t, obj(t, must(t, e.admin.ad("get_outbox", map[string]any{"status": "Failed"})))["outbox"])
	if len(failed) != 1 {
		t.Fatalf("failed filter: %v", failed)
	}
	if r := e.admin.ad("get_outbox", map[string]any{"status": "Lost"}); r.code != 400 {
		t.Fatalf("unknown status: %d", r.code)
	}

	// One mail, with its set-password token hidden.
	r := e.admin.ad("get_outbox_message", map[string]any{"id": link["id"]})
	m := obj(t, must(t, r))
	body, _ := m["body"].(string)
	if !strings.Contains(body, "set-password?token=hidden") || strings.Contains(r.body, "token=\\u0026") {
		t.Fatalf("mail body: %s", body)
	}
	if r := e.admin.ad("get_outbox_message", map[string]any{"id": 999999}); r.code != 404 {
		t.Fatalf("missing mail: %d", r.code)
	}

	// The page, a mail's page, and the failed count in the menu.
	wantPage(t, "outbox", e.admin.get("/admin/outbox"), "Outbox", `data-table="outbox"`, `href="/admin/outbox"`,
		`title="Messages that could not be sent">1<`)
	wantPage(t, "a message", e.admin.get(fmt.Sprintf("/admin/outbox/%v", link["id"])), `id="outbox-page"`, `item: "`)
	if r := e.admin.get("/admin/outbox/1/history"); r.code != 302 || r.hdr.Get("Location") != "/admin/outbox/1" {
		t.Fatalf("unknown tab: %d %q", r.code, r.hdr.Get("Location"))
	}
	if r := e.mgr.get("/admin/outbox"); r.code != 302 {
		t.Fatalf("a manager opened the outbox: %d", r.code)
	}
}

// The outbox retention is a setting: shown as its default until saved, and
// kept when the settings are saved without it.
func TestAdminOutboxRetention(t *testing.T) {
	e := newAdminEnv(t)
	got := func() any {
		t.Helper()
		return obj(t, obj(t, must(t, e.admin.ad("get_settings", map[string]any{})))["settings"])["outbox_retention_days"]
	}
	if d := got(); d != float64(90) {
		t.Fatalf("default retention: %v", d)
	}
	must(t, e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "", "outbox_retention_days": 30}))
	must(t, e.admin.ad("save_settings", map[string]any{"allowed_email_domains": ""}))
	if d := got(); d != float64(30) {
		t.Fatalf("saved retention: %v", d)
	}
	if d := obj(t, must(t, e.admin.ad("get_outbox", map[string]any{})))["retention_days"]; d != float64(30) {
		t.Fatalf("list retention: %v", d)
	}
	r := e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "", "outbox_retention_days": -1})
	if r.code != 400 || !strings.Contains(r.body, "Keep sent messages for 1 to 3650 days") {
		t.Fatalf("bad retention: %d %s", r.code, r.body)
	}
	wantPage(t, "settings", e.admin.get("/admin/settings"), `id="set-outbox-retention"`)
	wantPage(t, "outbox", e.admin.get("/admin/outbox"), "data-outbox-retention")
}

// The sending rate is kept with the email settings; 0 is the default.
func TestAdminMailRate(t *testing.T) {
	e := newAdminEnv(t)
	email := func() map[string]any {
		t.Helper()
		return obj(t, obj(t, obj(t, must(t, e.admin.ad("get_settings", map[string]any{})))["settings"])["email"])
	}
	must(t, e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "",
		"email": map[string]any{"adapter": "microsoft", "rate_per_minute": 20}}))
	if got := email(); got["rate_per_minute"] != float64(20) || got["adapter"] != "microsoft" {
		t.Fatalf("saved: %v", got)
	}
	must(t, e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "",
		"email": map[string]any{"adapter": "smtp", "rate_per_minute": 0}}))
	if got := email(); got["rate_per_minute"] != float64(0) {
		t.Fatalf("default: %v", got)
	}
	wantPage(t, "settings", e.admin.get("/admin/settings"), `id="set-mail-rate"`)
}
