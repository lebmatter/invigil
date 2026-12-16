package core_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func flexible(t *testing.T, c *core.Core, name, exam string, startsInHours float64, days int) *models.Schedule {
	t.Helper()
	s, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: name, Exam: exam, StartDateTime: sp(at(startsInHours)),
		ScheduleType: sp(models.ScheduleFlexible), ScheduleExpireInDays: fi(days)})
	noErr(t, err)
	return s
}

func public(in *core.ExamInput) { in.IsPublic = fb(true) }

func paid(in *core.ExamInput) {
	in.IsPublic, in.EnablePayment, in.Price = fb(true), fb(true), ff(499)
}

func TestInvitation(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Private", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u := mkUser(t, c, "new@example.com")

	o, err := c.Invitation(u, "nope1234")
	noErr(t, err)
	if o.Valid || !strings.Contains(o.Message, "could not be found") {
		t.Fatalf("unknown code: %+v", o)
	}
	_, err = c.AcceptInvitation(u, "nope1234")
	wantCode(t, err, 400)

	// The invite works for an exam that is not public: the code is the key.
	o, err = c.Invitation(u, s.ShortUUID)
	noErr(t, err)
	if !o.Valid || o.Registered || o.Status != models.StatusUpcoming || o.Exam.Title != "Private" || o.Schedule.ID != s.ID {
		t.Fatalf("invitation: %+v", o)
	}
	// The public registration page does not.
	r, err := c.Registration(u, s.ShortUUID)
	noErr(t, err)
	if r.Valid || !strings.Contains(r.Message, "not available for public registration") {
		t.Fatalf("private exam on the registration page: %+v", r)
	}
	_, err = c.RegisterFree(u, s.ShortUUID)
	wantCode(t, err, 400)
	if st := statuses(t, c, s.ID); len(st) != 0 {
		t.Fatalf("registered through the public page: %v", st)
	}

	added, err := c.AcceptInvitation(u, s.ShortUUID)
	noErr(t, err)
	if !added || statuses(t, c, s.ID)["new@example.com"] != models.SubRegistered {
		t.Fatalf("accept: %v %v", added, statuses(t, c, s.ID))
	}
	got, err := c.GetUserByEmail("new@example.com")
	noErr(t, err)
	if !got.HasRole(models.RoleCandidate) {
		t.Fatal("accepting an invitation did not make the user a candidate")
	}
	// Accepting twice is not a second registration.
	added, err = c.AcceptInvitation(u, s.ShortUUID)
	noErr(t, err)
	o, err = c.Invitation(u, s.ShortUUID)
	noErr(t, err)
	if added || !o.Registered || len(statuses(t, c, s.ID)) != 1 {
		t.Fatalf("second accept: added=%v %+v", added, o)
	}

	// A terminated candidate does not get a fresh attempt from the link.
	// (Staff can still add them again on purpose.)
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, sub0(t, c, s.ID, "new@example.com"))
	noErr(t, err)
	noErr(t, c.TerminateExam(boss(t, c), sub0(t, c, s.ID, "new@example.com")))
	added, err = c.AcceptInvitation(u, s.ShortUUID)
	noErr(t, err)
	if added {
		t.Fatal("a terminated candidate re-registered through the invite link")
	}

	// A schedule that is over cannot be joined.
	late := mkUser(t, c, "late@example.com")
	clock.Advance(2 * time.Hour)
	o, err = c.Invitation(late, s.ShortUUID)
	noErr(t, err)
	if o.Valid || !strings.Contains(o.Message, "already been completed") {
		t.Fatalf("completed schedule: %+v", o)
	}
	_, err = c.AcceptInvitation(late, s.ShortUUID)
	wantCode(t, err, 400)
}

