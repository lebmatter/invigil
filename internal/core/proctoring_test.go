package core_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// watched is a schedule with video proctoring and chat, two proctors, and
// candidates spread over them: a and c go to p1, b to p2.
type watched struct {
	c          *core.Core
	s          *models.Schedule
	p1, p2     *models.User
	a, b, cc   *models.User
	aID, bID   string
	ccID       string
	otherSched *models.Schedule
}

func newWatched(t *testing.T) *watched {
	t.Helper()
	c := setup(t)
	e := paper(t, c, "Watched", func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableChat = fb(true), fb(true)
	})
	w := &watched{c: c, s: mkSchedule(t, c, "sched", e.ID, 1)}
	w.p1 = mkUser(t, c, "p1@example.com", models.RoleProctor)
	w.p2 = mkUser(t, c, "p2@example.com", models.RoleProctor)
	_, err := c.SetScheduleExaminers(staff, w.s.ID, []core.ExaminerInput{
		{Examiner: "p1@example.com", CanProctor: true}, {Examiner: "p2@example.com", CanProctor: true, CanEvaluate: true}})
	noErr(t, err)
	w.a, w.aID = enrol(t, c, w.s.ID, "a@example.com")
	w.b, w.bID = enrol(t, c, w.s.ID, "b@example.com")
	w.cc, w.ccID = enrol(t, c, w.s.ID, "c@example.com")
	for id, want := range map[string]string{w.aID: "p1@example.com", w.bID: "p2@example.com", w.ccID: "p1@example.com"} {
		if got := sub(t, c, id).AssignedProctor; got == nil || *got != want {
			t.Fatalf("proctor of %s: %v, want %s", id, got, want)
		}
	}
	return w
}

func names(list []core.ProctorCandidate) []string {
	out := []string{}
	for _, p := range list {
		out = append(out, p.CandidateName+":"+p.Name)
	}
	return out
}

