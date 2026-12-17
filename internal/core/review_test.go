package core_test

import (
	"strconv"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestReviewIsForStaff(t *testing.T) {
	w := newWatched(t)
	c := w.c
	for name, u := range map[string]*models.User{"candidate": w.a, "proctor": w.p1, "nobody": nil} {
		_, _, err := c.QuerySubmissions(u, core.SubmissionFilter{})
		wantCode(t, err, 403)
		_, err = c.SubmissionDetail(u, w.aID)
		wantCode(t, err, 403)
		_, err = c.GrantExtraTime(u, w.aID, 10)
		wantCode(t, err, 403)
		_, err = c.TerminateSchedule(u, w.s.ID, w.s.ID)
		wantCode(t, err, 403)
		_, err = c.RecomputeSchedule(u, w.s.ID)
		wantCode(t, err, 403)
		_, err = c.ExportResults(u, w.s.ID)
		wantCode(t, err, 403)
		_, err = c.ExportAnswers(u, w.s.ID)
		wantCode(t, err, 403)
		// Someone who runs no exams has no operations block on the dashboard.
		ops, err := c.DashboardOperations(u)
		noErr(t, err)
		if ops != nil {
			t.Errorf("%s gets dashboard operations: %+v", name, ops)
		}
		_, err = c.ScheduleBoard(u, w.s.ID)
		if core.ErrCode(err) != 403 {
			t.Errorf("%s opens the schedule board: %v", name, err)
		}
	}
	if st := statuses(t, c, w.s.ID); st["a@example.com"] != models.SubRegistered {
		t.Fatalf("a refused call changed something: %v", st)
	}
}

func TestQuerySubmissionsAndDetail(t *testing.T) {
	w := newWatched(t)
	c, mgr := w.c, boss(t, w.c)

	list, total, err := c.QuerySubmissions(mgr, core.SubmissionFilter{})
	noErr(t, err)
	if total != 3 || len(list) != 3 {
		t.Fatalf("all: %d %d", total, len(list))
	}
	for name, f := range map[string]core.SubmissionFilter{
		"by email":    {Search: "B@EXAMPLE"},
		"by id":       {Search: w.bID},
		"by schedule": {Schedule: w.s.ID, Search: "b@"},
	} {
		list, total, err = c.QuerySubmissions(mgr, f)
		noErr(t, err)
		if total != 1 || list[0].ID != w.bID || list[0].Candidate != "b@example.com" || list[0].ExamTitle != "Watched" ||
			list[0].AssignedProctor == nil || *list[0].AssignedProctor != "p2@example.com" {
			t.Fatalf("%s: %d %+v", name, total, list)
		}
	}
	list, total, err = c.QuerySubmissions(mgr, core.SubmissionFilter{Schedule: "nope"})
	noErr(t, err)
	if total != 0 || len(list) != 0 {
		t.Fatalf("unknown schedule: %d", total)
	}

	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(w.a, w.aID)
	noErr(t, err)
	list, total, err = c.QuerySubmissions(mgr, core.SubmissionFilter{Status: models.SubStarted})
	noErr(t, err)
	if total != 1 || list[0].ID != w.aID || list[0].ExamStartedTime == nil {
		t.Fatalf("started: %d %+v", total, list)
	}
	_, _, err = c.QuerySubmissions(mgr, core.SubmissionFilter{Status: "Sideways"})
	wantCode(t, err, 400)

	// Paging: one per page, newest first, the total stays whole.
	seen := map[string]bool{}
	for off := 0; off < 3; off++ {
		list, total, err = c.QuerySubmissions(mgr, core.SubmissionFilter{Offset: off, Limit: 1})
		noErr(t, err)
		if total != 3 || len(list) != 1 {
			t.Fatalf("page %d: %d %d", off, total, len(list))
		}
		seen[list[0].ID] = true
	}
	if len(seen) != 3 {
		t.Fatalf("pages overlap: %v", seen)
	}

	d, err := c.SubmissionDetail(mgr, w.aID)
	noErr(t, err)
	if d.Submission.ID != w.aID || d.ExamTitle != "Watched" || d.ExamTotalMarks != 2 || d.ScheduleStatus != models.StatusOngoing ||
		len(d.Examiners) != 2 {
		t.Fatalf("detail: %+v", d)
	}
	_, err = c.SubmissionDetail(mgr, "nope")
	wantCode(t, err, 404)
}

func TestGrantExtraTime(t *testing.T) {
	w := newWatched(t)
	c, mgr := w.c, boss(t, w.c)
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(w.a, w.aID)
	noErr(t, err)

	for _, bad := range []int{-1, core.MaxExtraMinutes + 1} {
		_, err = c.GrantExtraTime(mgr, w.aID, bad)
		wantCode(t, err, 400)
	}
	_, err = c.GrantExtraTime(mgr, "nope", 5)
	wantCode(t, err, 404)

	got, err := c.GrantExtraTime(mgr, w.aID, 30)
	noErr(t, err)
	if got.AdditionalTimeGiven != 30 {
		t.Fatalf("extra: %d", got.AdditionalTimeGiven)
	}
	// The exam lasts an hour by default: with 30 more minutes the paper is
	// still open when the others have run out.
	e, err := c.GetExam(staff, w.s.ExamID)
	noErr(t, err)
	clock.Advance(time.Duration(e.Duration)*time.Minute + 10*time.Minute)
	_, err = c.Sweep(100)
	noErr(t, err)
	st := statuses(t, c, w.s.ID)
	if st["a@example.com"] != models.SubStarted || st["b@example.com"] != models.SubNotAttempted {
		t.Fatalf("after the schedule end: %v", st)
	}
	d, err := c.SubmissionDetail(mgr, w.aID)
	noErr(t, err)
	if d.ScheduleStatus != models.StatusOngoing {
		t.Fatalf("schedule for the candidate with extra time: %s", d.ScheduleStatus)
	}

	// The value replaces the earlier one; a closed attempt takes none.
	got, err = c.GrantExtraTime(mgr, w.aID, 15)
	noErr(t, err)
	if got.AdditionalTimeGiven != 15 {
		t.Fatalf("replaced: %d", got.AdditionalTimeGiven)
	}
	_, err = c.GrantExtraTime(mgr, w.bID, 15)
	wantCode(t, err, 409)
	if sub(t, c, w.bID).AdditionalTimeGiven != 0 {
		t.Fatal("a closed attempt got extra time")
	}
}

func TestTerminateSchedule(t *testing.T) {
	w := newWatched(t)
	c, mgr := w.c, boss(t, w.c)
	clock.Advance(61 * time.Minute)
	sit(t, c, w.s.ID, "done@example.com")
	done, err := c.GetUserByEmail("done@example.com")
	noErr(t, err)
	doneID := sub0(t, c, w.s.ID, "done@example.com")
	_, err = c.EndExam(done, doneID)
	noErr(t, err)
	_, err = c.StartExam(w.a, w.aID)
	noErr(t, err)

	// The name has to be typed back.
	for _, confirm := range []string{"", "yes", w.s.ID + "x"} {
		_, err = c.TerminateSchedule(mgr, w.s.ID, confirm)
		wantCode(t, err, 400)
	}
	_, err = c.TerminateSchedule(mgr, "nope", "nope")
	wantCode(t, err, 404)
	if st := statuses(t, c, w.s.ID); st["a@example.com"] != models.SubStarted {
		t.Fatalf("terminated without confirmation: %v", st)
	}

	n, err := c.TerminateSchedule(mgr, w.s.ID, " "+w.s.ID+" ")
	noErr(t, err)
	st := statuses(t, c, w.s.ID)
	if n != 3 || st["a@example.com"] != models.SubTerminated || st["b@example.com"] != models.SubTerminated ||
		st["c@example.com"] != models.SubTerminated || st["done@example.com"] != models.SubSubmitted {
		t.Fatalf("terminated %d: %v", n, st)
	}
	// Nothing left to end.
	n, err = c.TerminateSchedule(mgr, w.s.ID, w.s.ID)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("second run ended %d", n)
	}

	// A manager sees the exams in their charge, but not the user count or
	// the submissions list, which belong to admins.
	o, err := c.DashboardOperations(mgr)
	noErr(t, err)
	if o.Site || o.InProgress != 0 || o.UpcomingSchedules != 0 || o.Users != 0 || o.Recent != nil ||
		len(o.Running) != 1 || o.Running[0].ID != w.s.ID || o.Running[0].Sitting != 0 || o.Running[0].Submitted != 1 {
		t.Fatalf("operations: %+v", o)
	}
	// Fourteen days, oldest first, ending today; every started exam is counted.
	started := 0
	for _, d := range o.Daily {
		started += d.Started
	}
	if len(o.Daily) != 14 || o.Daily[13].Day != clock.Now().UTC().Format("2006-01-02") || o.Daily[0].Day >= o.Daily[13].Day ||
		started == 0 || o.Daily[13].Started != started {
		t.Fatalf("daily: %+v", o.Daily)
	}

	b, err := c.ScheduleBoard(mgr, w.s.ID)
	noErr(t, err)
	if b.Counts[models.SubTerminated] != 3 || b.Counts[models.SubSubmitted] != 1 || len(b.Submissions) != 4 || b.Truncated ||
		b.Schedule.ID != w.s.ID || b.InviteLink == "" {
		t.Fatalf("board: %+v", b)
	}
	_, err = c.ScheduleBoard(mgr, "nope")
	wantCode(t, err, 404)
}

