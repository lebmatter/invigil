package web_test

import (
	"encoding/csv"
	"net/http"
	"strings"
	"testing"
)

func TestAuditPage(t *testing.T) {
	s := newStudioEnv(t)
	adm := s.adm()

	// The page and its sidebar link are for admins, managers and partners.
	for name, b := range map[string]*browser{"admin": adm, "manager": s.mgr, "partner": s.acme} {
		wantPage(t, name+" audit page", b.get("/audit"), `x-data="auditApp(`, `/static/js/audit.js`)
		wantPage(t, name+" sidebar", b.get("/calendar"), `href="/audit"`)
	}
	// An admin has it once, in the Admin list.
	side := adm.get("/calendar").body
	if n := strings.Count(side, `href="/audit"`); n != 1 || strings.Index(side, `href="/audit"`) < strings.Index(side, `href="/admin/tokens"`) {
		t.Fatalf("admin's audit links: %d", n)
	}
	// Exams, schedules, attempts and users link to their history.
	wantPage(t, "admin history links", adm.get("/admin"), `historyURL('exam'`, `historyURL('schedule'`, `historyURL('submission'`, `historyURL('user'`)
	wantPage(t, "studio history links", s.mgr.get("/studio/exams"), `/audit?entity=exam&id=`, `/audit?entity=schedule&id=`)
	if r := s.cand.get("/audit"); r.code == http.StatusOK && strings.Contains(r.body, "auditApp") {
		t.Fatal("a candidate sees the audit page")
	}
	if strings.Contains(s.cand.get("/my-exams").body, `href="/audit"`) {
		t.Fatal("a candidate has the audit link")
	}
	if r := s.cand.post("/api/audit/get_audit_log", map[string]any{}); r.code != http.StatusForbidden {
		t.Fatalf("candidate call: %d", r.code)
	}
	if r := s.guest.post("/api/audit/get_audit_log", map[string]any{}); r.code < 400 {
		t.Fatalf("guest call: %d", r.code)
	}

	// What a manager does in the browser is recorded as theirs, with the
	// request's address; another tenant does not see it.
	cat := "Audit bank"
	must(t, s.mgr.st("create_category", map[string]any{"title": cat}))
	rows := arr(t, obj(t, must(t, adm.post("/api/audit/get_audit_log", map[string]any{"entity": "category", "id": cat})))["rows"])
	if len(rows) != 1 {
		t.Fatalf("rows: %v", rows)
	}
	r := obj(t, rows[0])
	if r["action"] != "create_category" || r["actor_email"] != "mgr@example.com" || r["channel"] != "web" ||
		r["ip"] == "" || r["request_id"] == "" {
		t.Fatalf("row: %v", r)
	}
	mine := arr(t, obj(t, must(t, s.mgr.post("/api/audit/get_audit_log", map[string]any{"entity": "category"})))["rows"])
	if len(mine) != 1 || obj(t, mine[0])["ip"] != nil {
		t.Fatalf("manager's own rows: %v", mine)
	}
	if got := arr(t, obj(t, must(t, s.acme.post("/api/audit/get_audit_log", map[string]any{"entity": "category"})))["rows"]); len(got) != 0 {
		t.Fatalf("partner sees the manager's category: %v", got)
	}
	id := obj(t, mine[0])["id"]
	must(t, s.mgr.post("/api/audit/get_audit_entry", map[string]any{"id": id}))
	if r := s.acme.post("/api/audit/get_audit_entry", map[string]any{"id": id}); r.code != http.StatusNotFound {
		t.Fatalf("partner reads the entry: %d", r.code)
	}
	if r := adm.post("/api/audit/get_audit_log", map[string]any{"kind": "nope"}); r.code != http.StatusBadRequest {
		t.Fatalf("bad kind: %d", r.code)
	}
	if r := adm.post("/api/audit/get_audit_log", map[string]any{"from": "yesterday"}); r.code != http.StatusBadRequest {
		t.Fatalf("bad date: %d", r.code)
	}

	// The download is a CSV of what the caller may see, and is recorded.
	res := s.mgr.get("/api/audit/export_audit_log?entity=category")
	if res.code != 200 || !strings.HasPrefix(res.hdr.Get("Content-Type"), "text/csv") || res.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("export: %d %v", res.code, res.hdr)
	}
	csvRows, err := csv.NewReader(strings.NewReader(res.body)).ReadAll()
	if err != nil || len(csvRows) != 2 || csvRows[0][0] != "When" || csvRows[1][5] != "create_category" || csvRows[1][13] != "" {
		t.Fatalf("export rows: %v %v", csvRows, err)
	}
	got := arr(t, obj(t, must(t, s.mgr.post("/api/audit/get_audit_log", map[string]any{"kind": "access"})))["rows"])
	if len(got) != 1 || obj(t, got[0])["action"] != "export_audit_log" {
		t.Fatalf("export not recorded: %v", got)
	}
}
