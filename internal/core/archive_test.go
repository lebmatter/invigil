package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// archivedFixture is an exam with a schedule and a registered candidate.
type archivedFixture struct {
	exam     *models.Exam
	schedule *models.Schedule
	user     *models.User
	sub      string
}

func newArchivedFixture(t *testing.T, c *core.Core) archivedFixture {
	t.Helper()
	e := mkExam(t, c, "Archivable", "")
	s := mkSchedule(t, c, "archivable-run", e.ID, 2)
	u, id := enrol(t, c, s.ID, "arch@example.com")
	return archivedFixture{exam: e, schedule: s, user: u, sub: id}
}

func subArchive(t *testing.T, c *core.Core, id string) models.Archive {
	t.Helper()
	d, err := c.SubmissionDetail(staffUser(t, c), id)
	noErr(t, err)
	return d.Submission.Archive
}

func schedArchive(t *testing.T, c *core.Core, id string) models.Archive {
	t.Helper()
	s, err := c.GetSchedule(staff, id)
	noErr(t, err)
	return s.Archive
}

func TestArchiveCountsThroughParents(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)

	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, true))
	e, err := c.GetExam(staff, f.exam.ID)
	noErr(t, err)
	if !e.Archived || e.ArchivedVia != "" || e.ArchivedOn == nil {
		t.Fatalf("exam: %+v", e.Archive)
	}
	if a := schedArchive(t, c, f.schedule.ID); !a.Archived || a.ArchivedVia != "exam" || a.ArchivedAt != nil {
		t.Fatalf("schedule through its exam: %+v", a)
	}
	if a := subArchive(t, c, f.sub); !a.Archived || a.ArchivedVia != "exam" {
		t.Fatalf("submission through its exam: %+v", a)
	}

	// Archiving again keeps the first time.
	first := *e.ArchivedOn
	clock.Advance(time.Hour)
	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, true))
	e, _ = c.GetExam(staff, f.exam.ID)
	if !e.ArchivedOn.Equal(first) {
		t.Fatalf("archived again moved the time: %v, was %v", e.ArchivedOn, first)
	}

	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, false))
	if a := schedArchive(t, c, f.schedule.ID); a.Archived {
		t.Fatalf("schedule after the exam came back: %+v", a)
	}
	if a := subArchive(t, c, f.sub); a.Archived {
		t.Fatalf("submission after the exam came back: %+v", a)
	}
}

func TestUnarchivingAParentKeepsAChildArchivedOnItsOwn(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)

	noErr(t, c.SetArchived(staff, core.KindSchedule, f.schedule.ID, true))
	if a := subArchive(t, c, f.sub); !a.Archived || a.ArchivedVia != "schedule" {
		t.Fatalf("submission through its schedule: %+v", a)
	}
	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, true))
	// Its own flag wins over its exam's.
	if a := schedArchive(t, c, f.schedule.ID); !a.Archived || a.ArchivedVia != "" {
		t.Fatalf("schedule archived on its own and through its exam: %+v", a)
	}
	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, false))
	if a := schedArchive(t, c, f.schedule.ID); !a.Archived || a.ArchivedVia != "" {
		t.Fatalf("schedule after the exam came back: %+v", a)
	}

	// A submission archived through its schedule stays so when its own
	// (unset) flag is cleared.
	noErr(t, c.SetArchived(staff, core.KindSubmission, f.sub, false))
	if a := subArchive(t, c, f.sub); !a.Archived || a.ArchivedVia != "schedule" {
		t.Fatalf("submission: %+v", a)
	}
}