func TestRecomputeAndExport(t *testing.T) {
	c := setup(t)
	mgr := boss(t, c)
	e := paper(t, c, "Recount", nil)
	s := mkSchedule(t, c, "recount", e.ID, 1)
	clock.Advance(61 * time.Minute)
	u, id := sit(t, c, s.ID, "=cmd@example.com")
	_, err := c.EndExam(u, id)
	noErr(t, err)
	enrol(t, c, s.ID, "late@example.com")
	if got := sub(t, c, id); got.TotalMarks != 1 || got.ResultStatus != models.ResultPassed {
		t.Fatalf("first score: %+v", got)
	}

	// Nothing changed: nothing is rewritten.
	n, err := c.RecomputeSchedule(mgr, s.ID)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("recomputed %d unchanged papers", n)
	}
	// The pass mark is raised: one of two is no longer a pass.
	in := examIn("Recount", row("Cat for Recount", 2, 1))
	in.PassPercentage = ff(60)
	_, err = c.SaveExam(staff, e.ID, in)
	noErr(t, err)
	n, err = c.RecomputeSchedule(mgr, s.ID)
	noErr(t, err)
	if got := sub(t, c, id); n != 1 || got.TotalMarks != 1 || got.ResultStatus != models.ResultFailed {
		t.Fatalf("recomputed %d: %+v", n, got)
	}
	_, err = c.RecomputeSchedule(mgr, "nope")
	wantCode(t, err, 404)

	rows, err := c.ExportResults(mgr, s.ID)
	noErr(t, err)
	if len(rows) != 3 || rows[0][0] != "Submission" || len(rows[1]) != len(rows[0]) {
		t.Fatalf("export: %v", rows)
	}
	var mine []string
	for _, r := range rows[1:] {
		if r[0] == id {
			mine = r
		}
	}
	// An address that a spreadsheet would run as a formula is quoted.
	if mine == nil || mine[2] != "'=cmd@example.com" || mine[3] != models.SubSubmitted || mine[4] != "1" || mine[5] != "2" ||
		mine[6] != models.ResultFailed || mine[11] == "" || mine[12] == "" {
		t.Fatalf("export row: %v", mine)
	}
	_, err = c.ExportResults(mgr, "nope")
	wantCode(t, err, 404)

	// One row per question of the paper that was sat; the candidate who
	// never started has no answers.
	ans, err := c.ExportAnswers(mgr, s.ID)
	noErr(t, err)
	if len(ans) < 2 || ans[0][8] != "Answer" {
		t.Fatalf("answers export: %v", ans)
	}
	for i, r := range ans[1:] {
		if len(r) != len(ans[0]) || r[0] != id || r[2] != "'=cmd@example.com" || r[4] != strconv.Itoa(i+1) || r[6] == "" {
			t.Fatalf("answers export row %d: %v", i, r)
		}
	}
	_, err = c.ExportAnswers(mgr, "nope")
	wantCode(t, err, 404)
}