func TestProctorBoard(t *testing.T) {
	w := newWatched(t)
	c := w.c

	// Nothing is running yet.
	b, err := c.ProctorBoard(w.p1)
	noErr(t, err)
	if !b.Empty() {
		t.Fatalf("board before the schedule opens: %+v", b)
	}
	up, err := c.ProctorUpcoming(w.p1, 24*time.Hour)
	noErr(t, err)
	if len(up) != 1 || up[0].CandidateCount != 2 || up[0].ExamTitle != "Watched" || up[0].ScheduleID != w.s.ID || up[0].Duration != 60 {
		t.Fatalf("upcoming: %+v", up)
	}
	if up, _ := c.ProctorUpcoming(w.p1, 30*time.Minute); len(up) != 0 {
		t.Fatalf("upcoming within 30 minutes: %+v", up)
	}
	live, upcoming, err := c.ProctorCards(w.p1)
	noErr(t, err)
	if len(live) != 0 || len(upcoming) != 1 || upcoming[0].Description != "2 candidates assigned." ||
		upcoming[0].RoleLabel != "Proctoring" || upcoming[0].ActionLink != "/proctor" || upcoming[0].Kind != "proctor" {
		t.Fatalf("cards before: %+v %+v", live, upcoming)
	}

	// Open: both of p1's candidates are waiting; p2 sees only their own.
	clock.Advance(61 * time.Minute)
	b, err = c.ProctorBoard(w.p1)
	noErr(t, err)
	if len(b.Live) != 0 || len(b.Pending) != 2 || len(b.Terminated) != 0 {
		t.Fatalf("board at opening: %+v", b)
	}
	b2, err := c.ProctorBoard(w.p2)
	noErr(t, err)
	if len(b2.Pending) != 1 || b2.Pending[0].Name != w.bID {
		t.Fatalf("the other proctor's board: %v", names(b2.Pending))
	}

	// a starts and trips a warning; c is terminated.
	_, err = c.StartExam(w.a, w.aID)
	noErr(t, err)
	noErr(t, c.PostMessage(w.a, w.aID, "hello", models.MsgGeneral, ""))
	noErr(t, c.PostMessage(w.a, w.aID, "Tab changed", models.MsgWarning, models.WarnTabChange))
	_, err = c.StartExam(w.cc, w.ccID)
	noErr(t, err)
	noErr(t, c.TerminateExam(w.p1, w.ccID))

	b, err = c.ProctorBoard(w.p1)
	noErr(t, err)
	if len(b.Live) != 1 || len(b.Pending) != 0 || len(b.Terminated) != 1 || b.Terminated[0].Name != w.ccID {
		t.Fatalf("board mid-exam: %+v", b)
	}
	l := b.Live[0]
	if l.Name != w.aID || l.CandidateName != "Test User" || l.Status != models.SubStarted || !l.EnableVideoProctoring || !l.EnableChat ||
		l.WarningMessageCount != 1 || l.LatestMessage != "Tab changed" {
		t.Fatalf("live candidate: %+v", l)
	}
	msgs := b.LatestMessages()
	if len(msgs) != 1 || msgs[0].ExamSubmission != w.aID || msgs[0].Message != "Tab changed" || msgs[0].WarningMessageCount != 1 {
		t.Fatalf("latest messages: %+v", msgs)
	}
	live, upcoming, err = c.ProctorCards(w.p1)
	noErr(t, err)
	if len(live) != 1 || len(upcoming) != 0 || live[0].Description != "1 candidate to proctor." || live[0].ActionText != "Open Proctor View" {
		t.Fatalf("cards mid-exam: %+v %+v", live, upcoming)
	}
	// A live candidate who has said nothing still has a line.
	_, err = c.StartExam(w.b, w.bID)
	noErr(t, err)
	b2, err = c.ProctorBoard(w.p2)
	noErr(t, err)
	if m := b2.LatestMessages(); len(m) != 1 || m[0].Message != "Exam started" {
		t.Fatalf("quiet candidate: %+v", m)
	}

	// Submitted papers leave the board; so does everything once the
	// schedule is over.
	_, err = c.EndExam(w.a, w.aID)
	noErr(t, err)
	b, err = c.ProctorBoard(w.p1)
	noErr(t, err)
	if len(b.Live) != 0 || len(b.Terminated) != 1 {
		t.Fatalf("after submitting: %+v", b)
	}
	clock.Advance(2 * time.Hour)
	b, err = c.ProctorBoard(w.p1)
	noErr(t, err)
	live, _, err = c.ProctorCards(w.p1)
	noErr(t, err)
	if !b.Empty() || len(live) != 0 {
		t.Fatalf("after the schedule: %+v %+v", b, live)
	}
	// Someone who proctors nothing has an empty board.
	b, err = c.ProctorBoard(w.a)
	noErr(t, err)
	if !b.Empty() {
		t.Fatalf("a candidate's board: %+v", b)
	}
}

