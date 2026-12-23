package core_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/models"
)

// recording starts an attempt of an exam that records video and screens,
// and returns its candidate and submission, the clock past its start.
func recording(t *testing.T, c *core.Core, email string) (*models.User, string) {
	t.Helper()
	e := paper(t, c, "Recorded "+email, func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableScreenRecording = fb(true), fb(true)
	})
	s := mkSchedule(t, c, "sched "+email, e.ID, 1)
	u, id := enrol(t, c, s.ID, email)
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	return u, id
}

// jpeg is the start of a JPEG file, as every screenshot is.
var jpeg = []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F', 'I', 'F'}

// Recordings kept as files on this server: in through a ticket, out to
// the proctor with ranges, listed, reported and deleted after retention.
func TestRecordingsOnDisk(t *testing.T) {
	c := setup(t)
	dir := filepath.Join(t.TempDir(), "recordings")
	disk, err := media.NewDisk(dir, 0)
	noErr(t, err)
	defer disk.Close()
	c.SetMedia(disk)
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)

	u, id := recording(t, c, "a@example.com")
	tk, err := c.VideoUploadURL(ctx, u, id, int64(len(webm)))
	noErr(t, err)
	noErr(t, c.ReceiveUpload(ctx, u, token(t, tk.URL), "video/webm", int64(len(webm)), bytes.NewReader(webm)))
	clock.Advance(5 * time.Second)
	sk, err := c.ScreenshotUploadURL(ctx, u, id, int64(len(jpeg)))
	noErr(t, err)
	noErr(t, c.ReceiveUpload(ctx, u, token(t, sk.URL), "image/jpeg", int64(len(jpeg)), bytes.NewReader(jpeg)))

	// The files are where the keys say, below the directory.
	if b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(tk.Key))); err != nil || !bytes.Equal(b, webm) {
		t.Fatalf("video file: %v %v", b, err)
	}

	videos, err := c.Videos(ctx, admin, id)
	noErr(t, err)
	if len(videos) != 1 {
		t.Fatalf("videos %v", videos)
	}
	shots, err := c.Screenshots(ctx, admin, id)
	noErr(t, err)
	if len(shots) != 1 || shots[0].Key != sk.Key || shots[0].Size != int64(len(jpeg)) {
		t.Fatalf("screenshots %+v", shots)
	}

	name := tk.Key[len(id)+1:]
	r, err := c.OpenRecording(ctx, admin, id, name, "bytes=1-3")
	noErr(t, err)
	b, _ := io.ReadAll(r.Body)
	r.Close()
	if !bytes.Equal(b, webm[1:4]) || r.ContentRange != "bytes 1-3/8" || r.ContentType != "video/webm" {
		t.Fatalf("range %v %+v", b, r)
	}
	_, err = c.OpenRecording(ctx, admin, id, name, "bytes=100-")
	wantCode(t, err, 416)
	for _, bad := range []string{"../" + id + "/" + name, "screenshots/../../x.webm"} {
		_, err = c.OpenRecording(ctx, admin, id, bad, "")
		wantCode(t, err, 404)
	}
	noErr(t, c.CheckStorage(ctx, admin))

	rep, err := c.StorageReport(ctx, admin)
	noErr(t, err)
	if rep.Provider != "filesystem" || rep.Usage == nil || rep.Usage.BucketBytes != int64(len(webm)+len(jpeg)) ||
		rep.Usage.BucketObjects != 2 || len(rep.Usage.Nodes) != 1 || rep.Usage.Nodes[0].Total <= 0 {
		t.Fatalf("report %+v %+v", rep, rep.Usage)
	}

	// After the retention the attempt's directory is gone.
	_, err = c.EndExam(u, id)
	noErr(t, err)
	st, err := c.GetSettings()
	noErr(t, err)
	st.RecordingRetentionDays = 1
	noErr(t, c.SaveSettings(st))
	clock.Advance(48 * time.Hour)
	n, err := c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("purged %d", n)
	}
	if _, err := os.Stat(filepath.Join(dir, id)); !os.IsNotExist(err) {
		t.Fatalf("the attempt's recordings are still there: %v", err)
	}
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

