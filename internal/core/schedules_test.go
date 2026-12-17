package core_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The test clock starts at 2026-01-15 10:00 UTC.
func at(hours float64) string {
	return clock.Now().Add(time.Duration(hours * float64(time.Hour))).Format(time.RFC3339)
}

// mkExam creates a 60-minute exam with two questions. partner may be "".
func mkExam(t *testing.T, c *core.Core, title, partner string) *models.Exam {
	t.Helper()
	cat := "Cat for " + title
	mkCategory(t, c, staff, cat)
	fill(t, c, staff, cat, 2, 1)
	in := examIn(title, row(cat, 2, 1))
	if partner != "" {
		in.Partner = sp(partner)
	}
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	return e
}

func mkSchedule(t *testing.T, c *core.Core, name, exam string, startsInHours float64) *models.Schedule {
	t.Helper()
	s, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: name, Exam: exam, StartDateTime: sp(at(startsInHours))})
	noErr(t, err)
	return s
}

func statuses(t *testing.T, c *core.Core, schedule string) map[string]string {
	t.Helper()
	list, err := c.ScheduleCandidates(staff, schedule)
	noErr(t, err)
	out := map[string]string{}
	for _, r := range list {
		out[r.Candidate] = r.Status
	}
	return out
}

func TestScheduleStatusAndEnd(t *testing.T) {
	start := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	fixed := models.Schedule{StartDateTime: models.NewDateTime(start), Duration: 60, ScheduleType: models.ScheduleFixed, ScheduleExpireInDays: 7}
	flex := fixed
	flex.ScheduleType = models.ScheduleFlexible

	if got := fixed.End(); !got.Equal(start.Add(time.Hour)) {
		t.Fatalf("fixed end = %v", got)
	}
	// Flexible: the window plus a full exam for someone who starts last minute.
	if got := flex.End(); !got.Equal(start.AddDate(0, 0, 7).Add(time.Hour)) {
		t.Fatalf("flexible end = %v", got)
	}

	cases := []struct {
		s     models.Schedule
		now   time.Time
		extra int
		want  string
	}{
		{fixed, start.Add(-time.Second), 0, models.StatusUpcoming},
		{fixed, start, 0, models.StatusOngoing},
		{fixed, start.Add(time.Hour), 0, models.StatusOngoing},
		{fixed, start.Add(time.Hour + time.Second), 0, models.StatusCompleted},
		{fixed, start.Add(time.Hour + time.Second), 10, models.StatusOngoing},
		{fixed, start.Add(71 * time.Minute), 10, models.StatusCompleted},
		{flex, start.Add(3 * 24 * time.Hour), 0, models.StatusOngoing},
		{flex, start.AddDate(0, 0, 7).Add(30 * time.Minute), 0, models.StatusOngoing},
		{flex, start.AddDate(0, 0, 7).Add(61 * time.Minute), 0, models.StatusCompleted},
	}
	for i, tc := range cases {
		if got := tc.s.StatusAt(tc.now, tc.extra); got != tc.want {
			t.Errorf("case %d: status = %s, want %s", i, got, tc.want)
		}
	}
}

func TestDateTimeJSON(t *testing.T) {
	d := models.NewDateTime(time.Date(2026, 3, 1, 9, 5, 7, 0, time.Local))
	b, err := json.Marshal(d)
	noErr(t, err)
	if string(b) != `"2026-03-01 09:05:07"` {
		t.Fatalf("DateTime JSON = %s", b)
	}
	b, _ = json.Marshal(models.DateTime{})
	if string(b) != "null" || (models.DateTime{}).String() != "" {
		t.Fatalf("zero DateTime JSON = %s", b)
	}
	var s models.DateTime
	if err := s.Scan("text"); err == nil {
		t.Fatal("scanned a string into DateTime")
	}
	noErr(t, s.Scan(nil))
	if v, _ := s.Value(); v != nil {
		t.Fatal("zero DateTime should store NULL")
	}
}