func TestVideosBatchAndGazeData(t *testing.T) {
	w := newWatched(t)
	c := w.c
	ctx := context.Background()
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(w.a, w.aID)
	noErr(t, err)
	bucket.Add(w.aID+"/1700000000000-aaaaaaaa.webm", 10)
	bucket.Add(w.aID+"/1700000005000-bbbbbbbb.webm", 10)
	bucket.Add(w.bID+"/1700000000000-cccccccc.webm", 10)

	// p1 asks for everyone: their own two (a has chunks, c none yet) come
	// back; p2's candidate and unknown ids are silently left out.
	got := c.VideosBatch(ctx, w.p1, []string{w.aID, w.bID, w.ccID, "nope", w.aID}, nil)
	if len(got) != 2 || len(got[w.aID]["videos"]) != 2 || len(got[w.ccID]["videos"]) != 0 {
		t.Fatalf("batch for p1: %+v", got)
	}
	if _, leaked := got[w.bID]; leaked {
		t.Fatal("a proctor listed another proctor's candidate")
	}
	// Staff see all; a candidate sees none, not even their own.
	if got := c.VideosBatch(ctx, boss(t, c), []string{w.aID, w.bID}, nil); len(got) != 2 {
		t.Fatalf("batch for staff: %+v", got)
	}
	if got := c.VideosBatch(ctx, w.a, []string{w.aID, w.bID}, nil); len(got) != 0 {
		t.Fatalf("batch for a candidate: %+v", got)
	}
	if got := c.VideosBatch(ctx, nil, []string{w.aID}, nil); len(got) != 0 {
		t.Fatalf("batch for nobody: %+v", got)
	}
	// Storage down (once the short-lived cached listing is gone): the
	// tiles stay, empty.
	clock.Advance(time.Minute)
	bucket.Fail = true
	got = c.VideosBatch(ctx, w.p2, []string{w.bID}, nil)
	bucket.Fail = false
	if v, ok := got[w.bID]; !ok || len(v["videos"]) != 0 {
		t.Fatalf("batch with storage down: %+v", got)
	}

	// Gaze data: counters plus every batch of samples, in order.
	post := func(js string) {
		t.Helper()
		var in core.TrackingInfo
		noErr(t, json.Unmarshal([]byte(js), &in))
		in.ExamSubmission = w.aID
		noErr(t, c.PostTracking(w.a, in))
	}
	post(`{"faceCountChanges": 1, "totalAwayTime": 30, "totalDistractedTime": 5, "retinaLocations": [{"timestamp": 1, "state": "screen"}, {"timestamp": 2, "state": "away"}]}`)
	post(`{"faceCountChanges": 2, "totalAwayTime": 10, "totalDistractedTime": 0, "retinaLocations": [{"timestamp": 3, "state": "screen"}]}`)

	g, err := c.GazeData(w.p1, w.aID)
	noErr(t, err)
	if len(g.RetinaLocationLog) != 3 || g.FaceCountChanges != 3 || g.TotalAwayTime != 40 || g.ExamStartedTime == nil || g.ExamSubmittedTime != nil {
		t.Fatalf("gaze data: %+v", g)
	}
	var last struct{ Timestamp int }
	noErr(t, json.Unmarshal(g.RetinaLocationLog[2], &last))
	if last.Timestamp != 3 {
		t.Fatalf("samples out of order: %s", g.RetinaLocationLog)
	}
	raw, err := json.Marshal(g)
	noErr(t, err)
	var wire map[string]any
	noErr(t, json.Unmarshal(raw, &wire))
	if _, ok := wire["retina_location_log"].([]any); !ok || wire["exam_submitted_time"] != nil {
		t.Fatalf("gaze data on the wire: %s", raw)
	}
	_, err = c.GazeData(boss(t, c), w.aID)
	noErr(t, err)
	_, err = c.GazeData(w.p2, w.aID)
	wantCode(t, err, 403)
	_, err = c.GazeData(w.a, w.aID)
	wantCode(t, err, 403)
	_, err = c.GazeData(w.p1, "nope")
	wantCode(t, err, 404)
	// No samples: an empty list, not null.
	g, err = c.GazeData(w.p2, w.bID)
	noErr(t, err)
	if g.RetinaLocationLog == nil || len(g.RetinaLocationLog) != 0 {
		t.Fatalf("empty gaze data: %+v", g)
	}
}