// sub0 returns the id of a candidate's submission on a schedule.
func sub0(t *testing.T, c *core.Core, schedule, email string) string {
	t.Helper()
	list, err := c.ScheduleCandidates(staff, schedule)
	noErr(t, err)
	for _, r := range list {
		if r.Candidate == email {
			return r.ID
		}
	}
	t.Fatalf("no submission for %s", email)
	return ""
}

func TestRegisterFreeAndPaid(t *testing.T) {
	c := setup(t)
	free := paper(t, c, "Open", public)
	costly := paper(t, c, "Costly", paid)
	fs := mkSchedule(t, c, "free sched", free.ID, 1)
	ps := mkSchedule(t, c, "paid sched", costly.ID, 1)
	u := mkUser(t, c, "walkin@example.com")

	o, err := c.Registration(u, fs.ShortUUID)
	noErr(t, err)
	if !o.Valid || o.Registered {
		t.Fatalf("registration: %+v", o)
	}
	added, err := c.RegisterFree(u, fs.ShortUUID)
	noErr(t, err)
	if !added || statuses(t, c, fs.ID)["walkin@example.com"] != models.SubRegistered {
		t.Fatalf("free registration: %v", statuses(t, c, fs.ID))
	}
	added, err = c.RegisterFree(u, fs.ShortUUID)
	noErr(t, err)
	if added {
		t.Fatal("registered twice")
	}

	// A paid exam gives no place without the payment: not through the
	// free registration call, and not through its invite link either.
	_, err = c.RegisterFree(u, ps.ShortUUID)
	wantCode(t, err, 403)
	_, err = c.AcceptInvitation(u, ps.ShortUUID)
	wantCode(t, err, 403)
	if st := statuses(t, c, ps.ID); len(st) != 0 {
		t.Fatalf("paid exam joined for free: %v", st)
	}

	o, err = c.Registration(u, "nope1234")
	noErr(t, err)
	if o.Valid || o.Message != "Invalid schedule link." {
		t.Fatalf("unknown schedule: %+v", o)
	}
}

func TestOpenExams(t *testing.T) {
	c := setup(t)
	open, err := c.OpenExams()
	noErr(t, err)
	if len(open) != 0 {
		t.Fatalf("open exams on an empty site: %+v", open)
	}

	hidden := paper(t, c, "Hidden", nil)
	mkSchedule(t, c, "hidden sched", hidden.ID, 1)
	free := paper(t, c, "Open", func(in *core.ExamInput) {
		public(in)
		in.Description = sp("<p>Learn <b>routing</b> &amp; switching. " + strings.Repeat("More. ", 60) + "</p>")
	})
	soon := mkSchedule(t, c, "soon", free.ID, 1)
	later := mkSchedule(t, c, "later", free.ID, 30)
	costly := paper(t, c, "Costly", paid)
	window := flexible(t, c, "window", costly.ID, 2, 3)
	noSched := paper(t, c, "No dates", public)
	_ = noSched

	open, err = c.OpenExams()
	noErr(t, err)
	if len(open) != 2 || open[0].Title != "Open" || open[1].Title != "Costly" {
		t.Fatalf("open exams: %+v", open)
	}
	o := open[0]
	if o.Paid || len(o.Schedules) != 2 || o.Schedules[0].ShortUUID != soon.ShortUUID || o.Schedules[1].ShortUUID != later.ShortUUID ||
		o.Schedules[0].Badge != "Exam" || o.Duration != 60 {
		t.Fatalf("free exam: %+v", o)
	}
	if strings.ContainsAny(o.Description, "<>") || !strings.HasPrefix(o.Description, "Learn routing & switching.") ||
		len([]rune(o.Description)) > 160 || !strings.HasSuffix(o.Description, "…") {
		t.Fatalf("description: %q", o.Description)
	}
	if p := open[1]; !p.Paid || p.Price != 499 || p.Schedules[0].ScheduleType != models.ScheduleFlexible {
		t.Fatalf("paid exam: %+v", p)
	}

	// A fixed sitting closes for registration when it starts; a flexible
	// window stays open until it ends.
	clock.Advance(3 * time.Hour)
	open, err = c.OpenExams()
	noErr(t, err)
	// Exams are listed by their next date: the window now comes first.
	if len(open) != 2 || open[0].Title != "Costly" || open[0].Schedules[0].ShortUUID != window.ShortUUID ||
		len(open[1].Schedules) != 1 || open[1].Schedules[0].ShortUUID != later.ShortUUID {
		t.Fatalf("after the first sitting began: %+v", open)
	}
	clock.Advance(24 * time.Hour)
	open, err = c.OpenExams()
	noErr(t, err)
	if len(open) != 2 {
		t.Fatalf("a day into the window: %+v", open)
	}
	// Past the window (and the last sitting has begun): nothing is open.
	clock.Advance(3 * 24 * time.Hour)
	open, err = c.OpenExams()
	noErr(t, err)
	if len(open) != 0 {
		t.Fatalf("after the window closed: %+v", open)
	}
}

