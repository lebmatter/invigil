package web_test

import (
	"testing"
)

func TestArchiveAndDeleteCalls(t *testing.T) {
	e := newAdminEnv(t)
	seed(t, e.mgr, "Networking", 2)
	exam := e.mkExam("Net Basics", "Networking", "")
	sched := e.mkSchedule("net-run", exam, 4)

	exams := func(archived any) map[string]any {
		t.Helper()
		return obj(t, must(t, e.admin.ad("get_exams", map[string]any{"archived": archived})))
	}
	if r := exams(nil); r["total"].(float64) != 1 || r["archived_total"].(float64) != 0 {
		t.Fatalf("exams: %v", r)
	}

	// The admin archives the exam: it leaves the list, its schedule counts
	// as archived through it.
	must(t, e.admin.ad("archive", map[string]any{"kind": "exam", "name": exam, "archived": true}))
	if r := exams(nil); r["total"].(float64) != 0 || r["archived_total"].(float64) != 1 {
		t.Fatalf("exams after archiving: %v", r)
	}
	row := obj(t, arr(t, exams(true)["exams"])[0])
	if row["archived"] != true || row["archived_on"] == nil {
		t.Fatalf("archived row: %v", row)
	}
	scheds := arr(t, must(t, e.admin.ad("get_schedules", map[string]any{})))
	if len(scheds) != 1 || obj(t, scheds[0])["archived_via"] != "exam" {
		t.Fatalf("schedules: %v", scheds)
	}
	// The manager's studio list leaves it out.
	if got := arr(t, must(t, e.mgr.st("get_all_schedules", map[string]any{}))); len(got) != 0 {
		t.Fatalf("studio schedules: %v", got)
	}

	im := obj(t, must(t, e.admin.ad("delete_impact", map[string]any{"kind": "exam", "name": exam})))
	if im["schedules"].(float64) != 1 || im["archived"] != true || im["label"] != "Net Basics" {
		t.Fatalf("impact: %v", im)
	}

	// Brought back, then deleted by its manager through the studio.
	must(t, e.admin.ad("archive", map[string]any{"kind": "exam", "name": exam, "archived": false}))
	if r := e.acme.st("delete", map[string]any{"kind": "schedule", "name": sched}); r.code != 403 {
		t.Fatalf("a partner deletes another's schedule: %d %s", r.code, r.body)
	}
	must(t, e.mgr.st("delete", map[string]any{"kind": "schedule", "name": sched}))
	must(t, e.mgr.st("delete", map[string]any{"kind": "exam", "name": exam}))
	if r := exams(nil); r["total"].(float64) != 0 {
		t.Fatalf("exams after deleting: %v", r)
	}

	// Unknown kinds and records.
	if r := e.admin.ad("archive", map[string]any{"kind": "user", "name": "1"}); r.code != 400 {
		t.Fatalf("unknown kind: %d", r.code)
	}
	if r := e.admin.ad("delete", map[string]any{"kind": "exam", "name": exam}); r.code != 404 {
		t.Fatalf("deleted twice: %d", r.code)
	}
	// Only admins archive partners.
	if r := e.mgr.st("archive", map[string]any{"kind": "partner", "name": "Acme"}); r.code != 403 {
		t.Fatalf("a manager archives a partner: %d", r.code)
	}
	must(t, e.admin.ad("archive", map[string]any{"kind": "partner", "name": "Acme"}))
	parts := arr(t, must(t, e.admin.ad("get_partners", map[string]any{})))
	for _, p := range parts {
		if m := obj(t, p); m["name"] == "Acme" && m["archived"] != true {
			t.Fatalf("partner: %v", m)
		}
	}
}