func TestProctorArchive(t *testing.T) {
	w := newWatched(t)
	c := w.c

	_, err := c.ProctorArchive(w.p1, w.s.ID)
	wantCode(t, err, 400) // not completed yet
	_, err = c.ProctorArchive(w.p1, "nope")
	wantCode(t, err, 404)
	_, err = c.ProctorArchive(w.a, w.s.ID)
	wantCode(t, err, 403)
	_, err = c.ProctorArchive(nil, w.s.ID)
	wantCode(t, err, 403)

	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(w.a, w.aID)
	noErr(t, err)
	noErr(t, c.PostMessage(w.a, w.aID, "Tab changed", models.MsgWarning, models.WarnTabChange))
	_, err = c.EndExam(w.a, w.aID)
	noErr(t, err)
	_, err = c.StartExam(w.b, w.bID)
	noErr(t, err)
	clock.Advance(2 * time.Hour)

	// p1 reviews their two: one submitted, one who never came. The paper
	// b left open is closed on the way and belongs to p2.
	a, err := c.ProctorArchive(w.p1, w.s.ID)
	noErr(t, err)
	if len(a.Submissions) != 2 || len(a.Messages) != 2 || a.Schedule.ExamTitle != "Watched" {
		t.Fatalf("p1 archive: %+v", a)
	}
	got := map[string]core.ArchivedSubmission{}
	for _, s := range a.Submissions {
		got[s.Name] = s
	}
	if s := got[w.aID]; s.Status != models.SubSubmitted || s.WarningMessageCount != 1 || s.ExamStartedTime == nil ||
		s.ExamSubmittedTime == nil || s.AssignedProctor != "p1@example.com" || !s.EnableVideoProctoring {
		t.Fatalf("submitted paper: %+v", s)
	}
	if s := got[w.ccID]; s.Status != models.SubNotAttempted || s.ExamStartedTime != nil {
		t.Fatalf("missed paper: %+v", s)
	}
	for _, m := range a.Messages {
		want := "No messages"
		if m.ExamSubmission == w.aID {
			want = "Tab changed"
		}
		if m.Message != want {
			t.Fatalf("message for %s: %q", m.ExamSubmission, m.Message)
		}
	}
	a, err = c.ProctorArchive(w.p2, w.s.ID)
	noErr(t, err)
	if len(a.Submissions) != 1 || a.Submissions[0].Name != w.bID || a.Submissions[0].Status != models.SubSubmitted {
		t.Fatalf("p2 archive: %+v", a.Submissions)
	}
	// Staff see everyone.
	a, err = c.ProctorArchive(boss(t, c), w.s.ID)
	noErr(t, err)
	if len(a.Submissions) != 3 {
		t.Fatalf("staff archive: %+v", a.Submissions)
	}
}

func TestReassign(t *testing.T) {
	w := newWatched(t)
	c := w.c
	mkUser(t, c, "stranger@example.com", models.RoleProctor)

	got, err := c.Reassign(staff, w.aID, "P2@example.com ", "")
	noErr(t, err)
	if *got.AssignedProctor != "p2@example.com" {
		t.Fatalf("reassigned proctor: %v", *got.AssignedProctor)
	}
	// The old proctor loses the candidate, the new one gains them.
	clock.Advance(61 * time.Minute)
	b1, err := c.ProctorBoard(w.p1)
	noErr(t, err)
	b2, err := c.ProctorBoard(w.p2)
	noErr(t, err)
	if len(b1.Pending) != 1 || len(b2.Pending) != 2 {
		t.Fatalf("boards after reassigning: %v / %v", names(b1.Pending), names(b2.Pending))
	}
	noErr(t, c.TerminateExam(w.p2, w.aID))
	wantCode(t, c.TerminateExam(w.p1, w.bID), 403)

	// Only examiners of the schedule, in the right role.
	_, err = c.Reassign(staff, w.bID, "stranger@example.com", "")
	wantCode(t, err, 400)
	_, err = c.Reassign(staff, w.bID, "", "p1@example.com")
	wantCode(t, err, 400)
	got, err = c.Reassign(staff, w.bID, "", "p2@example.com")
	noErr(t, err)
	if got.AssignedEvaluator == nil || *got.AssignedEvaluator != "p2@example.com" || *got.AssignedProctor != "p2@example.com" {
		t.Fatalf("reassigned evaluator: %+v", got)
	}
	_, err = c.Reassign(staff, "nope", "p1@example.com", "")
	wantCode(t, err, 404)
	// A partner cannot touch another tenant's submissions.
	acme := mkPartner(t, c, "Acme")
	_, err = c.Reassign(acme, w.bID, "p1@example.com", "")
	if code := core.ErrCode(err); code != 403 && code != 404 {
		t.Fatalf("partner reassigning a foreign submission: %v", err)
	}
	if p := sub(t, c, w.bID).AssignedProctor; *p != "p2@example.com" {
		t.Fatalf("proctor changed by a refused call: %s", *p)
	}
}

