package core_test

import (
	"bytes"
	"encoding/base64"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// One attempt cannot fill the bucket: what it may upload in all is capped
// by the exam's length, well above what the exam page sends.
func TestRecordingBudget(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) { in.EnableVideoProctoring = fb(true) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, otherID := enrol(t, c, s.ID, "b@example.com")
	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{u, id}, {other, otherID}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
	}

	// A 60-minute exam: 16 MiB plus 70 minutes at 3 MiB.
	const budget = 16<<20 + 70*core.VideoBudgetPerMinute
	// What the page really sends, 150 kbps for the hour, fits twice over.
	if need := int64(150_000 / 8 * 60 * 60); 2*need > budget {
		t.Fatalf("budget %d does not leave room for %d", budget, need)
	}
	var signed int64
	for {
		_, err := c.VideoUploadURL(ctx, u, id, core.MaxVideoChunkBytes)
		clock.Advance(5 * time.Second)
		if err != nil {
			wantMsg(t, err, 429, "recording upload allowance")
			break
		}
		signed += core.MaxVideoChunkBytes
		if signed > budget {
			t.Fatalf("signed %d bytes, over the budget of %d", signed, budget)
		}
	}
	if signed < budget-core.MaxVideoChunkBytes {
		t.Fatalf("stopped at %d bytes, well under the budget of %d", signed, budget)
	}
	// A smaller chunk that still fits is signed; the refused ones cost
	// nothing.
	left := int64(budget) - signed
	_, err := c.VideoUploadURL(ctx, u, id, left)
	noErr(t, err)
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, u, id, 1)
	wantCode(t, err, 429)
	// Another candidate has a budget of their own.
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, other, otherID, core.MaxVideoChunkBytes)
	noErr(t, err)
}

// Extra time given to a candidate raises their budget.
func TestRecordingBudgetExtraTime(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) { in.EnableScreenRecording = fb(true) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	_, err := tdb.DB.Exec(`UPDATE submissions SET additional_time_given = 30 WHERE id = $1`, id)
	noErr(t, err)
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, id)
	noErr(t, err)
	// Screenshots only: 16 MiB plus (60 + 30 + 10) minutes at 1 MiB.
	const budget = 16<<20 + 100*core.ScreenshotBudgetPerMinute
	n := 0
	for {
		_, err := c.ScreenshotUploadURL(ctx, u, id, core.MaxScreenshotBytes)
		clock.Advance(2 * time.Second)
		if err != nil {
			wantCode(t, err, 429)
			break
		}
		n++
	}
	if want := budget / core.MaxScreenshotBytes; n != want {
		t.Fatalf("%d screenshots signed, want %d", n, want)
	}
}

func TestPurgeRecordings(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) { in.EnableVideoProctoring = fb(true) })

	// Attempt A ends now, B twenty days later.
	sa := mkSchedule(t, c, "first", e.ID, 1)
	ua, a := enrol(t, c, sa.ID, "a@example.com")
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(ua, a)
	noErr(t, err)
	_, err = c.EndExam(ua, a)
	noErr(t, err)
	clock.Advance(20 * 24 * time.Hour)
	sb := mkSchedule(t, c, "second", e.ID, 1)
	ub, b := enrol(t, c, sb.ID, "b@example.com")
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(ub, b)
	noErr(t, err)
	_, err = c.EndExam(ub, b)
	noErr(t, err)
	for _, id := range []string{a, b} {
		bucket.Add(id+"/1-x.webm", 10)
		bucket.Add(id+"/screenshots/1-x.jpg", 10)
	}

	// The default keeps a year: nothing is due.
	clock.Advance(15 * 24 * time.Hour)
	n, err := c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n != 0 || len(bucket.Keys("")) != 4 {
		t.Fatalf("purged %d with a year's retention", n)
	}

	// 30 days: A (35 days old) goes, B (15) stays.
	st, err := c.GetSettings()
	noErr(t, err)
	st.RecordingRetentionDays = 30
	noErr(t, c.SaveSettings(st))
	n, err = c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n != 1 || len(bucket.Keys(a+"/")) != 0 || len(bucket.Keys(b+"/")) != 2 {
		t.Fatalf("purged %d: %v", n, bucket.Keys(""))
	}
	// A is done with: not listed again.
	n, err = c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("purged %d again", n)
	}
	var purged *time.Time
	noErr(t, tdb.DB.Get(&purged, `SELECT recordings_purged_at FROM submissions WHERE id = $1`, a))
	if purged == nil {
		t.Fatal("A not marked as purged")
	}

	// When the bucket fails, B is not marked, and is tried again.
	clock.Advance(20 * 24 * time.Hour)
	bucket.Fail = true
	if _, err := c.PurgeRecordings(ctx, 10); err == nil {
		t.Fatal("a failed delete was not reported")
	}
	bucket.Fail = false
	n, err = c.PurgeRecordings(ctx, 10)
	noErr(t, err)
	if n != 1 || len(bucket.Keys("")) != 0 {
		t.Fatalf("retry purged %d: %v", n, bucket.Keys(""))
	}
}