func TestScheduleSave(t *testing.T) {
	c := setup(t)
	e := mkExam(t, c, "Net", "")

	bad := map[string]core.ScheduleInput{
		"no name":        {Exam: e.ID, StartDateTime: sp(at(1))},
		"long name":      {ScheduleName: strings.Repeat("x", 141), Exam: e.ID, StartDateTime: sp(at(1))},
		"no exam":        {ScheduleName: "S", StartDateTime: sp(at(1))},
		"unknown exam":   {ScheduleName: "S", Exam: "ghost", StartDateTime: sp(at(1))},
		"no start":       {ScheduleName: "S", Exam: e.ID},
		"bad start":      {ScheduleName: "S", Exam: e.ID, StartDateTime: sp("soon")},
		"bad type":       {ScheduleName: "S", Exam: e.ID, StartDateTime: sp(at(1)), ScheduleType: sp("Rolling")},
		"flexible 0 day": {ScheduleName: "S", Exam: e.ID, StartDateTime: sp(at(1)), ScheduleType: sp("Flexible"), ScheduleExpireInDays: fi(0)},
		"too many days":  {ScheduleName: "S", Exam: e.ID, StartDateTime: sp(at(1)), ScheduleExpireInDays: fi(400)},
		"long badge":     {ScheduleName: "S", Exam: e.ID, StartDateTime: sp(at(1)), Badge: sp(strings.Repeat("b", 41))},
	}
	for name, in := range bad {
		if _, err := c.SaveSchedule(staff, in); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}

	s := mkSchedule(t, c, " Jan Batch ", e.ID, 2)
	if s.ID != "Jan Batch" || s.ExamID != e.ID || s.ExamTitle != "Net" || s.Duration != 60 || len(s.ShortUUID) != 8 {
		t.Fatalf("unexpected schedule: %+v", s)
	}
	if s.ScheduleType != models.ScheduleFixed || s.Badge != "Exam" || s.Status != models.StatusUpcoming || s.CandidateCount != 0 {
		t.Fatalf("defaults wrong: %+v", s)
	}
	if !s.EndDateTime.Equal(s.StartDateTime.Add(time.Hour)) {
		t.Fatalf("end = %v", s.EndDateTime)
	}
	if got := c.InviteLink(s); got != "http://invigil.test/exam/invite/"+s.ShortUUID {
		t.Fatalf("invite link = %s", got)
	}
	_, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "Jan Batch", Exam: e.ID, StartDateTime: sp(at(5))})
	wantCode(t, err, 409)

	// Update: only the supplied fields change.
	up, err := c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, ScheduleType: sp("Flexible"), ScheduleExpireInDays: fi(3), Badge: sp("Mock"), AutoAssignBatchUsers: fb(true)})
	noErr(t, err)
	if up.ScheduleType != "Flexible" || up.ScheduleExpireInDays != 3 || up.Badge != "Mock" || !up.AutoAssignBatchUsers ||
		!up.StartDateTime.Equal(s.StartDateTime.Time) || up.ShortUUID != s.ShortUUID {
		t.Fatalf("update wrong: %+v", up)
	}
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: "ghost", Badge: sp("x")})
	wantCode(t, err, 404)

	// The start can move while the schedule is upcoming, not after it started.
	up, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, StartDateTime: sp(at(4))})
	noErr(t, err)
	if !up.StartDateTime.Equal(clock.Now().Add(4 * time.Hour)) {
		t.Fatalf("start not moved: %v", up.StartDateTime)
	}
	clock.Advance(5 * time.Hour)
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, StartDateTime: sp(at(2))})
	wantCode(t, err, 400)
	// Resending the unchanged start with other edits is fine.
	same := up.StartDateTime.Format(time.RFC3339)
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s.ID, StartDateTime: &same, Badge: sp("Live")})
	noErr(t, err)

	byUUID, err := c.GetScheduleByUUID(s.ShortUUID)
	noErr(t, err)
	if byUUID.ID != s.ID || byUUID.Status != models.StatusOngoing {
		t.Fatalf("by uuid: %+v", byUUID)
	}
	_, err = c.GetScheduleByUUID("nope")
	wantCode(t, err, 404)

	noErr(t, c.DeleteSchedule(staff, s.ID))
	wantCode(t, c.DeleteSchedule(staff, s.ID), 404)
}