func TestCandidateDashboard(t *testing.T) {
	c := setup(t)
	fixed := paper(t, c, "Fixed one", func(in *core.ExamInput) {
		in.ShowResult = sp(models.ShowAfterSubmission)
		in.EnableCertification = fb(true)
		in.Leaderboard = sp("Exam Level")
	})
	other := paper(t, c, "Fixed two", nil)
	flex := paper(t, c, "Flexible one", nil)
	s1 := mkSchedule(t, c, "s1", fixed.ID, 1)
	s2 := mkSchedule(t, c, "s2", other.ID, 1)
	s3 := flexible(t, c, "s3", flex.ID, 0.5, 2)
	s4 := mkSchedule(t, c, "s4", other.ID, 48)
	u, id1 := enrol(t, c, s1.ID, "cand@example.com")
	for _, s := range []*models.Schedule{s2, s3, s4} {
		_, err := c.AddCandidates(staff, s.ID, []string{"cand@example.com"}, "")
		noErr(t, err)
	}
	nobody := mkUser(t, c, "nobody@example.com")

	d, err := c.CandidateDashboard(nobody, 1)
	noErr(t, err)
	if len(d.Live)+len(d.Upcoming)+len(d.Past) != 0 || d.LiveFixed || d.PastPage.TotalPages != 0 || d.PastPage.Page != 1 {
		t.Fatalf("empty dashboard: %+v", d)
	}

	// Before anything opens: four upcoming cards, earliest first.
	d, err = c.CandidateDashboard(u, 1)
	noErr(t, err)
	if len(d.Live) != 0 || len(d.Upcoming) != 4 || d.Upcoming[0].Title != "Flexible one" || d.Upcoming[3].StartTime != s4.StartDateTime.Time {
		t.Fatalf("upcoming: %+v", d)
	}
	if f := d.Upcoming[0]; !strings.HasPrefix(f.FlexibleNote, "Finish before ") || f.ScheduleType != models.ScheduleFlexible ||
		f.ActionText != "" || f.Duration != "60 min" || f.Description != "About" || f.BadgeLabel != "Exam" {
		t.Fatalf("flexible card: %+v", f)
	}

	// Three are open. The fixed sittings come before the flexible one and
	// only the first can be opened.
	clock.Advance(61 * time.Minute)
	d, err = c.CandidateDashboard(u, 1)
	noErr(t, err)
	if len(d.Live) != 3 || len(d.Upcoming) != 1 || !d.LiveFixed {
		t.Fatalf("live: %+v", d)
	}
	if d.Live[2].Title != "Flexible one" || d.Live[0].ActionText != "Start Exam" || d.Live[0].ActionLink != "/exam" ||
		d.Live[0].ActionDisabled != "" || d.Live[1].ActionDisabled == "" || d.Live[2].ActionDisabled == "" {
		t.Fatalf("live order: %+v", d.Live)
	}
	var certCard *core.DashCard
	for i := range d.Live {
		if d.Live[i].Title == "Fixed one" {
			certCard = &d.Live[i]
		}
	}
	if certCard == nil || !certCard.Certificate {
		t.Fatalf("certificate pill: %+v", d.Live)
	}

	// The one under way goes first.
	_, err = c.StartExam(u, id1)
	noErr(t, err)
	d, err = c.CandidateDashboard(u, 1)
	noErr(t, err)
	if d.Live[0].Title != "Fixed one" || d.Live[0].ActionText != "Continue Exam" {
		t.Fatalf("started first: %+v", d.Live)
	}

	// Submitted: it moves to the history, with the score showing as the
	// exam's policy allows.
	_, err = c.EndExam(u, id1)
	noErr(t, err)
	d, err = c.CandidateDashboard(u, 1)
	noErr(t, err)
	if len(d.Live) != 2 || len(d.Past) != 1 {
		t.Fatalf("after submitting: %+v", d)
	}
	if p := d.Past[0]; p.Submission != id1 || p.Status != models.SubSubmitted || !p.ShowResult || !p.Leaderboard ||
		p.ResultStatus != models.ResultFailed || p.ExamTitle != "Fixed one" {
		t.Fatalf("past exam: %+v", p)
	}

	// The fixed sitting ends unattended: Not Attempted, in the history,
	// and the flexible exam is free to start.
	clock.Advance(time.Hour)
	d, err = c.CandidateDashboard(u, 1)
	noErr(t, err)
	if len(d.Live) != 1 || d.Live[0].Title != "Flexible one" || d.Live[0].ActionDisabled != "" || d.LiveFixed || len(d.Past) != 2 {
		t.Fatalf("after the sittings: %+v", d)
	}
	var missed *core.PastExam
	for i := range d.Past {
		if d.Past[i].ExamTitle == "Fixed two" {
			missed = &d.Past[i]
		}
	}
	if missed == nil || missed.Status != models.SubNotAttempted || missed.ShowResult || missed.Leaderboard {
		t.Fatalf("missed exam: %+v", d.Past)
	}
	// Someone else's dashboard has none of this.
	d, err = c.CandidateDashboard(nobody, 1)
	noErr(t, err)
	if len(d.Live)+len(d.Upcoming)+len(d.Past) != 0 {
		t.Fatalf("another user's dashboard: %+v", d)
	}
}