// Without a bucket nothing is marked as deleted.
func TestPurgeWithoutBucket(t *testing.T) {
	setup(t)
	c := core.New(tdb.DB, tdb.Queries, core.Opt{Now: clock.Now})
	n, err := c.PurgeRecordings(ctx, 10)
	if err != nil || n != 0 {
		t.Fatalf("purge without a bucket: %d, %v", n, err)
	}
}

func TestStorageReport(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	// Managers run exams but do not see the cluster.
	_, err := c.StorageReport(ctx, boss(t, c))
	wantCode(t, err, 403)
	if _, err := c.StorageReport(ctx, nil); err == nil {
		t.Fatal("no one read the storage report")
	}

	e := paper(t, c, "Recorded", func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableScreenRecording = fb(true), fb(true)
	})
	plain := paper(t, c, "Plain", nil)
	s := mkSchedule(t, c, "soon", e.ID, 24)
	for _, email := range []string{"a@example.com", "b@example.com", "c@example.com"} {
		enrol(t, c, s.ID, email)
	}
	enrol(t, c, mkSchedule(t, c, "plain", plain.ID, 24).ID, "d@example.com")
	enrol(t, c, mkSchedule(t, c, "later", e.ID, 24*10).ID, "e@example.com")
	var candidate *models.User
	candidate, err = c.GetUserByEmail("e@example.com")
	noErr(t, err)
	_, err = c.StorageReport(ctx, candidate)
	wantCode(t, err, 403)

	free := int64(1 << 30)
	quota := int64(10 << 30)
	bucket.UsageReport = &models.StorageUsage{
		Health: "healthy", StorageNodes: 1, StorageNodesUp: 1,
		BucketBytes: 9 << 30, QuotaBytes: &quota, FreeBytes: free,
		Nodes: []models.NodeDisk{{ID: "n1", Up: true, Available: free, Total: 100 << 30}},
	}
	rep, err := c.StorageReport(ctx, admin)
	noErr(t, err)
	// Three 60-minute attempts within the week; the plain exam and the one
	// in ten days do not count.
	if rep.Upcoming.Attempts != 3 || rep.Upcoming.Schedules != 1 || rep.Upcoming.Bytes <= 0 || rep.RetentionDays != 365 {
		t.Fatalf("estimate: %+v", rep)
	}
	text := strings.Join(rep.Warnings, "\n")
	for _, want := range []string{"99% full", "90% of their size limit"} {
		if !strings.Contains(text, want) {
			t.Errorf("warnings %q lack %q", text, want)
		}
	}
	// A disk too small for the week's exams is warned about.
	bucket.UsageReport.FreeBytes, bucket.UsageReport.Nodes[0].Available = 1<<20, 1<<20
	rep, err = c.StorageReport(ctx, admin)
	noErr(t, err)
	if !strings.Contains(strings.Join(rep.Warnings, "\n"), "free on the fullest disk") {
		t.Fatalf("no warning for a small disk: %v", rep.Warnings)
	}

	// When Garage's admin API fails, the rest of the report still comes.
	bucket.UsageErr = errors.New("connection refused")
	rep, err = c.StorageReport(ctx, admin)
	if !core.IsUsageError(err) || rep == nil || rep.Usage != nil || rep.UsageError == "" || rep.Upcoming.Attempts != 3 {
		t.Fatalf("report on a failed admin API: %+v, %v", rep, err)
	}
	if strings.Contains(rep.UsageError, "connection refused") {
		t.Fatal("the cause reached the page")
	}
}

// webm is the start of a WebM file, as every webcam chunk is.
var webm = []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81}

func token(t *testing.T, url string) string {
	t.Helper()
	if !strings.HasPrefix(url, core.UploadPath) {
		t.Fatalf("ticket URL %s", url)
	}
	return strings.TrimPrefix(url, core.UploadPath)
}