func TestArchiveAndDeleteWaitForRunningAttempts(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)
	clock.Advance(2*time.Hour + time.Minute)
	_, err := c.StartExam(f.user, f.sub)
	noErr(t, err)

	for _, k := range []struct{ kind, id string }{
		{core.KindExam, f.exam.ID}, {core.KindSchedule, f.schedule.ID}, {core.KindSubmission, f.sub},
	} {
		wantCode(t, c.SetArchived(staff, k.kind, k.id, true), 409)
		wantCode(t, c.Delete(context.Background(), staff, k.kind, k.id), 409)
		im, err := c.DeleteImpact(staff, k.kind, k.id)
		noErr(t, err)
		if im.Running != 1 || im.Blocked == "" {
			t.Fatalf("%s impact: %+v", k.kind, im)
		}
	}

	_, err = c.EndExam(f.user, f.sub)
	noErr(t, err)
	noErr(t, c.SetArchived(staff, core.KindSchedule, f.schedule.ID, true))
	noErr(t, c.Delete(context.Background(), staff, core.KindSchedule, f.schedule.ID))
}

func TestDeleteTakesRecordingsWithIt(t *testing.T) {
	c := setup(t)
	u, id := recording(t, c, "rec@example.com")
	_, err := c.EndExam(u, id)
	noErr(t, err)
	d, err := c.SubmissionDetail(staffUser(t, c), id)
	noErr(t, err)
	bucket.Add(id+"/webcam-0001.webm", 100)
	bucket.Add(id+"/screen-0001.png", 10)
	bucket.Add("other-attempt/webcam-0001.webm", 10)

	im, err := c.DeleteImpact(staff, core.KindExam, d.Submission.ExamID)
	noErr(t, err)
	if im.Schedules != 1 || im.Submissions != 1 || im.Recordings != 1 || im.Blocked != "" || im.Archived {
		t.Fatalf("impact: %+v", im)
	}

	noErr(t, c.Delete(context.Background(), staff, core.KindExam, d.Submission.ExamID))
	if keys := bucket.Keys(id + "/"); len(keys) != 0 {
		t.Fatalf("recordings left: %v", keys)
	}
	if keys := bucket.Keys("other-attempt/"); len(keys) != 1 {
		t.Fatalf("another attempt's recordings went too: %v", keys)
	}
	if n, _ := c.QueuedRecordingDeletions(); n != 0 {
		t.Fatalf("queued: %d", n)
	}
	_, err = c.GetExam(staff, d.Submission.ExamID)
	wantCode(t, err, 404)
}

func TestRecordingsThatCannotBeDeletedAreRetried(t *testing.T) {
	c := setup(t)
	u, id := recording(t, c, "retry@example.com")
	_, err := c.EndExam(u, id)
	noErr(t, err)
	bucket.Add(id+"/webcam-0001.webm", 100)

	bucket.Fail = true
	noErr(t, c.Delete(context.Background(), staff, core.KindSubmission, id))
	if n, _ := c.QueuedRecordingDeletions(); n != 1 {
		t.Fatalf("queued after a failed bucket call: %d", n)
	}
	bucket.Fail = false
	_, err = c.PurgeRecordings(context.Background(), 10)
	noErr(t, err)
	if n, _ := c.QueuedRecordingDeletions(); n != 0 {
		t.Fatalf("queued after the retention job: %d", n)
	}
	if keys := bucket.Keys(id + "/"); len(keys) != 0 {
		t.Fatalf("recordings left: %v", keys)
	}
}

func TestDeleteKeepsWhatCandidatesPaidFor(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)
	_, err := tdb.DB.Exec(`INSERT INTO payments (id, candidate_id, schedule_id, exam_id, submission_id, razorpay_order_id, amount, status)
		VALUES ('pay-1', $1, $2, $3, $4, 'order_1', 100, 'Paid')`, f.user.ID, f.schedule.ID, f.exam.ID, f.sub)
	noErr(t, err)

	for _, k := range []struct{ kind, id string }{{core.KindExam, f.exam.ID}, {core.KindSchedule, f.schedule.ID}} {
		im, err := c.DeleteImpact(staff, k.kind, k.id)
		noErr(t, err)
		if im.Payments != 1 || im.Blocked == "" {
			t.Fatalf("%s impact: %+v", k.kind, im)
		}
		wantCode(t, c.Delete(context.Background(), staff, k.kind, k.id), 409)
	}
	// One attempt can go: its payment row stays, without it.
	noErr(t, c.Delete(context.Background(), staff, core.KindSubmission, f.sub))
	var n int
	noErr(t, tdb.DB.Get(&n, `SELECT COUNT(*) FROM payments WHERE id = 'pay-1' AND submission_id IS NULL`))
	if n != 1 {
		t.Fatal("the payment went with the attempt")
	}
}

