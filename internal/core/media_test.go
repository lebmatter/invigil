package core_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

var ctx = context.Background()

func TestUploadTickets(t *testing.T) {
	c := setup(t)
	recorded := paper(t, c, "Recorded", func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableScreenRecording = fb(true), fb(true)
	})
	plain := paper(t, c, "Plain", nil)
	s := mkSchedule(t, c, "sched", recorded.ID, 1)
	sp2 := mkSchedule(t, c, "plain", plain.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, otherID := enrol(t, c, s.ID, "b@example.com")
	pu, pid := enrol(t, c, sp2.ID, "p@example.com")

	// Not before the exam is under way.
	_, err := c.VideoUploadURL(ctx, u, id, 1000)
	wantMsg(t, err, 403, "not started")

	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{u, id}, {other, otherID}, {pu, pid}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
	}

	// Only into one's own submission.
	_, err = c.VideoUploadURL(ctx, other, id, 1000)
	wantCode(t, err, 403)
	_, err = c.ScreenshotUploadURL(ctx, boss(t, c), id, 1000)
	wantCode(t, err, 403)
	_, err = c.VideoUploadURL(ctx, u, "nope", 1000)
	wantCode(t, err, 404)
	// Only when the exam records that kind of media.
	_, err = c.VideoUploadURL(ctx, pu, pid, 1000)
	wantMsg(t, err, 403, "Video proctoring is not enabled")
	_, err = c.ScreenshotUploadURL(ctx, pu, pid, 1000)
	wantMsg(t, err, 403, "Screen recording is not enabled")
	// Size limits: 10 MB a chunk, 2 MB a screenshot.
	for _, size := range []int64{0, -1, core.MaxVideoChunkBytes + 1} {
		_, err = c.VideoUploadURL(ctx, u, id, size)
		wantMsg(t, err, 400, "File size must be between")
	}
	_, err = c.ScreenshotUploadURL(ctx, u, id, core.MaxScreenshotBytes+1)
	wantCode(t, err, 400)
	if len(bucket.Puts) != 0 {
		t.Fatalf("a refused request was signed: %v", bucket.Puts)
	}

	tk, err := c.VideoUploadURL(ctx, u, id, core.MaxVideoChunkBytes)
	noErr(t, err)
	keyRe := regexp.MustCompile(`^` + id + `/\d{13}-[0-9a-f]{8}\.webm$`)
	if !keyRe.MatchString(tk.Key) || tk.Method != "PUT" || tk.Headers["Content-Type"] != "video/webm" ||
		tk.ExpectedSize != core.MaxVideoChunkBytes || tk.MaxBytes != core.MaxVideoChunkBytes || tk.ExpiresIn != 60 ||
		!strings.Contains(tk.URL, tk.Key) {
		t.Fatalf("video ticket: %+v", tk)
	}
	// What was signed: the server's key, the pinned type, the exact size, a minute.
	if want := fmt.Sprintf("%s video/webm %d 1m0s", tk.Key, core.MaxVideoChunkBytes); bucket.Puts[0] != want {
		t.Fatalf("signed %q, want %q", bucket.Puts[0], want)
	}

	// One video URL per five seconds per submission; screenshots have
	// their own, faster, allowance; other candidates are unaffected.
	_, err = c.VideoUploadURL(ctx, u, id, 1000)
	wantMsg(t, err, 429, "too frequently")
	st, err := c.ScreenshotUploadURL(ctx, u, id, 2000)
	noErr(t, err)
	if !regexp.MustCompile(`^`+id+`/screenshots/\d{13}-[0-9a-f]{8}\.jpg$`).MatchString(st.Key) ||
		st.Headers["Content-Type"] != "image/jpeg" || st.MaxBytes != core.MaxScreenshotBytes {
		t.Fatalf("screenshot ticket: %+v", st)
	}
	_, err = c.ScreenshotUploadURL(ctx, u, id, 2000)
	wantCode(t, err, 429)
	_, err = c.VideoUploadURL(ctx, other, otherID, 1000)
	noErr(t, err)
	clock.Advance(2 * time.Second)
	_, err = c.ScreenshotUploadURL(ctx, u, id, 2000)
	noErr(t, err)
	_, err = c.VideoUploadURL(ctx, u, id, 1000)
	wantCode(t, err, 429)
	clock.Advance(3 * time.Second)
	tk2, err := c.VideoUploadURL(ctx, u, id, 1000)
	noErr(t, err)
	if tk2.Key == tk.Key {
		t.Fatal("two tickets share a key")
	}

	// Storage trouble is an error, not a panic or a fake URL.
	clock.Advance(10 * time.Second)
	bucket.Fail = true
	_, err = c.VideoUploadURL(ctx, u, id, 1000)
	wantCode(t, err, 500)
	bucket.Fail = false

	// Nothing more once the paper is in, or after time is up.
	clock.Advance(10 * time.Second)
	_, err = c.EndExam(u, id)
	noErr(t, err)
	_, err = c.VideoUploadURL(ctx, u, id, 1000)
	wantMsg(t, err, 403, "submitted")
	clock.Advance(2 * time.Hour)
	_, err = c.VideoUploadURL(ctx, other, otherID, 1000)
	wantMsg(t, err, 403, "has ended")
	if sub(t, c, otherID).Status != models.SubSubmitted {
		t.Fatal("an expired paper was not submitted")
	}
}