// Files reach the bucket only through a signed ticket: once, from its owner,
// exactly as declared, and only while the attempt is under way.
func TestReceiveUpload(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) {
		in.EnableVideoProctoring, in.EnableScreenRecording = fb(true), fb(true)
	})
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, otherID := enrol(t, c, s.ID, "b@example.com")
	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{u, id}, {other, otherID}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
	}
	ticket := func() (string, string) {
		t.Helper()
		clock.Advance(5 * time.Second)
		tk, err := c.VideoUploadURL(ctx, u, id, int64(len(webm)))
		noErr(t, err)
		return token(t, tk.URL), tk.Key
	}
	send := func(who *models.User, tok, ct string, length int64, body []byte) error {
		return c.ReceiveUpload(ctx, who, tok, ct, length, bytes.NewReader(body))
	}

	tok, key := ticket()
	if sub, ok := c.UploadSubmission(tok); !ok || sub != id {
		t.Fatalf("UploadSubmission = %q, %v", sub, ok)
	}
	noErr(t, send(u, tok, "video/webm", int64(len(webm)), webm))
	if !bytes.Equal(bucket.Data[key], webm) || len(bucket.Puts) != 1 {
		t.Fatalf("stored %v under %s: %v", bucket.Data[key], key, bucket.Puts)
	}
	// Once only.
	wantCode(t, send(u, tok, "video/webm", int64(len(webm)), webm), 410)

	// A refused file stores nothing, and the ticket is still good for the
	// right file from its owner.
	for name, try := range map[string]struct {
		who    *models.User
		ct     string
		length int64
		body   []byte
		code   int
		msg    string
	}{
		"someone else's":    {other, "video/webm", 8, webm, 403, "someone else's"},
		"no one":            {nil, "video/webm", 8, webm, 403, "someone else's"},
		"another type":      {u, "text/html", 8, webm, 400, "must be video/webm"},
		"a larger body":     {u, "video/webm", 9, append(webm[:8:8], 0), 400, "exactly 8 bytes"},
		"no length":         {u, "video/webm", -1, webm, 400, "exactly 8 bytes"},
		"not webm":          {u, "video/webm", 8, []byte("<html>x>"), 400, "not a video/webm"},
		"a short body":      {u, "video/webm", 8, webm[:6], 400, ""},
		"type with charset": {u, "video/webm; codecs=vp8", 8, webm, 0, ""},
	} {
		tok, key := ticket()
		err := send(try.who, tok, try.ct, try.length, try.body)
		if try.code == 0 {
			noErr(t, err)
			continue
		}
		if try.msg != "" {
			wantMsg(t, err, try.code, try.msg)
		} else {
			wantCode(t, err, try.code)
		}
		if _, ok := bucket.Data[key]; ok {
			t.Fatalf("%s: stored", name)
		}
		noErr(t, send(u, tok, "video/webm", 8, webm))
		wantCode(t, send(u, tok, "video/webm", 8, webm), 410)
	}
	if len(bucket.Puts) != 9 {
		t.Fatalf("puts: %v", bucket.Puts)
	}

	// Malformed, forged and altered tokens.
	wantCode(t, send(u, strings.Repeat("a", 64), "video/webm", 8, webm), 404)
	wantCode(t, send(u, "../../etc", "video/webm", 8, webm), 404)
	wantCode(t, send(u, strings.Repeat("a", 40)+"."+strings.Repeat("b", 43), "video/webm", 8, webm), 404)
	tok, _ = ticket()
	payload, sig, _ := strings.Cut(tok, ".")
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	noErr(t, err)
	bigger := base64.RawURLEncoding.EncodeToString(bytes.Replace(raw, []byte(`"n":8`), []byte(`"n":9`), 1))
	wantCode(t, send(u, bigger+"."+sig, "video/webm", 9, append(webm[:8:8], 0)), 404)
	wantCode(t, send(u, tok+"x", "video/webm", 8, webm), 404)

	// Another server of the same site, sharing the database, takes a
	// ticket this one made, and knows it was used.
	c2 := core.New(tdb.DB, tdb.Queries, core.Opt{Media: bucket, Now: clock.Now, RootURL: "http://invigil.test"})
	tok, key = ticket()
	noErr(t, c2.ReceiveUpload(ctx, u, tok, "video/webm", 8, bytes.NewReader(webm)))
	if _, ok := bucket.Data[key]; !ok {
		t.Fatal("the other server did not store it")
	}
	wantCode(t, send(u, tok, "video/webm", 8, webm), 410)

	// Used tickets are forgotten once expired.
	var claims int
	noErr(t, tdb.DB.Get(&claims, `SELECT count(*) FROM upload_claims`))
	if claims == 0 {
		t.Fatal("no claims recorded")
	}
	clock.Advance(3 * time.Minute)
	noErr(t, c.ForgetUploadClaims())
	noErr(t, tdb.DB.Get(&claims, `SELECT count(*) FROM upload_claims`))
	if claims != 0 {
		t.Fatalf("%d claims left", claims)
	}

	// A screenshot must be a JPEG.
	clock.Advance(5 * time.Second)
	st, err := c.ScreenshotUploadURL(ctx, u, id, 8)
	noErr(t, err)
	wantMsg(t, send(u, token(t, st.URL), "image/jpeg", 8, webm), 400, "not a image/jpeg")
	clock.Advance(5 * time.Second)
	st, err = c.ScreenshotUploadURL(ctx, u, id, 8)
	noErr(t, err)
	jpeg := []byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0x10, 'J', 'F'}
	noErr(t, send(u, token(t, st.URL), "image/jpeg", 8, jpeg))

	// A ticket expires after a minute.
	tok, _ = ticket()
	clock.Advance(61 * time.Second)
	wantCode(t, send(u, tok, "video/webm", 8, webm), 410)

	// For ten minutes after the paper is in, what the page recorded before
	// may still arrive; then no more.
	tok, _ = ticket()
	_, err = c.EndExam(u, id)
	noErr(t, err)
	noErr(t, send(u, tok, "video/webm", 8, webm))
	tok, _ = ticket()
	noErr(t, send(u, tok, "video/webm", 8, webm))
	clock.Advance(9*time.Minute + 20*time.Second)
	tok, _ = ticket()
	clock.Advance(40 * time.Second)
	wantMsg(t, send(u, tok, "video/webm", 8, webm), 403, "submitted")
	clock.Advance(5 * time.Second)
	_, err = c.VideoUploadURL(ctx, u, id, 8)
	wantMsg(t, err, 403, "submitted")

	// Storage trouble is a server error.
	clock.Advance(5 * time.Second)
	tk, err := c.VideoUploadURL(ctx, other, otherID, 8)
	noErr(t, err)
	bucket.Fail = true
	wantCode(t, send(other, token(t, tk.URL), "video/webm", 8, webm), 500)
	bucket.Fail = false
	// The page tries the same ticket again.
	noErr(t, send(other, token(t, tk.URL), "video/webm", 8, webm))
}