func TestArchiveNeedsChargeOfTheRecord(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)
	acme := mkPartner(t, c, "Acme")
	for _, k := range []struct{ kind, id string }{
		{core.KindExam, f.exam.ID}, {core.KindSchedule, f.schedule.ID}, {core.KindSubmission, f.sub},
	} {
		wantCode(t, c.SetArchived(acme, k.kind, k.id, true), 403)
		wantCode(t, c.Delete(context.Background(), acme, k.kind, k.id), 403)
		_, err := c.DeleteImpact(acme, k.kind, k.id)
		wantCode(t, err, 403)
	}
	manager := core.Scope{Manager: true}
	for _, kind := range []string{core.KindPartner, core.KindTeam, core.KindCertificateTemplate} {
		wantCode(t, c.SetArchived(manager, kind, "Acme", true), 403)
	}
	wantCode(t, c.SetArchived(staff, core.KindPartner, "Nobody", true), 404)
	wantCode(t, c.SetArchived(staff, "user", "1", true), 400)
	wantCode(t, c.SetArchived(staff, core.KindExam, "no-such-exam", true), 404)
}

func TestArchiveContentAndConfig(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Bank")
	fill(t, c, staff, "Bank", 1, 1)
	qs, err := c.CategoryQuestions(staff, "Bank")
	noErr(t, err)
	q := qs[0]

	noErr(t, c.SetArchived(staff, core.KindCategory, "Bank", true))
	got, err := c.GetQuestion(staff, q.ID)
	noErr(t, err)
	if !got.Archived || got.ArchivedVia != "category" {
		t.Fatalf("question through its category: %+v", got.Archive)
	}
	im, err := c.DeleteImpact(staff, core.KindCategory, "Bank")
	noErr(t, err)
	if im.Questions != 1 || !im.Archived {
		t.Fatalf("category impact: %+v", im)
	}
	noErr(t, c.Delete(context.Background(), staff, core.KindCategory, "Bank"))
	_, err = c.GetQuestion(staff, q.ID)
	wantCode(t, err, 404)

	// A quiz archives by its status and comes back as a draft.
	quiz := mkQuiz(t, c, staff, "Pop quiz", nil)
	noErr(t, c.SetArchived(staff, core.KindQuiz, quiz.ID, true))
	got2, err := c.GetQuiz(staff, quiz.ID)
	noErr(t, err)
	if got2.Status != core.QuizArchived {
		t.Fatalf("quiz: %s", got2.Status)
	}
	noErr(t, c.SetArchived(staff, core.KindQuiz, quiz.ID, false))
	got2, _ = c.GetQuiz(staff, quiz.ID)
	if got2.Status != core.QuizDraft {
		t.Fatalf("quiz back: %s", got2.Status)
	}
	noErr(t, c.Delete(context.Background(), staff, core.KindQuiz, quiz.ID))
	_, err = c.GetQuiz(staff, quiz.ID)
	wantCode(t, err, 404)

	// A team that owns an exam can be archived, not deleted.
	team, err := c.CreateTeam(core.TeamInput{Name: "Ops"})
	noErr(t, err)
	noErr(t, c.SetArchived(staff, core.KindTeam, team.ID, true))
	tm, err := c.GetTeam(team.ID)
	noErr(t, err)
	if !tm.Archived {
		t.Fatal("team not archived")
	}
	noErr(t, c.Delete(context.Background(), staff, core.KindTeam, team.ID))
}

