package web_test

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func (b *browser) mn(fn string, body any) resp { return b.post("/api/monitor/"+fn, body) }

// The live monitor: who may open it, what each sees, and the sidebar link.
func TestMonitor(t *testing.T) {
	s := newSitting(t)
	acmeSched := s.mkSchedule("Acme, live", s.mkExam("Acme Quiz", "Networking", "Acme"), 1)
	page := "/monitor/" + url.PathEscape(s.sched)

	// Admins, managers and partners; nobody else.
	if r := s.guest.get("/monitor"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	for name, b := range map[string]*browser{"candidate": s.cand, "proctor": s.proctor} {
		for _, path := range []string{"/monitor", page} {
			if r := b.get(path); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
				t.Errorf("%s %s: %d %s", name, path, r.code, r.hdr.Get("Location"))
			}
		}
		if r := b.mn("get_schedule", map[string]any{"schedule": s.sched}); r.code != 403 {
			t.Errorf("%s calls monitor.get_schedule: %d", name, r.code)
		}
	}
	// The sidebar links it for those who may open it.
	wantPage(t, "admin sidebar", s.adm().get("/studio"), `href="/monitor"`)
	wantPage(t, "manager sidebar", s.mgr.get("/studio"), `href="/monitor"`)
	wantPage(t, "partner sidebar", s.acme.get("/studio"), `href="/monitor"`)
	wantNot(t, "proctor sidebar", s.proctor.get("/studio"), `href="/monitor"`)

	// Nothing runs yet.
	wantPage(t, "before", s.mgr.get("/monitor"), "No exams are running right now", "/static/img/nothing-live.png")

	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))

	// The list: each card opens its monitor.
	r := s.adm().get("/monitor")
	wantPage(t, "admin list", r, "2 running", `class="live-link" href="`+page+`"`, `href="/monitor/Acme%2C%20live"`, "Finals", "Acme Quiz")
	r = s.acme.get("/monitor")
	wantPage(t, "partner list", r, "1 running", "Acme Quiz")
	wantNot(t, "partner list", r, "Finals")
	wantPage(t, "other partner list", s.beta.get("/monitor"), "No exams are running right now")
	live := arr(t, must(t, s.acme.mn("get_live", map[string]any{})))
	if len(live) != 1 || live[0].(map[string]any)["name"] != acmeSched {
		t.Fatalf("partner's live: %v", live)
	}

	// One schedule: staff get the proctoring figures, partners do not.
	r = s.mgr.get(page)
	wantPage(t, "manager monitor", r, "Finals", `id="mon-proctoring"`, `id="mon-results"`, `id="mon-candidates"`,
		"window.monitorData", "/static/js/monitor.js", `href="/proctor"`)
	wantNot(t, "manager monitor", r, "Admin board")
	wantPage(t, "admin monitor", s.adm().get(page), "Admin board")
	m := obj(t, must(t, s.mgr.mn("get_schedule", map[string]any{"schedule": s.sched})))
	counts := m["counts"].(map[string]any)
	if counts["sitting"] != float64(1) || counts["not_started"] != float64(1) || counts["registered"] != float64(2) {
		t.Fatalf("counts: %v", counts)
	}
	if m["proctoring"] == nil || m["schedule"].(map[string]any)["status"] != "Ongoing" || m["ends_at"] == nil {
		t.Fatalf("manager's monitor: %v", m)
	}
	first := arr(t, m["candidates"])[0].(map[string]any)
	if first["candidate"] != "cand@example.com" || first["ends_at"] == nil || first["attention"] == nil {
		t.Fatalf("first candidate: %v", first)
	}

	// A name with a comma opens, however the address writes it.
	for _, path := range []string{"/monitor/Acme%2C%20live", "/monitor/Acme,%20live"} {
		r = s.acme.get(path)
		wantPage(t, "partner monitor "+path, r, "Acme Quiz", `id="mon-results"`)
		wantNot(t, "partner monitor "+path, r, `id="mon-proctoring"`, `href="/proctor"`, "Admin board")
	}
	pm := obj(t, must(t, s.acme.mn("get_schedule", map[string]any{"schedule": acmeSched})))
	if _, has := pm["proctoring"]; has {
		t.Fatalf("partner gets proctoring: %v", pm["proctoring"])
	}

	// Another's schedule, or none.
	if r := s.acme.get(page); r.code != 403 {
		t.Fatalf("partner opens another's schedule: %d", r.code)
	}
	if r := s.acme.mn("get_schedule", map[string]any{"schedule": s.sched}); r.code != 403 {
		t.Fatalf("partner reads another's schedule: %d", r.code)
	}
	if r := s.mgr.get("/monitor/nope"); r.code != 404 {
		t.Fatalf("unknown schedule: %d", r.code)
	}
}