func TestOpenRecording(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Recorded", func(in *core.ExamInput) { in.EnableVideoProctoring = fb(true) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	stranger := mkUser(t, c, "stranger@example.com", models.RoleProctor)
	chunk := "1700000001000-aaaaaaaa.webm"
	noErr(t, bucket.Put(ctx, id+"/"+chunk, "text/html", 8, bytes.NewReader(webm)))
	noErr(t, bucket.Put(ctx, id+"/screenshots/1700000001000-bbbbbbbb.jpg", "image/jpeg", 3, bytes.NewReader([]byte{1, 2, 3})))

	read := func(r *core.Recording) []byte {
		t.Helper()
		defer r.Close()
		b, _ := io.ReadAll(r.Body)
		return b
	}
	for _, who := range []*models.User{proctor, boss(t, c)} {
		r, err := c.OpenRecording(ctx, who, id, chunk, "")
		noErr(t, err)
		// Served as what the name says, whatever was stored.
		if b := read(r); !bytes.Equal(b, webm) || r.ContentType != "video/webm" || r.ContentRange != "" {
			t.Fatalf("whole chunk: %v %+v", b, r)
		}
	}
	r, err := c.OpenRecording(ctx, proctor, id, chunk, "bytes=2-3")
	noErr(t, err)
	if b := read(r); !bytes.Equal(b, webm[2:4]) || r.ContentRange != "bytes 2-3/8" || r.Length != 2 {
		t.Fatalf("range: %v %+v", b, r)
	}
	r, err = c.OpenRecording(ctx, proctor, id, "screenshots/1700000001000-bbbbbbbb.jpg", "")
	noErr(t, err)
	if b := read(r); len(b) != 3 || r.ContentType != "image/jpeg" {
		t.Fatalf("screenshot: %+v", r)
	}
	_, err = c.OpenRecording(ctx, proctor, id, chunk, "bytes=50-60")
	wantCode(t, err, 416)
	_, err = c.OpenRecording(ctx, proctor, id, "1700000009000-cccccccc.webm", "")
	wantCode(t, err, 404)

	// The candidate and other proctors may not watch.
	for _, who := range []*models.User{u, stranger, nil} {
		_, err := c.OpenRecording(ctx, who, id, chunk, "")
		wantCode(t, err, 403)
	}
	// Only recording names: nothing else in the bucket, no way out of the
	// submission.
	noErr(t, bucket.Put(ctx, id+"/notes.txt", "text/plain", 1, strings.NewReader("x")))
	for _, name := range []string{"notes.txt", "../other/" + chunk, "screenshots/../" + chunk, "", "/" + chunk, "uploads/a.png"} {
		_, err := c.OpenRecording(ctx, proctor, id, name, "")
		wantCode(t, err, 404)
	}
	// The slots are all given back.
	for range 200 {
		r, err := c.OpenRecording(ctx, proctor, id, chunk, "")
		noErr(t, err)
		r.Close()
	}
}