func TestDashboardHistoryPages(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Daily", nil)
	u := mkUser(t, c, "cand@example.com")
	for i := 0; i < 23; i++ {
		s := mkSchedule(t, c, fmt.Sprintf("day %02d", i), e.ID, float64(1+2*i))
		_, err := c.AddCandidates(staff, s.ID, []string{"cand@example.com"}, "")
		noErr(t, err)
	}
	clock.Advance(100 * time.Hour)

	d, err := c.CandidateDashboard(u, 1)
	noErr(t, err)
	p := d.PastPage
	if len(d.Past) != 20 || p.Total != 23 || p.TotalPages != 2 || p.HasPrev() || !p.HasNext() || p.From() != 1 || p.To() != 20 {
		t.Fatalf("page 1: %d rows, %+v", len(d.Past), p)
	}
	// Newest first.
	if !d.Past[0].StartTime.After(d.Past[19].StartTime) {
		t.Fatal("history is not newest first")
	}
	d, err = c.CandidateDashboard(u, 2)
	noErr(t, err)
	p = d.PastPage
	if len(d.Past) != 3 || !p.HasPrev() || p.HasNext() || p.From() != 21 || p.To() != 23 {
		t.Fatalf("page 2: %d rows, %+v", len(d.Past), p)
	}
	// Out-of-range pages are clamped.
	for _, n := range []int{0, -5, 99} {
		d, err = c.CandidateDashboard(u, n)
		noErr(t, err)
		if len(d.Past) == 0 {
			t.Fatalf("page %d is empty: %+v", n, d.PastPage)
		}
	}
}
