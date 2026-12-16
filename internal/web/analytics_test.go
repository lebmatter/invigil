package web_test

import (
	"encoding/csv"
	"strings"
	"testing"
	"time"
)

func (b *browser) an(fn string, body any) resp { return b.post("/api/analytics/"+fn, body) }

var analyticsCalls = []string{"get_exam_meta", "get_exam_schedules", "get_exam_summary", "get_question_stats",
	"get_incident_stats", "get_schedule_comparison"}

func TestExamAnalytics(t *testing.T) {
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
	args := map[string]any{"exam_name": s.exam, "schedule_name": nil}

	// Staff and partners only; a partner only on their own exams.
	if r := s.guest.get("/exam-analytics?exam=" + s.exam); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	for name, b := range map[string]*browser{"candidate": s.cand, "proctor": s.proctor} {
		if r := b.get("/exam-analytics?exam=" + s.exam); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("%s opens analytics: %d", name, r.code)
		}
		for _, fn := range analyticsCalls {
			if r := b.an(fn, args); r.code != 403 {
				t.Errorf("%s calls analytics.%s: %d", name, fn, r.code)
			}
		}
		if r := b.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam); r.code != 403 {
			t.Errorf("%s exports incidents: %d", name, r.code)
		}
	}
	for _, fn := range analyticsCalls {
		if r := s.acme.an(fn, args); r.code != 403 {
			t.Errorf("partner reads another exam through analytics.%s: %d", fn, r.code)
		}
		if r := s.mgr.an(fn, map[string]any{"exam_name": "nope"}); r.code != 404 {
			t.Errorf("analytics.%s for an unknown exam: %d", fn, r.code)
		}
	}
	if r := s.acme.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam); r.code != 403 {
		t.Errorf("partner exports another exam's incidents: %d", r.code)
	}
	// To a partner, someone else's exam is "no exam selected".
	r := s.acme.get("/exam-analytics?exam=" + s.exam)
	wantPage(t, "partner page", r, "No exam selected")
	wantNot(t, "partner page", r, "Finals", "examAnalyticsData")

	r = s.mgr.get("/exam-analytics?exam=" + s.exam + "&schedule=" + s.sched)
	wantPage(t, "analytics", r, "Finals", "Sitting", "examAnalyticsData", "/static/js/exam-analytics.js",
		"/static/vendor/frappe-charts-2.0.0-rc27.umd.js", "/static/css/exam-analytics.css")
	wantPage(t, "no exam", s.mgr.get("/exam-analytics"), "No exam selected")
	wantPage(t, "unknown exam", s.mgr.get("/exam-analytics?exam=nope"), "No exam selected")
	// A schedule of some other exam is dropped from the scope.
	r = s.mgr.get("/exam-analytics?exam=" + s.exam + "&schedule=nope")
	wantPage(t, "foreign schedule", r, "All Schedules")

	meta := obj(t, must(t, s.mgr.an("get_exam_meta", args)))
	if meta["title"] != "Finals" || meta["total_marks"] != float64(2) {
		t.Fatalf("meta: %v", meta)
	}
	if n := len(arr(t, must(t, s.mgr.an("get_exam_schedules", args)))); n != 1 {
		t.Fatalf("schedules: %d", n)
	}
	sum := obj(t, must(t, s.mgr.an("get_exam_summary", args)))
	if sum["total_submissions"] != float64(1) || sum["passed"] != float64(1) || sum["pass_rate"] != float64(100) ||
		len(arr(t, sum["score_distribution"])) != 5 {
		t.Fatalf("summary: %v", sum)
	}
	qs := arr(t, must(t, s.mgr.an("get_question_stats", map[string]any{"exam_name": s.exam, "schedule_name": s.sched})))
	if len(qs) != 2 {
		t.Fatalf("question stats: %v", qs)
	}
	inc := obj(t, must(t, s.mgr.an("get_incident_stats", args)))
	cands := arr(t, inc["candidates"])
	if obj(t, inc["summary"])["total_incidents"] != float64(1) || len(cands) != 1 || cands[0].(map[string]any)["tabchange"] != float64(1) {
		t.Fatalf("incidents: %v", inc)
	}
	if n := len(arr(t, must(t, s.mgr.an("get_schedule_comparison", args)))); n != 1 {
		t.Fatalf("comparison: %d", n)
	}

	r = s.mgr.get("/api/analytics/export_incidents_csv?exam_name=" + s.exam)
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/csv") || !strings.Contains(r.hdr.Get("Content-Disposition"), "attachment") {
		t.Fatalf("export: %d %v", r.code, r.hdr)
	}
	rows, err := csv.NewReader(strings.NewReader(r.body)).ReadAll()
	if err != nil || len(rows) != 2 || rows[1][1] != "cand@example.com" {
		t.Fatalf("export rows: %v %v", rows, err)
	}

	js := s.guest.get("/static/js/exam-analytics.js").body
	if strings.Contains(js, "exampro.") || strings.Contains(js, "/api/method/") || !strings.Contains(js, "'analytics.get_exam_summary'") {
		t.Fatal("exam-analytics.js still calls the old API")
	}
}