func TestRecordingsListing(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableScreenRecording = fb(true), fb(true)
	})
	plain := paper(t, c, "Plain", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	sp2 := mkSchedule(t, c, "plain", plain.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	_, otherID := enrol(t, c, s.ID, "b@example.com")
	_, plainID := enrol(t, c, sp2.ID, "p@example.com")
	stranger := mkUser(t, c, "stranger@example.com", models.RoleProctor)

	bucket.Add(id+"/1700000002000-bbbbbbbb.webm", 10)
	bucket.Add(id+"/1700000001000-aaaaaaaa.webm", 10)
	bucket.Add(id+"/notes.txt", 1)
	bucket.Add(id+"/screenshots/1700000003000-cccccccc.jpg", 30)
	bucket.Add(id+"/screenshots/1700000001500-dddddddd.jpg", 20)
	// A submission whose id merely starts with this one must not leak in.
	bucket.Add(id+"x/1700000009000-eeeeeeee.webm", 10)
	bucket.Add(otherID+"/1700000005000-ffffffff.webm", 10)

	// The candidate does not get their own recordings; nor does a proctor
	// of something else.
	for _, who := range []*models.User{u, stranger, nil} {
		_, err := c.Videos(ctx, who, id)
		wantCode(t, err, 403)
		_, err = c.Screenshots(ctx, who, id)
		wantCode(t, err, 403)
	}
	_, err = c.Videos(ctx, proctor, "nope")
	wantCode(t, err, 404)

	for _, who := range []*models.User{proctor, boss(t, c)} {
		vids, err := c.Videos(ctx, who, id)
		noErr(t, err)
		if len(vids) != 2 || !strings.Contains(vids["1700000001000-aaaaaaaa"], id+"/1700000001000-aaaaaaaa.webm") ||
			!strings.Contains(vids["1700000002000-bbbbbbbb"], "ttl=15m0s") {
			t.Fatalf("videos: %v", vids)
		}
		shots, err := c.Screenshots(ctx, who, id)
		noErr(t, err)
		if len(shots) != 2 || shots[0].Filename != "1700000001500-dddddddd.jpg" || shots[0].Size != 20 ||
			shots[1].Key != id+"/screenshots/1700000003000-cccccccc.jpg" || !strings.Contains(shots[1].URL, "get-signature") {
			t.Fatalf("screenshots: %+v", shots)
		}
	}
	// The proctor page polls; the bucket is not listed again within seconds.
	lists := bucket.Lists
	_, err = c.Videos(ctx, proctor, id)
	noErr(t, err)
	if bucket.Lists != lists {
		t.Fatal("video list was not cached")
	}
	bucket.Add(id+"/1700000004000-99999999.webm", 10)
	clock.Advance(16 * time.Second)
	vids, err := c.Videos(ctx, proctor, id)
	noErr(t, err)
	if len(vids) != 3 {
		t.Fatalf("cache did not expire: %v", vids)
	}

	// An exam that records no video lists none, without asking the bucket.
	bucket.Add(plainID+"/1700000001000-aaaaaaaa.webm", 10)
	vids, err = c.Videos(ctx, boss(t, c), plainID)
	noErr(t, err)
	if len(vids) != 0 {
		t.Fatalf("videos for an unrecorded exam: %v", vids)
	}

	// Storage trouble surfaces as an error.
	bucket.Fail = true
	_, err = c.Screenshots(ctx, proctor, id)
	wantCode(t, err, 500)
	_, err = c.Videos(ctx, proctor, otherID)
	wantCode(t, err, 500)
	bucket.Fail = false

	// Deleting a submission's recordings takes only its own.
	noErr(t, c.DeleteRecordings(ctx, id))
	noErr(t, c.DeleteRecordings(ctx, ""))
	if len(bucket.Objects) != 3 || bucket.Objects[id+"x/1700000009000-eeeeeeee.webm"] == 0 {
		t.Fatalf("after delete: %v", bucket.Objects)
	}
	vids, err = c.Videos(ctx, proctor, id)
	noErr(t, err)
	if len(vids) != 0 {
		t.Fatal("deleted videos still listed")
	}
}

func TestMediaNotConfigured(t *testing.T) {
	setup(t)
	c := core.New(tdb.DB, tdb.Queries, core.Opt{Now: clock.Now, BcryptCost: bcrypt.MinCost})
	if c.HasMedia() {
		t.Fatal("HasMedia without a bucket")
	}
	e := paper(t, c, "Recorded", func(in *core.ExamInput) { in.EnableVideoProctoring = fb(true) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(u, id)
	noErr(t, err)

	_, err = c.VideoUploadURL(ctx, u, id, 1000)
	wantMsg(t, err, 503, "not configured")
	vids, err := c.Videos(ctx, boss(t, c), id)
	noErr(t, err)
	shots, err := c.Screenshots(ctx, boss(t, c), id)
	noErr(t, err)
	if len(vids) != 0 || len(shots) != 0 {
		t.Fatal("recordings listed without a bucket")
	}
	noErr(t, c.DeleteRecordings(ctx, id))
}
