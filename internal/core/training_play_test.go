package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// learner makes a candidate and returns them.
func learner(t *testing.T, c *core.Core, email string) *models.User {
	t.Helper()
	return mkUser(t, c, email, models.RoleCandidate)
}

func ev(slide, kind string) core.TrainingEvent { return core.TrainingEvent{Slide: slide, Kind: kind} }

func record(t *testing.T, c *core.Core, u *models.User, uuid string, e core.TrainingEvent) *core.TrainingEventResult {
	t.Helper()
	r, err := c.RecordTraining(u, uuid, e)
	noErr(t, err)
	return r
}

func TestAssignTraining(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	blue := scopeOf(t, c, mkTeam(t, c, "blue"))
	ann := learner(t, c, "ann@example.com")
	bob := learner(t, c, "bob@example.com")
	_, err := c.CreateBatch(staff, "Sales", "")
	noErr(t, err)
	_, err = c.AddBatchUsers(staff, "Sales", []string{"bob@example.com"})
	noErr(t, err)

	draft, err := c.SaveTraining(red, core.TrainingInput{Title: sp("Draft")})
	noErr(t, err)
	_, err = c.AssignTraining(red, core.AssignInput{Training: draft.ID, Emails: []string{"ann@example.com"}})
	wantCode(t, err, 400)

	tr := mkTraining(t, c, red, "Onboarding", nil)
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID})
	wantCode(t, err, 400)
	_, err = c.AssignTraining(blue, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}})
	wantCode(t, err, 404)
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Batches: []string{"ghost"}})
	wantCode(t, err, 404)
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}, Due: "2026-01-14"})
	wantCode(t, err, 400)
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}, Due: "31/01/2026"})
	wantCode(t, err, 400)

	res, err := c.AssignTraining(red, core.AssignInput{Training: tr.ID, Batches: []string{"Sales"},
		Emails: []string{"ANN@example.com", "ann@example.com", "nobody@example.com"}, Due: "2026-01-31"})
	noErr(t, err)
	if res.Assigned != 2 || len(res.Unknown) != 1 || res.Unknown[0] != "nobody@example.com" {
		t.Fatalf("assign: %+v", res)
	}
	list, err := c.TrainingAssignments(red, tr.ID)
	noErr(t, err)
	if len(list) != 2 || list[0].BatchID == nil || *list[0].BatchID != "Sales" || list[0].Members != 1 ||
		list[1].UserEmail != "ann@example.com" || list[1].DueAt == nil {
		t.Fatalf("assignments: %+v", list)
	}
	// Due by the end of the day, in the site's zone.
	if d := list[1].DueAt.In(c.Location()); d.Day() != 31 || d.Hour() != 23 || d.Minute() != 59 {
		t.Fatalf("due %v", d)
	}

	// Both see it, Bob through his batch; a newcomer to the batch too.
	for _, u := range []*models.User{ann, bob} {
		mine, err := c.MyTrainings(u)
		noErr(t, err)
		if len(mine) != 1 || mine[0].Name != tr.ID || !mine[0].Assigned || mine[0].Status != core.TrainingNotStarted || mine[0].DueAt == nil {
			t.Fatalf("%s: %+v", u.Email, mine)
		}
	}
	cy := learner(t, c, "cy@example.com")
	_, err = c.AddBatchUsers(staff, "Sales", []string{"cy@example.com"})
	noErr(t, err)
	mine, err := c.MyTrainings(cy)
	noErr(t, err)
	if len(mine) != 1 {
		t.Fatalf("newcomer: %+v", mine)
	}

	// Reassigning moves the date; unassigning takes it off the list.
	_, err = c.AssignTraining(red, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}})
	noErr(t, err)
	list, _ = c.TrainingAssignments(red, tr.ID)
	if list[1].DueAt != nil {
		t.Fatalf("due kept: %+v", list[1])
	}
	wantCode(t, c.UnassignTraining(blue, tr.ID, list[1].ID), 404)
	noErr(t, c.UnassignTraining(red, tr.ID, list[1].ID))
	mine, _ = c.MyTrainings(ann)
	if len(mine) != 0 {
		t.Fatalf("after unassign: %+v", mine)
	}
	_, err = c.OpenTraining(ann, tr.ShortUUID)
	wantCode(t, err, 403)
}