func TestArchivedRecordsLeaveTheListsAndTakeNoNewActivity(t *testing.T) {
	c := setup(t)
	f := newArchivedFixture(t, c)
	other := mkExam(t, c, "Still running", "")
	admin := staffUser(t, c)
	noErr(t, c.SetArchived(staff, core.KindSchedule, f.schedule.ID, true))

	// Lists.
	live, err := c.QuerySchedules(staff, "")
	noErr(t, err)
	if len(live) != 0 {
		t.Fatalf("live schedules: %d", len(live))
	}
	arch, err := c.QuerySchedulesIn(staff, "", core.OnlyArchived)
	noErr(t, err)
	if len(arch) != 1 || !arch[0].Archived {
		t.Fatalf("archived schedules: %+v", arch)
	}
	subs, _, err := c.QuerySubmissions(admin, core.SubmissionFilter{})
	noErr(t, err)
	if len(subs) != 0 {
		t.Fatalf("live submissions: %d", len(subs))
	}
	subs, total, err := c.QuerySubmissions(admin, core.SubmissionFilter{Archived: core.OnlyArchived})
	noErr(t, err)
	if total != 1 || subs[0].ArchivedVia != "schedule" {
		t.Fatalf("archived submissions: %d %+v", total, subs)
	}

	// No new activity.
	_, err = c.AddCandidates(staff, f.schedule.ID, []string{"late@example.com"}, "")
	wantCode(t, err, 409)
	o, err := c.Invitation(f.user, f.schedule.ShortUUID)
	noErr(t, err)
	if o.Valid {
		t.Fatal("an archived schedule's invite link still works")
	}
	clock.Advance(2*time.Hour + time.Minute)
	_, err = c.StartExam(f.user, f.sub)
	wantCode(t, err, 403)

	// An archived exam leaves the lists and takes no schedule.
	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, true))
	exams, err := c.QueryExams(staff, "", 50, core.Live)
	noErr(t, err)
	if len(exams) != 1 || exams[0].ID != other.ID {
		t.Fatalf("live exams: %+v", exams)
	}
	rows, n, err := c.ListExams(staff, core.ExamFilter{Archived: core.OnlyArchived})
	noErr(t, err)
	if n != 1 || rows[0].ID != f.exam.ID || !rows[0].Archived {
		t.Fatalf("archived exams: %d %+v", n, rows)
	}
	_, err = c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "again", Exam: f.exam.ID, StartDateTime: sp(at(5))})
	wantCode(t, err, 409)

	// Back again, it works as before.
	noErr(t, c.SetArchived(staff, core.KindExam, f.exam.ID, false))
	noErr(t, c.SetArchived(staff, core.KindSchedule, f.schedule.ID, false))
	_, err = c.StartExam(f.user, f.sub)
	noErr(t, err)
}

func TestArchivedQuestionsAreNotPicked(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Pool")
	fill(t, c, staff, "Pool", 3, 1)
	qs, err := c.CategoryQuestions(staff, "Pool")
	noErr(t, err)
	noErr(t, c.SetArchived(staff, core.KindQuestion, qs[0].ID, true))

	count := func() int {
		t.Helper()
		b, err := c.QuestionBreakdown(staff)
		noErr(t, err)
		n := 0
		for _, r := range b {
			if r.Category == "Pool" {
				n += r.Count
			}
		}
		return n
	}
	if got := count(); got != 2 {
		t.Fatalf("available: %d", got)
	}
	// Three are asked for, two are left.
	_, err = c.SaveExam(staff, "", examIn("Picky", row("Pool", 3, 1)))
	if err == nil {
		t.Fatal("an archived question was picked")
	}
	e, err := c.SaveExam(staff, "", examIn("Picky", row("Pool", 2, 1)))
	noErr(t, err)
	picked, err := c.ExamQuestions(staff, e.ID)
	noErr(t, err)
	for _, p := range picked {
		if p.QuestionID == qs[0].ID {
			t.Fatal("an archived question was picked")
		}
	}

	noErr(t, c.SetArchived(staff, core.KindCategory, "Pool", true))
	if got := count(); got != 0 {
		t.Fatalf("available in an archived category: %d", got)
	}
	cats, err := c.QueryCategories(staff, "", 0, core.Live)
	noErr(t, err)
	if len(cats) != 0 {
		t.Fatalf("live categories: %+v", cats)
	}
}
