package web_test

import (
	"encoding/csv"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/models"
)

var adminOpsCalls = []string{"get_submissions", "get_submission", "set_extra_time", "reassign_submission", "get_schedules",
	"get_schedule_board", "terminate_schedule", "recompute_schedule", "add_candidates"}

func TestAdminOpsAccess(t *testing.T) {
	s := newSitting(t)
	body := map[string]any{"submission": s.sub, "schedule": s.sched, "confirm": s.sched, "minutes": 5,
		"proctor": "proctor@example.com", "emails": []string{"x@example.com"}}

	for name, b := range map[string]*browser{"candidate": s.cand, "partner": s.acme, "proctor": s.proctor, "manager": s.mgr} {
		for _, fn := range adminOpsCalls {
			if r := b.ad(fn, body); r.code != 403 {
				t.Errorf("%s calls admin.%s: %d", name, fn, r.code)
			}
		}
		for _, what := range []string{"results", "answers"} {
			if r := b.get("/admin/export/" + what + "?schedule=" + s.sched); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
				t.Errorf("%s downloads %s: %d", name, what, r.code)
			}
		}
	}
	for _, fn := range adminOpsCalls {
		if r := s.guest.ad(fn, body); r.code != 401 {
			t.Errorf("guest calls admin.%s: %d", fn, r.code)
		}
	}
	if r := s.guest.get("/admin/export/results?schedule=" + s.sched); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Errorf("guest downloads results: %d", r.code)
	}
	// Nothing above changed anything.
	d := obj(t, must(t, s.adm().ad("get_submission", map[string]any{"submission": s.sub})))
	sub := obj(t, d["submission"])
	if sub["status"] != models.SubRegistered || sub["additional_time_given"] != float64(0) {
		t.Fatalf("a refused call changed the submission: %v", sub)
	}

	for _, tab := range []string{"", "/schedules", "/submissions"} {
		wantPage(t, "admin"+tab, s.adm().get("/admin"+tab), "Schedules", "Submissions", `id="submission-title"`, "Force terminate", `aria-label="Schedule"`, `aria-label="Submission"`)
	}
}

func TestAdminSubmissions(t *testing.T) {
	s := newSitting(t)

	list := obj(t, must(t, s.adm().ad("get_submissions", map[string]any{})))
	if list["total"] != float64(2) || len(arr(t, list["submissions"])) != 2 || list["page_size"] != float64(50) {
		t.Fatalf("list: %v", list)
	}
	list = obj(t, must(t, s.adm().ad("get_submissions", map[string]any{"search": "cand@", "schedule": s.sched, "status": "Registered"})))
	rows := arr(t, list["submissions"])
	if len(rows) != 1 || rows[0].(map[string]any)["name"] != s.sub {
		t.Fatalf("filtered: %v", list)
	}
	// One candidate's attempts, by user id.
	var cand int64
	if err := tdb.Get(&cand, `SELECT candidate_id FROM submissions WHERE id = $1`, s.sub); err != nil {
		t.Fatal(err)
	}
	list = obj(t, must(t, s.adm().ad("get_submissions", map[string]any{"candidate": cand})))
	if rows := arr(t, list["submissions"]); len(rows) != 1 || rows[0].(map[string]any)["name"] != s.sub {
		t.Fatalf("one candidate's: %v", list)
	}
	if list := obj(t, must(t, s.adm().ad("get_submissions", map[string]any{"candidate": 999999}))); list["total"] != float64(0) {
		t.Fatalf("no one's: %v", list)
	}
	if r := s.adm().ad("get_submissions", map[string]any{"candidate": -1}); r.code != 400 {
		t.Fatalf("a negative candidate: %d", r.code)
	}
	if r := s.adm().ad("get_submissions", map[string]any{"status": "Sideways"}); r.code != 400 {
		t.Fatalf("unknown status: %d", r.code)
	}
	if r := s.adm().ad("get_submission", map[string]any{"submission": "nope"}); r.code != 404 {
		t.Fatalf("unknown submission: %d", r.code)
	}

	d := obj(t, must(t, s.adm().ad("get_submission", map[string]any{"submission": s.sub})))
	if d["exam_title"] == "" || d["schedule_status"] == "" || len(arr(t, d["examiners"])) == 0 {
		t.Fatalf("detail: %v", d)
	}

	// Extra time.
	for name, body := range map[string]map[string]any{
		"no minutes": {"submission": s.sub},
		"negative":   {"submission": s.sub, "minutes": -5},
		"too much":   {"submission": s.sub, "minutes": 601},
		"text":       {"submission": s.sub, "minutes": "plenty"},
	} {
		if r := s.adm().ad("set_extra_time", body); r.code != 400 {
			t.Errorf("set_extra_time with %s: %d", name, r.code)
		}
	}
	got := obj(t, must(t, s.adm().ad("set_extra_time", map[string]any{"submission": s.sub, "minutes": "20"})))
	if got["additional_time_given"] != float64(20) {
		t.Fatalf("extra time: %v", got)
	}

	// Reassignment only to examiners of the schedule.
	if r := s.adm().ad("reassign_submission", map[string]any{"submission": s.sub}); r.code != 400 {
		t.Fatalf("reassign to nobody: %d", r.code)
	}
	if r := s.adm().ad("reassign_submission", map[string]any{"submission": s.sub, "proctor": "cand@example.com"}); r.code != 400 {
		t.Fatalf("reassign to a non-examiner: %d", r.code)
	}
	got = obj(t, must(t, s.adm().ad("reassign_submission", map[string]any{"submission": s.sub, "proctor": "proctor@example.com"})))
	if got["assigned_proctor"] != "proctor@example.com" {
		t.Fatalf("reassigned: %v", got)
	}
}