func TestScheduleListsAndConflicts(t *testing.T) {
	c := setup(t)
	e := mkExam(t, c, "Net", "")
	other := mkExam(t, c, "Sec", "")

	mkSchedule(t, c, "past", e.ID, -5)    // 05:00-06:00, completed
	mkSchedule(t, c, "live", e.ID, -0.5)  // 09:30-10:30, ongoing
	mkSchedule(t, c, "next", other.ID, 3) // 13:00-14:00, upcoming
	_, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "window", Exam: other.ID, StartDateTime: sp(at(-48)),
		ScheduleType: sp("Flexible"), ScheduleExpireInDays: fi(7)}) // open for a week, ongoing
	noErr(t, err)

	all, err := c.QuerySchedules(staff, "")
	noErr(t, err)
	got := []string{}
	for _, s := range all {
		got = append(got, s.ID+":"+s.Status)
	}
	if strings.Join(got, " ") != "window:Ongoing past:Completed live:Ongoing next:Upcoming" {
		t.Fatalf("schedules: %v", got)
	}
	forExam, _ := c.QuerySchedules(staff, e.ID)
	if len(forExam) != 2 {
		t.Fatalf("exam filter returned %d", len(forExam))
	}
	ongoing, err := c.OngoingSchedules(staff)
	noErr(t, err)
	if len(ongoing) != 2 || ongoing[0].ID != "window" || ongoing[1].ID != "live" {
		t.Fatalf("ongoing: %d", len(ongoing))
	}

	names := func(start float64, mins int, exclude string) string {
		list, err := c.ConflictingSchedules(staff, clock.Now().Add(time.Duration(start*float64(time.Hour))), mins, exclude)
		noErr(t, err)
		out := []string{}
		for _, s := range list {
			out = append(out, s.ID)
		}
		return strings.Join(out, ",")
	}
	// 13:30-14:30 overlaps "next" and the week-long window.
	if got := names(3.5, 60, ""); got != "window,next" {
		t.Fatalf("conflicts = %q", got)
	}
	if got := names(3.5, 60, "next"); got != "window" {
		t.Fatalf("conflicts with exclude = %q", got)
	}
	// Back-to-back is not a conflict: 14:00-15:00 after "next" ends at 14:00.
	if got := names(4, 60, "window"); got != "" {
		t.Fatalf("adjacent schedules reported as conflict: %q", got)
	}
	// 12:00-13:00 ends exactly when "next" starts.
	if got := names(2, 60, "window"); got != "" {
		t.Fatalf("adjacent schedules reported as conflict: %q", got)
	}
}

func TestScheduleTenantIsolationAndStaffOnly(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	ae := mkExam(t, c, "Acme Exam", "Acme")
	be := mkExam(t, c, "Beta Exam", "Beta")
	as := mkSchedule(t, c, "acme-s", ae.ID, 1)
	bs := mkSchedule(t, c, "beta-s", be.ID, 1)

	// Partners cannot create, edit or delete schedules, or set examiners/batches.
	_, err := c.SaveSchedule(acme, core.ScheduleInput{ScheduleName: "sneaky", Exam: ae.ID, StartDateTime: sp(at(1))})
	wantCode(t, err, 403)
	_, err = c.SaveSchedule(acme, core.ScheduleInput{Name: as.ID, Badge: sp("x")})
	wantCode(t, err, 403)
	wantCode(t, c.DeleteSchedule(acme, as.ID), 403)
	_, err = c.SetScheduleExaminers(acme, as.ID, nil)
	wantCode(t, err, 403)
	_, err = c.SetScheduleBatches(acme, as.ID, nil)
	wantCode(t, err, 403)

	// A partner sees and reads only its own schedules.
	list, err := c.QuerySchedules(acme, "")
	noErr(t, err)
	if len(list) != 1 || list[0].ID != as.ID {
		t.Fatalf("acme sees %d schedules", len(list))
	}
	_, err = c.GetSchedule(acme, as.ID)
	noErr(t, err)
	for name, fn := range map[string]func() error{
		"get":        func() error { _, err := c.GetSchedule(acme, bs.ID); return err },
		"candidates": func() error { _, err := c.ScheduleCandidates(acme, bs.ID); return err },
		"examiners":  func() error { _, err := c.ScheduleExaminers(acme, bs.ID); return err },
		"batches":    func() error { _, err := c.ScheduleBatches(acme, bs.ID); return err },
		"add":        func() error { _, err := c.AddCandidates(acme, bs.ID, []string{"x@example.com"}, ""); return err },
	} {
		if err := fn(); core.ErrCode(err) != 403 {
			t.Errorf("%s on another tenant's schedule: got %v, want 403", name, err)
		}
	}
	conf, _ := c.ConflictingSchedules(beta, clock.Now(), 600, "")
	if len(conf) != 1 || conf[0].ID != bs.ID {
		t.Fatalf("conflict check leaked other tenants' schedules: %d", len(conf))
	}
}