func TestTakeTraining(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	ann := learner(t, c, "ann@example.com")
	tr := mkTraining(t, c, red, "Onboarding", func(in *core.TrainingInput) {
		(*in.Slides)[0].MinSeconds = 20
		(*in.Slides)[0].Quiz = append((*in.Slides)[0].Quiz, tq("And?", 1))
		in.ValidForDays = fi(30)
	})
	text, video, agree := tr.Slides[0], tr.Slides[1], tr.Slides[2]
	_, err := c.AssignTraining(red, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}})
	noErr(t, err)

	// The learner's view has no answer keys.
	view, err := c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Preview || view.Status != core.TrainingInProgress || view.Attempt != 1 || view.Total != 3 || view.Done != 0 ||
		view.Slides[1].YouTubeID != video.YouTubeID || len(view.Slides[0].Quiz) != 2 {
		t.Fatalf("view: %+v", view)
	}
	q := view.Slides[0].Quiz[0]
	if q.Right != nil || q.Explanation != "" || len(q.Options) != 3 {
		t.Fatalf("quiz as the learner sees it: %+v", q)
	}

	// In order: the video waits for the text slide.
	_, err = c.RecordTraining(ann, tr.ShortUUID, ev(video.ID, "beat"))
	wantCode(t, err, 409)

	// Time is the server's: beats add their gaps, at most 15 s each.
	record(t, c, ann, tr.ShortUUID, ev(text.ID, "beat"))
	clock.Advance(10 * time.Second)
	record(t, c, ann, tr.ShortUUID, ev(text.ID, "beat"))
	clock.Advance(5 * time.Minute)
	r := record(t, c, ann, tr.ShortUUID, ev(text.ID, "beat"))
	if r.Slide.Progress.Seconds != 25 || r.Slide.Progress.Completed {
		t.Fatalf("after beats: %+v", r.Slide.Progress)
	}

	// Quiz: a wrong answer says nothing of the right one; a right one does.
	wrong := core.TrainingEvent{Slide: text.ID, Kind: "answer", Quiz: q.ID, Answer: []int{1}}
	r = record(t, c, ann, tr.ShortUUID, wrong)
	if got := r.Slide.Quiz[0]; !got.Answered || got.Correct || got.Right != nil || got.Tries != 1 {
		t.Fatalf("wrong answer: %+v", got)
	}
	bad := wrong
	bad.Answer = []int{1, 2}
	_, err = c.RecordTraining(ann, tr.ShortUUID, bad)
	wantCode(t, err, 400)
	bad.Answer = []int{4}
	_, err = c.RecordTraining(ann, tr.ShortUUID, bad)
	wantCode(t, err, 400)
	right := wrong
	right.Answer = []int{2}
	r = record(t, c, ann, tr.ShortUUID, right)
	if got := r.Slide.Quiz[0]; !got.Correct || got.Tries != 2 || len(got.Right) != 1 || got.Right[0] != 2 || got.Explanation != "" {
		t.Fatalf("right answer: %+v", got)
	}
	// Once right, a later wrong try changes nothing.
	r = record(t, c, ann, tr.ShortUUID, wrong)
	if got := r.Slide.Quiz[0]; !got.Correct || got.Tries != 2 || r.Slide.Progress.Completed {
		t.Fatalf("after a later try: %+v", got)
	}
	r = record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: text.ID, Kind: "answer", Quiz: view.Slides[0].Quiz[1].ID, Answer: []int{1}})
	if !r.Slide.Progress.Completed || r.Done != 1 || r.Status != core.TrainingInProgress {
		t.Fatalf("text slide done: %+v", r)
	}

	// The video needs its end; the statement its acknowledgement.
	_, err = c.RecordTraining(ann, tr.ShortUUID, ev(text.ID, "video"))
	wantCode(t, err, 400)
	r = record(t, c, ann, tr.ShortUUID, ev(video.ID, "beat"))
	if r.Slide.Progress.Completed {
		t.Fatal("video done before it ended")
	}
	r = record(t, c, ann, tr.ShortUUID, ev(video.ID, "video"))
	if !r.Slide.Progress.Completed || r.Done != 2 {
		t.Fatalf("video: %+v", r)
	}
	record(t, c, ann, tr.ShortUUID, ev(agree.ID, "beat"))
	ack := ev(agree.ID, "ack")
	ack.IP = "10.1.2.3"
	r = record(t, c, ann, tr.ShortUUID, ack)
	if r.Status != core.TrainingCompleted || r.Done != 3 || r.CompletedAt == nil || !r.Slide.Progress.Acknowledged {
		t.Fatalf("completed: %+v", r)
	}
	var ip string
	noErr(t, tdb.Get(&ip, `SELECT acknowledged_ip FROM training_slide_progress WHERE slide_id = $1`, agree.ID))
	if ip != "10.1.2.3" {
		t.Fatalf("ack ip %q", ip)
	}

	// Reopened: done, back on the last slide, answers and keys shown.
	view, err = c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Status != core.TrainingCompleted || view.Done != 3 || view.Current != 2 || view.ExpiresAt == nil ||
		view.Slides[0].Quiz[0].Right == nil {
		t.Fatalf("reopened: %+v", view)
	}
	mine, err := c.MyTrainings(ann)
	noErr(t, err)
	if mine[0].Status != core.TrainingCompleted || mine[0].SlidesDone != 3 {
		t.Fatalf("my trainings: %+v", mine[0])
	}

	// The completion runs out after 30 days: a new attempt, from scratch,
	// and the first stays as history.
	clock.Advance(31 * 24 * time.Hour)
	mine, _ = c.MyTrainings(ann)
	if !mine[0].Expired || mine[0].Status != core.TrainingNotStarted {
		t.Fatalf("expired: %+v", mine[0])
	}
	view, err = c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Attempt != 2 || view.Status != core.TrainingInProgress || view.Done != 0 {
		t.Fatalf("second attempt: %+v", view)
	}
	var attempts int
	noErr(t, tdb.Get(&attempts, `SELECT COUNT(*) FROM training_enrolments WHERE user_id = $1`, ann.ID))
	if attempts != 2 {
		t.Fatalf("%d attempts", attempts)
	}
}