func TestAdminScheduleOperations(t *testing.T) {
	s := newSitting(t)

	// A second schedule with one candidate, to see it is left alone.
	second := s.mkSchedule("Second sitting", s.exam, 3)
	s.user("elsewhere@example.com", pw)
	must(t, s.adm().ad("add_candidates", map[string]any{"schedule": second, "emails": []string{"elsewhere@example.com"}}))
	elsewhere := arr(t, obj(t, must(t, s.adm().ad("get_submissions", map[string]any{"schedule": second})))["submissions"])[0].(map[string]any)["name"]

	scheds := arr(t, must(t, s.adm().ad("get_schedules", map[string]any{})))
	if len(scheds) != 2 {
		t.Fatalf("schedules: %v", scheds)
	}
	b := obj(t, must(t, s.adm().ad("get_schedule_board", map[string]any{"schedule": s.sched})))
	if obj(t, b["counts"])[models.SubRegistered] != float64(2) || len(arr(t, b["submissions"])) != 2 ||
		!strings.Contains(b["invite_link"].(string), "/exam/invite/") {
		t.Fatalf("board: %v", b)
	}
	if r := s.adm().ad("get_schedule_board", map[string]any{"schedule": "nope"}); r.code != 404 {
		t.Fatalf("unknown schedule: %d", r.code)
	}

	// Bulk add: unknown addresses are reported, known ones enrolled once.
	s.user("extra@example.com", pw)
	if r := s.adm().ad("add_candidates", map[string]any{"schedule": s.sched, "emails": []string{}}); r.code != 400 {
		t.Fatalf("adding nobody: %d", r.code)
	}
	res := obj(t, must(t, s.adm().ad("add_candidates", map[string]any{"schedule": s.sched,
		"emails": []string{"extra@example.com", "cand@example.com", "not-an-address"}})))
	if res["added"] != float64(1) || res["duplicates"] != float64(1) || len(arr(t, res["invalid_users"])) != 1 {
		t.Fatalf("bulk add: %v", res)
	}

	if obj(t, must(t, s.adm().ad("recompute_schedule", map[string]any{"schedule": s.sched})))["updated"] != float64(0) {
		t.Fatal("recompute changed papers nobody sat")
	}

	// The download is CSV, as an attachment, and never cached.
	r := s.adm().get("/admin/export/results?schedule=" + s.sched)
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/csv") ||
		!strings.HasPrefix(r.hdr.Get("Content-Disposition"), `attachment; filename="results-`) || r.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("export: %d %v", r.code, r.hdr)
	}
	rows, err := csv.NewReader(strings.NewReader(r.body)).ReadAll()
	if err != nil || len(rows) != 4 || rows[0][2] != "Email" {
		t.Fatalf("export rows: %v %v", rows, err)
	}
	// Answers: nobody has started, so only the header row.
	r = s.adm().get("/admin/export/answers?schedule=" + s.sched)
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Disposition"), `attachment; filename="answers-`) || r.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("answers export: %d %v", r.code, r.hdr)
	}
	rows, err = csv.NewReader(strings.NewReader(r.body)).ReadAll()
	if err != nil || len(rows) != 1 || rows[0][8] != "Answer" {
		t.Fatalf("answers export rows: %v %v", rows, err)
	}
	if r := s.adm().get("/admin/export/answers?schedule=nope"); r.code != 404 {
		t.Fatalf("answers export of an unknown schedule: %d", r.code)
	}
	if r := s.adm().get("/admin/export/results?schedule=nope"); r.code != 404 {
		t.Fatalf("export of an unknown schedule: %d", r.code)
	}

	// Force terminate needs the name typed back.
	if r := s.adm().ad("terminate_schedule", map[string]any{"schedule": s.sched, "confirm": "yes"}); r.code != 400 {
		t.Fatalf("terminate without the name: %d", r.code)
	}
	n := obj(t, must(t, s.adm().ad("terminate_schedule", map[string]any{"schedule": s.sched, "confirm": s.sched})))
	if n["terminated"] != float64(3) {
		t.Fatalf("terminated: %v", n)
	}
	b = obj(t, must(t, s.adm().ad("get_schedule_board", map[string]any{"schedule": s.sched})))
	if obj(t, b["counts"])[models.SubTerminated] != float64(3) {
		t.Fatalf("board after terminate: %v", b["counts"])
	}
	// The other schedule was not touched.
	d := obj(t, must(t, s.adm().ad("get_submission", map[string]any{"submission": elsewhere})))
	if obj(t, d["submission"])["status"] != models.SubRegistered {
		t.Fatalf("another schedule's exam was terminated: %v", d["submission"])
	}
	// A closed attempt takes no extra time.
	if r := s.adm().ad("set_extra_time", map[string]any{"submission": s.sub, "minutes": 10}); r.code != 409 {
		t.Fatalf("extra time on a terminated exam: %d", r.code)
	}
}