func TestExaminersAndBalancing(t *testing.T) {
	c := setup(t)
	// A subjective exam needs evaluators as well as proctors.
	mkCategory(t, c, staff, "Sub")
	for i := 0; i < 2; i++ {
		_, err := c.CreateQuestion(staff, inputQ("Sub", fmt.Sprintf("s%d", i), 1))
		noErr(t, err)
	}
	in := examIn("Subjective", row("Sub", 2, 1))
	in.QuestionType = sp(models.TypeUserInput)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	s := mkSchedule(t, c, "sched", e.ID, 1)

	p1 := mkUser(t, c, "p1@example.com")
	p2 := mkUser(t, c, "p2@example.com")
	ev := mkUser(t, c, "ev@example.com")

	for name, in := range map[string][]core.ExaminerInput{
		"unknown user": {{Examiner: "ghost@example.com", CanProctor: true}},
		"bad email":    {{Examiner: "nope", CanProctor: true}},
		"no duty":      {{Examiner: p1.Email}},
		"listed twice": {{Examiner: p1.Email, CanProctor: true}, {UserID: p1.ID, CanEvaluate: true}},
	} {
		if _, err := c.SetScheduleExaminers(staff, s.ID, in); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}
	_, err = c.SetScheduleExaminers(staff, "ghost", nil)
	wantCode(t, err, 404)

	// Six candidates registered before any examiner exists: unassigned.
	emails := []string{}
	for i := 0; i < 6; i++ {
		u := mkUser(t, c, fmt.Sprintf("c%d@example.com", i), models.RoleCandidate)
		emails = append(emails, u.Email)
	}
	res, err := c.AddCandidates(staff, s.ID, emails, "")
	noErr(t, err)
	if res.Added != 6 {
		t.Fatalf("added %d", res.Added)
	}
	count := func() (proctors, evaluators map[string]int) {
		list, err := c.ScheduleCandidates(staff, s.ID)
		noErr(t, err)
		proctors, evaluators = map[string]int{}, map[string]int{}
		for _, r := range list {
			if r.AssignedProctor != nil {
				proctors[*r.AssignedProctor]++
			}
			if r.AssignedEvaluator != nil {
				evaluators[*r.AssignedEvaluator]++
			}
		}
		return
	}
	if p, e := count(); len(p) != 0 || len(e) != 0 {
		t.Fatalf("assigned without examiners: %v %v", p, e)
	}

	// Setting examiners rebalances existing submissions and grants roles.
	ex, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{
		{Examiner: p1.Email, CanProctor: true},
		{UserID: p2.ID, CanProctor: true},
		{Examiner: ev.Email, CanEvaluate: true},
	})
	noErr(t, err)
	if len(ex) != 3 {
		t.Fatalf("%d examiners", len(ex))
	}
	p, evs := count()
	if p[p1.Email] != 3 || p[p2.Email] != 3 || evs[ev.Email] != 6 {
		t.Fatalf("unbalanced: proctors=%v evaluators=%v", p, evs)
	}
	if !mustUser(t, c, p1.ID).HasRole(models.RoleProctor) || mustUser(t, c, p1.ID).HasRole(models.RoleEvaluator) ||
		!mustUser(t, c, ev.ID).HasRole(models.RoleEvaluator) {
		t.Fatal("examiner roles not granted as assigned")
	}

	// New registrations go to the least-loaded proctor.
	late := mkUser(t, c, "late@example.com", models.RoleCandidate)
	_, err = c.AddCandidates(staff, s.ID, []string{late.Email}, "")
	noErr(t, err)
	late2 := mkUser(t, c, "late2@example.com", models.RoleCandidate)
	_, err = c.AddCandidates(staff, s.ID, []string{late2.Email}, "")
	noErr(t, err)
	p, evs = count()
	if p[p1.Email] != 4 || p[p2.Email] != 4 || evs[ev.Email] != 8 {
		t.Fatalf("new registrations unbalanced: %v %v", p, evs)
	}

	// Dropping a proctor moves their candidates to the remaining one.
	_, err = c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: p2.Email, CanProctor: true, CanEvaluate: true}})
	noErr(t, err)
	p, evs = count()
	if p[p1.Email] != 0 || p[p2.Email] != 8 || evs[p2.Email] != 8 || evs[ev.Email] != 0 {
		t.Fatalf("after removing examiners: %v %v", p, evs)
	}

	// An objective exam never gets evaluators assigned.
	obj := mkExam(t, c, "Objective", "")
	os := mkSchedule(t, c, "obj", obj.ID, 1)
	_, err = c.SetScheduleExaminers(staff, os.ID, []core.ExaminerInput{{Examiner: ev.Email, CanProctor: true, CanEvaluate: true}})
	noErr(t, err)
	_, err = c.AddCandidates(staff, os.ID, []string{late.Email}, "")
	noErr(t, err)
	list, _ := c.ScheduleCandidates(staff, os.ID)
	if list[0].AssignedProctor == nil || list[0].AssignedEvaluator != nil {
		t.Fatalf("objective exam assignment: %+v", list[0])
	}
}