func TestTrainingGatesAndPages(t *testing.T) {
	c := setup(t)
	ann := learner(t, c, "ann@example.com")
	deck := pdfSlide(t, c, staff, 3)
	tr := mkTraining(t, c, staff, "Free order", func(in *core.TrainingInput) {
		in.Sequential, in.QuizGate, in.SelfEnroll = fb(false), sp(core.GateAnswer), fb(true)
		*in.Slides = append(*in.Slides, deck)
	})
	text, pdf := tr.Slides[0], tr.Slides[3]

	// Self enrolment: anyone signed in; out of order is fine.
	r := record(t, c, ann, tr.ShortUUID, ev(pdf.ID, "pages"))
	if r.Slide.Progress.Completed {
		t.Fatal("pdf done with no pages seen")
	}
	r = record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: pdf.ID, Kind: "pages", Pages: []int{0, 2, 9, -1}})
	if got := r.Slide.Progress.PagesSeen; len(got) != 2 || r.Slide.Progress.Completed {
		t.Fatalf("pages: %+v", r.Slide.Progress)
	}
	r = record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: pdf.ID, Kind: "pages", Pages: []int{1}})
	if !r.Slide.Progress.Completed {
		t.Fatalf("all pages: %+v", r.Slide.Progress)
	}

	// Pages go to those who may open the training, by slide and number.
	data, ctype, err := c.TrainingPage(ann, tr.ShortUUID, pdf.ID, 2)
	noErr(t, err)
	if ctype != "image/jpeg" || len(data) == 0 {
		t.Fatal("page")
	}
	_, _, err = c.TrainingPage(ann, tr.ShortUUID, pdf.ID, 3)
	wantCode(t, err, 404)
	_, _, err = c.TrainingPage(ann, tr.ShortUUID, text.ID, 0)
	wantCode(t, err, 404)

	// Gate "Answer": a wrong answer is enough, and the key is shown.
	r = record(t, c, ann, tr.ShortUUID, core.TrainingEvent{Slide: text.ID, Kind: "answer", Quiz: text.Quiz[0].ID, Answer: []int{3}})
	if got := r.Slide.Quiz[0]; got.Correct || got.Right == nil {
		t.Fatalf("answer gate: %+v", got)
	}
	if !r.Slide.Progress.Completed {
		t.Fatalf("text slide: %+v", r.Slide.Progress)
	}

	// Unpublished or archived, it is gone for learners.
	_, err = c.SaveTraining(staff, core.TrainingInput{Name: tr.ID, Status: sp(core.TrainingDraft)})
	noErr(t, err)
	_, err = c.OpenTraining(ann, tr.ShortUUID)
	wantCode(t, err, 404)
	_, err = c.SaveTraining(staff, core.TrainingInput{Name: tr.ID, Status: sp(core.TrainingPublished)})
	noErr(t, err)
	noErr(t, c.SetArchived(staff, core.KindTraining, tr.ID, true))
	_, err = c.OpenTraining(ann, tr.ShortUUID)
	wantCode(t, err, 404)
	mine, err := c.MyTrainings(ann)
	noErr(t, err)
	if len(mine) != 0 {
		t.Fatalf("archived listed: %+v", mine)
	}
}

func TestPreviewTraining(t *testing.T) {
	c := setup(t)
	red := mkTeam(t, c, "red")
	blue := mkTeam(t, c, "blue")
	tr := mkTraining(t, c, scopeOf(t, c, red), "Onboarding", func(in *core.TrainingInput) { in.Status = sp(core.TrainingDraft) })

	// The team's manager previews, even a draft: keys shown, nothing kept.
	view, err := c.OpenTraining(red, tr.ShortUUID)
	noErr(t, err)
	if !view.Preview || view.Slides[0].Quiz[0].Right == nil || view.Attempt != 0 {
		t.Fatalf("preview: %+v", view)
	}
	r, err := c.RecordTraining(red, tr.ShortUUID, core.TrainingEvent{Slide: tr.Slides[0].ID, Kind: "answer",
		Quiz: tr.Slides[0].Quiz[0].ID, Answer: []int{2}})
	noErr(t, err)
	if !r.Slide.Quiz[0].Correct {
		t.Fatalf("preview answer: %+v", r.Slide.Quiz[0])
	}
	_, err = c.RecordTraining(red, tr.ShortUUID, ev(tr.Slides[2].ID, "ack"))
	noErr(t, err)
	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM training_enrolments`))
	if n != 0 {
		t.Fatalf("a preview recorded %d attempts", n)
	}
	_, err = c.OpenTraining(blue, tr.ShortUUID)
	wantCode(t, err, 404)
	_, err = c.OpenTraining(learner(t, c, "ann@example.com"), "nope")
	wantCode(t, err, 404)

	// Deleting the training takes the learners' records with it.
	noErr(t, c.Delete(context.Background(), scopeOf(t, c, red), core.KindTraining, tr.ID))
}
