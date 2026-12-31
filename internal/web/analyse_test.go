package web_test

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

func (b *browser) analyse(body map[string]any) resp { return b.post("/api/analyse/get", body) }

// cardKinds are the kinds of the cards of an analyse.get reply.
func cardKinds(t *testing.T, r resp) []string {
	t.Helper()
	out := []string{}
	for _, c := range arr(t, obj(t, must(t, r))["cards"]) {
		out = append(out, c.(map[string]any)["kind"].(string))
	}
	return out
}

func hasKind(kinds []string, k string) bool {
	for _, x := range kinds {
		if x == k {
			return true
		}
	}
	return false
}

func TestAnalysePage(t *testing.T) {
	s := newSitting(t)
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	must(t, s.cand.sub("post_exam_message", map[string]any{"exam_submission": s.sub, "message": "left the tab",
		"type_of_message": "Warning", "warning_type": "tabchange"}))
	q := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q["name"], "answer": "1", "markdflater": 0}))
	must(t, s.cand.sub("end_exam", me))

	// Admins, managers and partners only.
	if r := s.guest.get("/analyse"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	s.user("ev@example.com", pw, models.RoleEvaluator)
	ev := s.login("ev@example.com", pw)
	for name, b := range map[string]*browser{"candidate": s.cand, "proctor": s.proctor, "evaluator": ev} {
		if r := b.get("/analyse"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("%s opens /analyse: %d", name, r.code)
		}
		if r := b.analyse(map[string]any{}); r.code != 403 {
			t.Errorf("%s calls analyse.get: %d", name, r.code)
		}
		if r := b.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam); r.code != 403 {
			t.Errorf("%s exports incidents: %d", name, r.code)
		}
		wantNot(t, name+"'s header", b.get("/profile"), `href="/analyse"`)
	}

	// The page, every exam, with the header link.
	r := s.mgr.get("/analyse")
	wantPage(t, "analyse", r, "Analyse", "analyseData", "/static/js/an-page.js", "/static/js/svg-draw.js",
		"/static/css/analyse.css", `href="/analyse"`, "Finals")
	wantNot(t, "analyse", r, "chart.js@", "exam-analytics")

	// One exam, one schedule, one candidate, through the address.
	r = s.mgr.get("/analyse?exam=" + s.exam + "&schedule=" + s.sched + "&candidate=" + s.sub)
	wantPage(t, "candidate level", r, `"level":3`, "cand@example.com")
	// What cannot be opened is dropped, the narrowest first.
	wantPage(t, "foreign candidate", s.mgr.get("/analyse?exam="+s.exam+"&schedule="+s.sched+"&candidate=nope"),
		`"level":2`, "That candidate is not in this schedule.")
	wantPage(t, "foreign schedule", s.mgr.get("/analyse?exam="+s.exam+"&schedule=nope"), `"level":1`, "not one of this exam")
	wantPage(t, "unknown exam", s.mgr.get("/analyse?exam=nope"), `"level":0`, "not one you can analyse")
	// To a partner, someone else's exam is not there.
	r = s.acme.get("/analyse?exam=" + s.exam)
	wantPage(t, "partner page", r, `"level":0`, "not one you can analyse")
	if r := s.acme.analyse(map[string]any{"exam": s.exam}); r.code != 403 {
		t.Fatalf("partner reads another exam: %d", r.code)
	}
	if r := s.acme.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam); r.code != 403 {
		t.Errorf("partner exports another exam's incidents: %d", r.code)
	}
	if r := s.mgr.analyse(map[string]any{"exam": "nope"}); r.code != 404 {
		t.Fatalf("unknown exam: %d", r.code)
	}

	// The cards of each level.
	k := cardKinds(t, s.mgr.analyse(map[string]any{"period": "24h"}))
	if !hasKind(k, "busiest") || !hasKind(k, "alerts") || hasKind(k, "load") {
		t.Fatalf("manager, every exam: %v", k)
	}
	if k := cardKinds(t, s.adm().analyse(map[string]any{})); !hasKind(k, "load") || !hasKind(k, "groups") {
		t.Fatalf("admin, every exam: %v", k)
	}
	k = cardKinds(t, s.mgr.analyse(map[string]any{"exam": s.exam}))
	if !hasKind(k, "questions") || !hasKind(k, "flagged") || !hasKind(k, "schedules") {
		t.Fatalf("one exam: %v", k)
	}
	page := obj(t, must(t, s.mgr.analyse(map[string]any{"exam": s.exam, "schedule": s.sched})))
	if page["level"] != float64(2) || len(arr(t, page["candidates"])) != 2 {
		t.Fatalf("one schedule: %v", page)
	}
	k = cardKinds(t, s.mgr.analyse(map[string]any{"exam": s.exam, "schedule": s.sched, "candidate": s.sub}))
	if !hasKind(k, "result") || !hasKind(k, "gaze") || !hasKind(k, "log") {
		t.Fatalf("one candidate: %v", k)
	}

	// The incidents CSV stays.
	r = s.mgr.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam)
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/csv") || !strings.Contains(r.hdr.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d %v", r.code, r.hdr)
	}
	rows, err := csv.NewReader(strings.NewReader(r.body)).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][1] != "cand@example.com" {
		t.Fatalf("export rows: %v %v", rows, err)
	}

	// The old address sends old links on; its API calls are gone.
	r = s.mgr.get("/exam-analytics?exam=" + s.exam + "&schedule=" + s.sched)
	if r.code != 302 || r.hdr.Get("Location") != "/analyse?exam="+s.exam+"&schedule="+s.sched {
		t.Fatalf("old address: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := s.mgr.get("/exam-analytics"); r.code != 302 || r.hdr.Get("Location") != "/analyse" {
		t.Fatalf("old address, no exam: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := s.mgr.post("/api/analytics/get_exam_summary", map[string]any{"exam_name": s.exam}); r.code != 404 {
		t.Fatalf("old API call: %d", r.code)
	}
}

// A partner's own exam: no proctoring cards, no proctoring figures.
func TestAnalysePartnerCards(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.adm(), "Acme bank", 2)
	exam := s.mkExam("Acme finals", "Acme bank", "Acme")
	sched := s.mkSchedule("Acme sitting", exam, 1)
	s.user("c1@example.com", pw)
	must(t, s.adm().st("add_candidates_to_schedule", map[string]any{"schedule_name": sched, "emails": "c1@example.com"}))

	page := obj(t, must(t, s.acme.analyse(map[string]any{"exam": exam, "schedule": sched})))
	k := cardKinds(t, s.acme.analyse(map[string]any{"exam": exam, "schedule": sched}))
	for _, no := range []string{"alerts", "timeline", "proctors", "evaluators", "attention"} {
		if hasKind(k, no) {
			t.Fatalf("partner gets %s: %v", no, k)
		}
	}
	if !hasKind(k, "ranking") || len(arr(t, page["candidates"])) != 1 {
		t.Fatalf("partner's schedule: %v %v", k, page["candidates"])
	}
	for _, c := range arr(t, page["cards"]) {
		card := c.(map[string]any)
		if card["kind"] != "ranking" {
			continue
		}
		row := arr(t, card["data"])[0].(map[string]any)
		if _, ok := row["warnings"]; ok {
			t.Fatalf("partner's ranking has warnings: %v", row)
		}
	}
	if k := cardKinds(t, s.acme.analyse(map[string]any{})); hasKind(k, "alerts") || hasKind(k, "noisy") || hasKind(k, "load") {
		t.Fatalf("partner, every exam: %v", k)
	}
}