func TestAddCandidatesRules(t *testing.T) {
	c := setup(t)
	e := mkExam(t, c, "Net", "")
	s := mkSchedule(t, c, "sched", e.ID, 1)
	a := mkUser(t, c, "a@example.com", models.RoleCandidate)
	b := mkUser(t, c, "b@example.com") // no candidate role yet
	off := mkUser(t, c, "off@example.com", models.RoleCandidate)
	noErr(t, c.SetUserEnabled(off.ID, false))

	res, err := c.AddCandidates(staff, s.ID, core.SplitEmails("a@example.com, B@example.com;\nghost@example.com not-an-email a@example.com off@example.com"), "")
	noErr(t, err)
	if res.Added != 2 || res.Duplicates != 0 || strings.Join(res.InvalidUsers, ",") != "ghost@example.com,not-an-email,off@example.com" {
		t.Fatalf("result: %+v", res)
	}
	// Registering grants the candidate role.
	if !mustUser(t, c, b.ID).HasRole(models.RoleCandidate) {
		t.Fatal("candidate role not granted on registration")
	}
	got, _ := c.GetSchedule(staff, s.ID)
	if got.CandidateCount != 2 {
		t.Fatalf("candidate count = %d", got.CandidateCount)
	}
	list, _ := c.ScheduleCandidates(staff, s.ID)
	if len(list) != 2 || list[0].Status != models.SubRegistered || list[0].ExamTotalMarks != 2 || list[0].ResultStatus != "NA" || len(list[0].ID) != 10 {
		t.Fatalf("candidate rows: %+v", list)
	}

	// Again: both are duplicates.
	res, err = c.AddCandidates(staff, s.ID, []string{a.Email, b.Email}, "")
	noErr(t, err)
	if res.Added != 0 || res.Duplicates != 2 {
		t.Fatalf("second add: %+v", res)
	}

	setStatus := func(email, status string) {
		t.Helper()
		_, err := tdb.Exec(`UPDATE submissions SET status = $1 WHERE schedule_id = $2 AND candidate_id = (SELECT id FROM users WHERE email = $3)`, status, s.ID, email)
		noErr(t, err)
	}
	countFor := func(email string) int {
		var n int
		noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM submissions WHERE schedule_id = $1 AND candidate_id = (SELECT id FROM users WHERE email = $2)`, s.ID, email))
		return n
	}

	// Every status that is still in play blocks a second registration.
	for _, st := range []string{models.SubStarted, models.SubSubmitted, models.SubNotAttempted} {
		setStatus(a.Email, st)
		res, err = c.AddCandidates(staff, s.ID, []string{a.Email}, "")
		noErr(t, err)
		if res.Added != 0 || res.Duplicates != 1 || countFor(a.Email) != 1 {
			t.Fatalf("status %s: re-registered: %+v", st, res)
		}
	}

	// A cancelled registration is revived, not duplicated.
	setStatus(a.Email, models.SubCancelled)
	res, err = c.AddCandidates(staff, s.ID, []string{a.Email}, "")
	noErr(t, err)
	if res.Added != 1 || countFor(a.Email) != 1 || statuses(t, c, s.ID)[a.Email] != models.SubRegistered {
		t.Fatalf("cancelled registration not revived: %+v", res)
	}

	// A terminated candidate can be given a fresh attempt.
	setStatus(a.Email, models.SubTerminated)
	res, err = c.AddCandidates(staff, s.ID, []string{a.Email}, "")
	noErr(t, err)
	if res.Added != 1 || countFor(a.Email) != 2 {
		t.Fatalf("terminated candidate not re-registered: %+v", res)
	}
	res, _ = c.AddCandidates(staff, s.ID, []string{a.Email}, "")
	if res.Duplicates != 1 || countFor(a.Email) != 2 {
		t.Fatalf("registered twice after termination: %+v", res)
	}

	// Nobody can be added once the schedule is over.
	clock.Advance(3 * time.Hour)
	_, err = c.AddCandidates(staff, s.ID, []string{b.Email}, "")
	wantCode(t, err, 400)
	_, err = c.AddCandidates(staff, "ghost", nil, "")
	wantCode(t, err, 404)
}

func TestBatches(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")

	_, err := c.CreateBatch(staff, " ", "")
	wantCode(t, err, 400)
	_, err = c.CreateBatch(staff, strings.Repeat("b", 141), "")
	wantCode(t, err, 400)
	b, err := c.CreateBatch(acme, " 2026 Interns ", " First cohort ")
	noErr(t, err)
	if b.ID != "2026 Interns" || b.Description != "First cohort" || b.PartnerID == nil || *b.PartnerID != "Acme" || b.UserCount != 0 {
		t.Fatalf("unexpected batch: %+v", b)
	}
	_, err = c.CreateBatch(beta, "2026 Interns", "")
	wantCode(t, err, 409)
	_, err = c.CreateBatch(beta, "Beta Batch", "")
	noErr(t, err)
	_, err = c.CreateBatch(staff, "Shared", "")
	noErr(t, err)

	// Tenant isolation.
	list, err := c.QueryBatches(acme)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != "2026 Interns" {
		t.Fatalf("acme sees %d batches", len(list))
	}
	all, _ := c.QueryBatches(staff)
	if len(all) != 3 {
		t.Fatalf("staff sees %d batches", len(all))
	}
	for name, fn := range map[string]func() error{
		"get":    func() error { _, err := c.GetBatch(acme, "Beta Batch"); return err },
		"users":  func() error { _, err := c.BatchUsers(acme, "Beta Batch"); return err },
		"add":    func() error { _, err := c.AddBatchUsers(acme, "Beta Batch", []string{"x@example.com"}); return err },
		"create": func() error { _, err := c.CreateBatchUsers(acme, "Beta Batch", "Invigil", nil); return err },
		"import": func() error {
			_, err := c.StartBatchImport(acme, "Beta Batch", "email,first_name\nx@example.com,X\n")
			return err
		},
		"import status": func() error { _, err := c.GetBatchImport(acme, "Beta Batch", 0); return err },
		"remove":        func() error { return c.RemoveBatchUser(acme, "Beta Batch", "x@example.com") },
		"update":        func() error { return c.UpdateBatch(acme, "Beta Batch", "x") },
		"delete":        func() error { return c.DeleteBatch(acme, "Beta Batch") },
		"shared":        func() error { _, err := c.GetBatch(acme, "Shared"); return err },
	} {
		if err := fn(); core.ErrCode(err) != 403 {
			t.Errorf("%s on another tenant's batch: got %v, want 403", name, err)
		}
	}
	_, err = c.GetBatch(acme, "ghost")
	wantCode(t, err, 404)

	// Adding existing users.
	u1 := mkUser(t, c, "u1@example.com", models.RoleCandidate)
	mkUser(t, c, "u2@example.com", models.RoleCandidate)
	res, err := c.AddBatchUsers(acme, b.ID, core.SplitEmails("u1@example.com; U2@example.com, ghost@example.com bad"))
	noErr(t, err)
	if res.Added != 2 || res.Skipped != 0 || strings.Join(res.NotFound, ",") != "ghost@example.com,bad" {
		t.Fatalf("add result: %+v", res)
	}
	res, _ = c.AddBatchUsers(acme, b.ID, []string{u1.Email})
	if res.Added != 0 || res.Skipped != 1 {
		t.Fatalf("re-add result: %+v", res)
	}

	// Creating users: new ones get an invitation, existing ones are added.
	mkUser(t, c, "existing@example.com")
	cres, err := c.CreateBatchUsers(acme, b.ID, "Invigil", []core.NewBatchUser{
		{Email: " New.One@Example.com ", FirstName: "New", LastName: "One"},
		{Email: "existing@example.com", FirstName: "Ex"},
		{Email: "not-an-email", FirstName: "Bad"},
		{Email: "noname@example.com"},
	})
	noErr(t, err)
	if cres.Created != 1 || cres.Skipped != 1 || len(cres.Errors) != 2 {
		t.Fatalf("create result: %+v", cres)
	}
	if cres.Errors[0].Error != "Invalid email format" || cres.Errors[1].Error != "First name is required" {
		t.Fatalf("errors: %+v", cres.Errors)
	}
	nu, err := c.GetUserByEmail("new.one@example.com")
	noErr(t, err)
	if !nu.HasRole(models.RoleCandidate) || nu.FullName != "New One" {
		t.Fatalf("created user: %+v", nu)
	}
	var mails int
	noErr(t, tdb.Get(&mails, `SELECT COUNT(*) FROM email_outbox WHERE recipient = 'new.one@example.com'`))
	if mails != 1 {
		t.Fatalf("%d invitation emails queued, want 1", mails)
	}
	noErr(t, tdb.Get(&mails, `SELECT COUNT(*) FROM email_outbox`))
	if mails != 1 {
		t.Fatalf("%d emails queued in total; existing users must not be emailed", mails)
	}
	tooMany := make([]core.NewBatchUser, core.MaxBatchUsersAtOnce+1)
	_, err = c.CreateBatchUsers(acme, b.ID, "Invigil", tooMany)
	wantCode(t, err, 400)

	members, err := c.BatchUsers(acme, b.ID)
	noErr(t, err)
	if len(members) != 4 {
		t.Fatalf("%d members, want 4", len(members))
	}
	got, _ := c.GetBatch(acme, b.ID)
	if got.UserCount != 4 {
		t.Fatalf("user count = %d", got.UserCount)
	}

	noErr(t, c.RemoveBatchUser(acme, b.ID, "U1@example.com"))
	wantCode(t, c.RemoveBatchUser(acme, b.ID, u1.Email), 404)
	wantCode(t, c.RemoveBatchUser(acme, b.ID, "ghost@example.com"), 404)
	wantCode(t, c.RemoveBatchUser(acme, b.ID, "bad"), 404)

	noErr(t, c.UpdateBatch(acme, b.ID, "Renamed cohort"))
	got, _ = c.GetBatch(acme, b.ID)
	if got.Description != "Renamed cohort" {
		t.Fatal("description not updated")
	}
	noErr(t, c.DeleteBatch(acme, b.ID))
	wantCode(t, c.DeleteBatch(acme, b.ID), 404)
	// Members keep their accounts.
	_, err = c.GetUserByEmail("u2@example.com")
	noErr(t, err)
}

func TestBatchRegistrationAndAutoAssign(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	e := mkExam(t, c, "Acme Exam", "Acme")
	s := mkSchedule(t, c, "sched", e.ID, 1)
	_, err := c.CreateBatch(acme, "A", "")
	noErr(t, err)
	_, err = c.CreateBatch(beta, "B", "")
	noErr(t, err)

	for i := 0; i < 3; i++ {
		mkUser(t, c, fmt.Sprintf("m%d@example.com", i), models.RoleCandidate)
	}
	_, err = c.AddBatchUsers(acme, "A", []string{"m0@example.com", "m1@example.com"})
	noErr(t, err)

	// A partner adds its own batch to its own schedule, not someone else's batch.
	_, err = c.AddCandidates(acme, s.ID, nil, "B")
	wantCode(t, err, 403)
	_, err = c.AddCandidates(acme, s.ID, nil, "ghost")
	wantCode(t, err, 404)
	res, err := c.AddCandidates(acme, s.ID, []string{"m0@example.com"}, "A")
	noErr(t, err)
	if res.Added != 2 || res.Duplicates != 1 {
		t.Fatalf("email + batch: %+v", res)
	}
	list, _ := c.ScheduleCandidates(acme, s.ID)
	withBatch := 0
	for _, r := range list {
		if r.Batch != nil && *r.Batch == "A" {
			withBatch++
		}
	}
	if len(list) != 2 || withBatch != 1 {
		t.Fatalf("candidates=%d from batch=%d", len(list), withBatch)
	}

	// Assigning batches to a schedule registers their members.
	s2 := mkSchedule(t, c, "sched2", e.ID, 2)
	_, err = c.SetScheduleBatches(staff, s2.ID, []string{"ghost"})
	wantCode(t, err, 400)
	r2, err := c.SetScheduleBatches(staff, s2.ID, []string{"A", " A ", ""})
	noErr(t, err)
	if r2.Added != 2 {
		t.Fatalf("set batches: %+v", r2)
	}
	assigned, _ := c.ScheduleBatches(staff, s2.ID)
	if len(assigned) != 1 || assigned[0] != "A" {
		t.Fatalf("assigned batches: %v", assigned)
	}

	// Without auto-assign, a new batch member is not registered.
	_, err = c.AddBatchUsers(acme, "A", []string{"m2@example.com"})
	noErr(t, err)
	if _, ok := statuses(t, c, s2.ID)["m2@example.com"]; ok {
		t.Fatal("new member registered although auto-assign is off")
	}

	// With auto-assign, new members (added or created) are registered.
	_, err = c.SaveSchedule(staff, core.ScheduleInput{Name: s2.ID, AutoAssignBatchUsers: fb(true)})
	noErr(t, err)
	mkUser(t, c, "m3@example.com", models.RoleCandidate)
	_, err = c.AddBatchUsers(acme, "A", []string{"m3@example.com"})
	noErr(t, err)
	_, err = c.CreateBatchUsers(acme, "A", "Invigil", []core.NewBatchUser{{Email: "fresh@example.com", FirstName: "Fresh"}})
	noErr(t, err)
	st := statuses(t, c, s2.ID)
	if st["m3@example.com"] != models.SubRegistered || st["fresh@example.com"] != models.SubRegistered {
		t.Fatalf("auto-assign did not register new members: %v", st)
	}
	if _, ok := statuses(t, c, s.ID)["m3@example.com"]; ok {
		t.Fatal("auto-assign registered into a schedule the batch is not assigned to")
	}

	// A finished schedule no longer auto-enrols.
	clock.Advance(24 * time.Hour)
	mkUser(t, c, "m4@example.com", models.RoleCandidate)
	_, err = c.AddBatchUsers(acme, "A", []string{"m4@example.com"})
	noErr(t, err)
	if _, ok := statuses(t, c, s2.ID)["m4@example.com"]; ok {
		t.Fatal("registered into a completed schedule")
	}

	// Clearing the assignment keeps existing registrations.
	_, err = c.SetScheduleBatches(staff, s2.ID, nil)
	noErr(t, err)
	if len(statuses(t, c, s2.ID)) != 4 {
		t.Fatalf("registrations dropped when the batch was unassigned: %v", statuses(t, c, s2.ID))
	}
}

func TestSearchCandidates(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	_, err := c.CreateBatch(acme, "A", "")
	noErr(t, err)
	e := mkExam(t, c, "Beta Exam", "Beta")
	s := mkSchedule(t, c, "bs", e.ID, 1)

	mkUser(t, c, "alice@example.com", models.RoleCandidate)  // in Acme's batch
	mkUser(t, c, "alan@example.com", models.RoleCandidate)   // registered for Beta's exam
	mkUser(t, c, "albert@example.com", models.RoleCandidate) // nobody's
	mkUser(t, c, "alfred@example.com", models.RoleManager)   // not a candidate
	gone := mkUser(t, c, "aldous@example.com", models.RoleCandidate)
	noErr(t, c.SetUserEnabled(gone.ID, false))
	_, err = c.AddBatchUsers(acme, "A", []string{"alice@example.com"})
	noErr(t, err)
	_, err = c.AddCandidates(staff, s.ID, []string{"alan@example.com"}, "")
	noErr(t, err)

	find := func(sc core.Scope, q string) string {
		list, err := c.SearchCandidates(sc, q, 0)
		noErr(t, err)
		out := []string{}
		for _, u := range list {
			out = append(out, u.Name)
		}
		return strings.Join(out, ",")
	}
	if got := find(staff, "al"); got != "alan@example.com,albert@example.com,alice@example.com" {
		t.Fatalf("staff search = %q", got)
	}
	// A partner cannot enumerate users outside its own batches and exams.
	if got := find(acme, "al"); got != "alice@example.com" {
		t.Fatalf("acme search = %q", got)
	}
	if got := find(beta, "AL"); got != "alan@example.com" {
		t.Fatalf("beta search = %q", got)
	}
	if got := find(staff, "a"); got != "" {
		t.Fatalf("one-letter query returned %q", got)
	}
	if got := find(staff, "test user"); !strings.Contains(got, "albert@example.com") {
		t.Fatalf("name search = %q", got)
	}
}

func TestSplitEmails(t *testing.T) {
	got := core.SplitEmails(" A@x.io, b@x.io;c@x.io\n\td@x.io  a@x.io ,, ")
	if strings.Join(got, "|") != "a@x.io|b@x.io|c@x.io|d@x.io" {
		t.Fatalf("SplitEmails = %v", got)
	}
	if len(core.SplitEmails("")) != 0 {
		t.Fatal("empty input")
	}
}