// chunkName is the name of webcam chunk i of a test recording, 10 s apart.
func chunkName(i int) string {
	return fmt.Sprintf("%d-%08x", int64(1700000000000)+int64(i)*10000, i)
}

// With since, a batch signs only the chunks the page does not have yet
// (plus a short overlap for late uploads), not the whole recording.
func TestVideosBatchSendsOnlyNewChunks(t *testing.T) {
	w := newWatched(t)
	c := w.c
	ctx := context.Background()
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(w.a, w.aID)
	noErr(t, err)
	for i := range 60 { // ten minutes of recording
		bucket.Add(w.aID+"/"+chunkName(i)+".webm", 10)
	}
	bucket.Add(w.aID+"/screenshots/1700000000000-ffffffff.jpg", 10)

	// The first load has no since: everything.
	got := c.VideosBatch(ctx, w.p1, []string{w.aID}, nil)
	if n := len(got[w.aID]["videos"]); n != 60 {
		t.Fatalf("full listing: %d chunks, want 60", n)
	}

	bucket.Add(w.aID+"/"+chunkName(60)+".webm", 10)
	bucket.Add(w.aID+"/"+chunkName(61)+".webm", 10)
	_, before, _ := bucket.Counts()
	got = c.VideosBatch(ctx, w.p1, []string{w.aID}, map[string]string{w.aID: chunkName(59)})
	_, after, _ := bucket.Counts()
	v := got[w.aID]["videos"]
	for _, want := range []string{chunkName(60), chunkName(61)} {
		if _, ok := v[want]; !ok {
			t.Fatalf("new chunk %s missing: %v", want, v)
		}
	}
	window := int(core.VideoSinceOverlap()/(10*time.Second)) + 3
	if len(v) > window {
		t.Fatalf("since listing returned %d chunks, want at most %d", len(v), window)
	}
	if _, old := v[chunkName(0)]; old {
		t.Fatal("since listing re-sent the first chunk")
	}
	// Listing reads no recording.
	if reads := after - before; reads != 0 {
		t.Fatalf("listing read %d recordings", reads)
	}

	// A chunk named before the newest one but uploaded late is picked up.
	late := fmt.Sprintf("%d-%s", int64(1700000000000)+585000, "1a7e1a7e")
	bucket.Add(w.aID+"/"+late+".webm", 10)
	got = c.VideosBatch(ctx, w.p1, []string{w.aID}, map[string]string{w.aID: chunkName(61)})
	if _, ok := got[w.aID]["videos"][late]; !ok {
		t.Fatalf("late upload missed: %v", got[w.aID]["videos"])
	}

	// A since that cannot be read means a full listing.
	got = c.VideosBatch(ctx, w.p1, []string{w.aID}, map[string]string{w.aID: "garbage"})
	if n := len(got[w.aID]["videos"]); n != 63 {
		t.Fatalf("listing with a bad since: %d chunks, want 63", n)
	}
	// since does not open a submission the caller may not watch.
	got = c.VideosBatch(ctx, w.p1, []string{w.bID}, map[string]string{w.bID: chunkName(1)})
	if len(got) != 0 {
		t.Fatalf("since leaked another proctor's candidate: %+v", got)
	}
}

// The bucket listings of one batch run side by side, but no more than
// videoListers at once.
func TestVideosBatchListsInParallel(t *testing.T) {
	w := newWatched(t)
	c := w.c
	defer core.SetVideoListers(2)()
	bucket.ListDelay = 30 * time.Millisecond
	defer func() { bucket.ListDelay = 0 }()

	got := c.VideosBatch(context.Background(), boss(t, c), []string{w.aID, w.bID, w.ccID}, nil)
	if len(got) != 3 {
		t.Fatalf("batch: %+v", got)
	}
	if lists, _, peak := bucket.Counts(); lists != 3 || peak != 2 {
		t.Fatalf("%d listings, %d at once; want 3, 2 at once", lists, peak)
	}
}