// Past the size limit, or with the disk nearly full, no ticket is made:
// the page is told to try later (503) and keeps the file.
func TestRecordingRoom(t *testing.T) {
	c := setup(t)
	u, id := recording(t, c, "a@example.com")
	ticket := func() error {
		t.Helper()
		clock.Advance(5 * time.Second)
		_, err := c.VideoUploadURL(ctx, u, id, 1000)
		return err
	}

	// No limit and no disk to measure: anything goes.
	noErr(t, ticket())

	// A limit of 2500 bytes: 1000 are counted, the next 1000 fit, the
	// third would not.
	bucket.Limit = 2500
	noErr(t, ticket())
	err := ticket()
	wantMsg(t, err, 503, "Recording storage is full")
	// The refused ticket was not counted against the attempt either.
	var used int64
	noErr(t, tdb.DB.Get(&used, `SELECT media_bytes FROM submissions WHERE id = $1`, id))
	if used != 2000 {
		t.Fatalf("attempt counted %d bytes", used)
	}
	// Another attempt counts toward the same limit.
	u2, id2 := recording(t, c, "b@example.com")
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, u2, id2, 1000)
	wantCode(t, err, 503)
	// A larger limit lets them through again.
	bucket.Limit = 10_000
	noErr(t, ticket())

	// A disk keeps 5% free (1 GiB at least): 100 GiB with 6 GiB free
	// takes recordings, with 4 GiB free does not.
	bucket.Limit = 0
	bucket.DiskTotal, bucket.DiskFree = 100<<30, 6<<30
	noErr(t, ticket())
	bucket.DiskFree = 4 << 30
	wantCode(t, ticket(), 503)
	// On a small disk the 1 GiB floor holds.
	bucket.DiskTotal, bucket.DiskFree = 10<<30, 1<<30
	wantCode(t, ticket(), 503)
	bucket.DiskFree = 2 << 30
	noErr(t, ticket())
}

// Deleting recordings frees room under the limit at once.
func TestRecordingRoomAfterPurge(t *testing.T) {
	c := setup(t)
	u, id := recording(t, c, "a@example.com")
	clock.Advance(5 * time.Second)
	_, err := c.VideoUploadURL(ctx, u, id, 1000)
	noErr(t, err)
	_, err = c.EndExam(u, id)
	noErr(t, err)
	bucket.Limit = 1500

	u2, id2 := recording(t, c, "b@example.com")
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, u2, id2, 1000)
	wantCode(t, err, 503)

	st, err := c.GetSettings()
	noErr(t, err)
	st.RecordingRetentionDays = 1
	noErr(t, c.SaveSettings(st))
	clock.Advance(25 * time.Hour)
	u3, id3 := recording(t, c, "c@example.com")
	n, err := c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n < 1 {
		t.Fatalf("purged %d", n)
	}
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, u3, id3, 1000)
	noErr(t, err)
}

// A bucket that reports nothing itself (S3, R2) is reported from what
// attempts uploaded, against its limit.
func TestStorageReportFromUploads(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	bucket.Name, bucket.NoUsage, bucket.Limit = "r2", true, 2000
	u, id := recording(t, c, "a@example.com")
	clock.Advance(5 * time.Second)
	_, err := c.VideoUploadURL(ctx, u, id, 1700)
	noErr(t, err)

	rep, err := c.StorageReport(ctx, admin)
	noErr(t, err)
	if rep.Provider != "r2" || rep.Usage == nil || rep.Usage.BucketBytes != 1700 || rep.Usage.BucketObjects != -1 ||
		rep.Usage.QuotaBytes == nil || *rep.Usage.QuotaBytes != 2000 || rep.Usage.FreeBytes != -1 || rep.UsageError != "" {
		t.Fatalf("report %+v %+v", rep, rep.Usage)
	}
	// The schedule made here is a coming exam that cannot fit either.
	if len(rep.Warnings) != 2 || rep.Warnings[0] != "Recordings are at 85% of their size limit." ||
		!strings.Contains(rep.Warnings[1], "left under the size limit") {
		t.Fatalf("warnings %q", rep.Warnings)
	}

	// With storage off the report says so.
	c.SetMedia(nil)
	rep, err = c.StorageReport(ctx, admin)
	noErr(t, err)
	if rep.Provider != "" || rep.UsageError != "Recording storage is off." {
		t.Fatalf("report without storage %+v", rep)
	}
}
