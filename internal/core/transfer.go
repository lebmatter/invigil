package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Recordings pass through the application: the exam page PUTs each file
// to UploadPath with the token from its upload ticket, and proctors play
// them from RecordingPath. The recordings bucket is never reachable from a
// browser.
const (
	UploadPath    = "/api/media/upload/"
	RecordingPath = "/api/media/recording/"
)

// RecordingURL is where a recording with this bucket key is served.
func RecordingURL(key string) string { return RecordingPath + key }

// How many recordings may stream through one server at once, unless
// Opt says otherwise. A request beyond that waits up to transferWait for a
// slot, then gets a 503; the exam page keeps the file and tries again.
const (
	DefaultMaxUploads   = 1024
	DefaultMaxPlaybacks = 256
	transferWait        = 5 * time.Second
)

// uploadGrant is what an upload ticket allows: one file, of this size and
// type, under this key, from this user, once, until Expires (unix ms). The
// ticket carries it, signed, so any server of the site can take the
// upload; upload_claims makes it single use.
type uploadGrant struct {
	UserID      int64  `json:"u"`
	Submission  string `json:"s"`
	Key         string `json:"k"`
	ContentType string `json:"t"`
	Size        int64  `json:"n"`
	Screenshot  bool   `json:"sc,omitempty"`
	Expires     int64  `json:"x"`
}

// ticketSecretName names the upload ticket signing key in app_secrets.
const ticketSecretName = "upload-ticket-v1"

// ticketKey returns the key upload tickets are signed with. The first
// server to need it makes it; every server reads the same one from the
// database, once.
func (c *Core) ticketKey() ([]byte, error) {
	c.ticketMu.Lock()
	defer c.ticketMu.Unlock()
	if c.ticketSecret != nil {
		return c.ticketSecret, nil
	}
	fresh := make([]byte, 32)
	if _, err := rand.Read(fresh); err != nil {
		return nil, err
	}
	if _, err := c.q.EnsureAppSecret.Exec(ticketSecretName, fresh); err != nil {
		return nil, fmt.Errorf("core: storing the upload signing key: %w", err)
	}
	var key []byte
	if err := c.q.GetAppSecret.Get(&key, ticketSecretName); err != nil {
		return nil, fmt.Errorf("core: reading the upload signing key: %w", err)
	}
	if len(key) < 32 {
		return nil, errors.New("core: the upload signing key is too short")
	}
	c.ticketSecret = key
	return key, nil
}

func ticketMAC(key []byte, payload string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte(payload))
	return m.Sum(nil)
}

// signGrant makes the token of an upload ticket: the grant, then its
// HMAC-SHA256, both base64url.
func (c *Core) signGrant(g *uploadGrant) (string, error) {
	key, err := c.ticketKey()
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return "", err
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + base64.RawURLEncoding.EncodeToString(ticketMAC(key, payload)), nil
}

// tokenRe is the shape of an upload token; maxTokenLen bounds it (a grant
// is a few hundred bytes).
var tokenRe = regexp.MustCompile(`^[A-Za-z0-9_-]{16,}\.[A-Za-z0-9_-]{43}$`)

const maxTokenLen = 1024

var errTicketGone = Errorf(http.StatusGone, "This upload link has expired or was used already.")

// openGrant checks an upload token's signature and expiry and returns
// what it allows.
func (c *Core) openGrant(token string) (*uploadGrant, error) {
	if len(token) > maxTokenLen || !tokenRe.MatchString(token) {
		return nil, NotFound("Upload link")
	}
	key, err := c.ticketKey()
	if err != nil {
		return nil, err
	}
	payload, sig, _ := strings.Cut(token, ".")
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil || !hmac.Equal(got, ticketMAC(key, payload)) {
		return nil, NotFound("Upload link")
	}
	raw, err := base64.RawURLEncoding.DecodeString(payload)
	if err != nil {
		return nil, NotFound("Upload link")
	}
	var g uploadGrant
	if err := json.Unmarshal(raw, &g); err != nil || g.Key == "" || g.Submission == "" {
		return nil, NotFound("Upload link")
	}
	if c.now().UnixMilli() > g.Expires {
		return nil, errTicketGone
	}
	return &g, nil
}

// UploadSubmission returns the submission an upload token is for, without
// using it up, so the caller can apply the submission's checks (Safe Exam
// Browser) first.
func (c *Core) UploadSubmission(token string) (string, bool) {
	g, err := c.openGrant(token)
	if err != nil {
		return "", false
	}
	return g.Submission, true
}

// File signatures: what a recording must start with. An MP4 file starts
// with its ftyp box: four bytes of size, then "ftyp".
var (
	webmMagic = []byte{0x1A, 0x45, 0xDF, 0xA3}
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
	mp4Magic  = []byte("ftyp")
)

// looksLike reports whether the first bytes of a file are those of its
// type, and how many bytes it needs to see.
func looksLike(contentType string) (func(head []byte) bool, int) {
	switch contentType {
	case "image/jpeg":
		return func(h []byte) bool { return bytes.Equal(h, jpegMagic) }, len(jpegMagic)
	case "video/mp4":
		return func(h []byte) bool { return bytes.Equal(h[4:8], mp4Magic) }, 8
	}
	return func(h []byte) bool { return bytes.Equal(h, webmMagic) }, len(webmMagic)
}

// ReceiveUpload takes one file the exam page sends with an upload ticket's
// token and streams it into the bucket. The token is used up whatever
// happens. The file must be the size, type and kind of file the ticket
// was made for, from the same user, while the attempt is still under way.
func (c *Core) ReceiveUpload(ctx context.Context, u *models.User, token, contentType string, length int64, body io.Reader) error {
	g, err := c.openGrant(token)
	if err != nil {
		return err
	}
	if u == nil || g.UserID != u.ID {
		return Forbidden("This upload link is someone else's.")
	}
	// The attempt may have ended since the ticket was made.
	if _, _, err := c.recordable(u, g.Submission); err != nil {
		if ErrCode(err) == http.StatusBadRequest {
			return Forbidden("%s", err.Error())
		}
		return err
	}
	if mt, _, _ := strings.Cut(contentType, ";"); strings.TrimSpace(strings.ToLower(mt)) != g.ContentType {
		return Invalid("The file must be %s.", g.ContentType)
	}
	if length != g.Size {
		return Invalid("The file must be exactly %d bytes.", g.Size)
	}
	store, err := c.media()
	if err != nil {
		return err
	}

	// Look at the first bytes: a webcam chunk is WebM or MP4, a
	// screenshot JPEG, as the ticket says.
	br := bufio.NewReaderSize(body, 512)
	ok, need := looksLike(g.ContentType)
	head, err := br.Peek(need)
	if err != nil || !ok(head) {
		return Invalid("The file is not a %s.", g.ContentType)
	}

	// Use the ticket up. The claim outlives the ticket by a minute so
	// clocks a little apart between servers cannot reopen it.
	var claimed string
	if err := c.q.ClaimUpload.Get(&claimed, g.Key, time.UnixMilli(g.Expires).Add(time.Minute)); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return errTicketGone
		}
		return err
	}
	// A ticket whose file did not get stored, because the server was busy
	// or the connection broke, may be tried again while it lasts. The
	// attempt's allowance was counted when it was made, once.
	stored := false
	defer func() {
		if !stored {
			// If this fails the ticket stays used; the page asks for a
			// new one.
			_, _ = c.q.ReleaseUpload.Exec(g.Key)
		}
	}()

	release, err := acquire(ctx, c.uploads)
	if err != nil {
		return err
	}
	defer release()
	if err := store.Put(ctx, g.Key, g.ContentType, g.Size, &exactReader{r: br, left: g.Size}); err != nil {
		var short *shortBodyError
		if errors.As(err, &short) {
			return Invalid("%s", short.Error())
		}
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, os.ErrDeadlineExceeded) {
			return Errorf(http.StatusRequestTimeout, "The upload took too long.")
		}
		return fmt.Errorf("core: storing %s: %w", g.Key, err)
	}
	stored = true
	c.cache.Delete("videos:" + g.Submission)
	return nil
}

// ForgetUploadClaims deletes the claims of upload tickets that have
// expired.
func (c *Core) ForgetUploadClaims() error {
	_, err := c.q.DeleteExpiredUploadClaims.Exec(c.now())
	return err
}

// recordingGrace is how long after an attempt ends its exam page may still
// upload what it recorded before the end: the chunks it could not send
// while offline or while the server was busy. The attempt's allowance
// counts this time already (budgetGraceMinutes).
const recordingGrace = 10 * time.Minute

// recordable loads the caller's own attempt while it may take recordings:
// under way, or ended (submitted or terminated) less than recordingGrace
// ago.
func (c *Core) recordable(u *models.User, id string) (*models.Submission, *models.Schedule, error) {
	sub, s, err := c.writable(u, id)
	if err == nil || ErrCode(err) != http.StatusBadRequest {
		return sub, s, err
	}
	ended, es, lerr := c.ownSubmission(u, id)
	if lerr != nil {
		return nil, nil, lerr
	}
	if ended.Status != models.SubSubmitted && ended.Status != models.SubTerminated || ended.ExamSubmittedTime == nil {
		return nil, nil, err
	}
	// An attempt closed late, after its time was up, ended at its
	// deadline.
	endedAt := *ended.ExamSubmittedTime
	if ended.ExamStartedTime != nil {
		due := submissionEnd(ended, es)
		if es.ScheduleType == models.ScheduleFlexible {
			due = ended.ExamStartedTime.Add(time.Duration(es.Duration+ended.AdditionalTimeGiven) * time.Minute)
		}
		if due.Before(endedAt) {
			endedAt = due
		}
	}
	if c.now().Sub(endedAt) > recordingGrace {
		return nil, nil, err
	}
	return ended, es, nil
}

// acquire takes a transfer slot, waiting up to transferWait.
func acquire(ctx context.Context, slots chan struct{}) (func(), error) {
	t := time.NewTimer(transferWait)
	defer t.Stop()
	select {
	case slots <- struct{}{}:
		return func() { <-slots }, nil
	case <-t.C:
		return nil, Errorf(http.StatusServiceUnavailable, "The server is busy with other recordings. Try again shortly.")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// shortBodyError is a body that did not match its declared length.
type shortBodyError struct{ want int64 }

func (e *shortBodyError) Error() string {
	return fmt.Sprintf("The file was not the %d bytes it was declared as.", e.want)
}

// exactReader passes on exactly left bytes and fails if the body ends
// early or goes on longer.
type exactReader struct {
	r    io.Reader
	left int64
	want int64
}

func (e *exactReader) Read(p []byte) (int, error) {
	if e.want == 0 {
		e.want = e.left
	}
	if e.left == 0 {
		// One more byte would be one too many.
		var one [1]byte
		if n, _ := e.r.Read(one[:]); n > 0 {
			return 0, &shortBodyError{want: e.want}
		}
		return 0, io.EOF
	}
	if int64(len(p)) > e.left {
		p = p[:e.left]
	}
	n, err := e.r.Read(p)
	e.left -= int64(n)
	if errors.Is(err, io.EOF) {
		if e.left > 0 {
			return n, &shortBodyError{want: e.want}
		}
		return n, io.EOF
	}
	return n, err
}

// Recording file names: webcam chunks sit directly under the submission,
// screenshots under screenshots/. Anything else is not served.
var recordingNameRe = regexp.MustCompile(`^(?:\d{13}-[0-9a-f]{8}\.(?:webm|mp4)|screenshots/\d{13}-[0-9a-f]{8}\.jpg)$`)

// Recording is an open recording to stream to a proctor.
type Recording struct {
	*models.MediaObject
	// ContentType is the type served: from the file name, never from what
	// was stored.
	ContentType string
	release     func()
}

// Close closes the body and frees the transfer slot.
func (r *Recording) Close() error {
	err := r.Body.Close()
	r.release()
	return err
}

// OpenRecording opens a recording of a submission (name relative to it)
// for its proctor or staff, or the part byteRange asks for. The caller
// closes it.
func (c *Core) OpenRecording(ctx context.Context, u *models.User, submission, name, byteRange string) (rec *Recording, err error) {
	defer func() { c.accessed(err, "submission", "watch_recording", submission) }()
	if !recordingNameRe.MatchString(name) {
		return nil, NotFound("Recording")
	}
	if err := c.mayWatch(u, submission); err != nil {
		return nil, err
	}
	store, err := c.media()
	if err != nil {
		return nil, err
	}
	release, err := acquire(ctx, c.playbacks)
	if err != nil {
		return nil, err
	}
	obj, err := store.Get(ctx, submission+"/"+name, byteRange)
	if err != nil {
		release()
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, NotFound("Recording")
		case errors.Is(err, models.ErrBadRange):
			return nil, Errorf(http.StatusRequestedRangeNotSatisfiable, "Range not satisfiable")
		}
		return nil, err
	}
	ct := "video/webm"
	switch {
	case strings.HasSuffix(name, ".jpg"):
		ct = "image/jpeg"
	case strings.HasSuffix(name, ".mp4"):
		ct = "video/mp4"
	}
	return &Recording{MediaObject: obj, ContentType: ct, release: release}, nil
}

// watchGrantTTL is how long a proctor's right to watch a submission is
// remembered, so a player fetching chunk after chunk does not ask the
// database each time.
const watchGrantTTL = time.Minute

func (c *Core) mayWatch(u *models.User, submission string) error {
	if u == nil {
		return Forbidden("")
	}
	key := fmt.Sprintf("watch:%d:%s", u.ID, submission)
	if _, ok := c.cache.Get(key); ok {
		return nil
	}
	if _, err := c.watchable(u, submission); err != nil {
		return err
	}
	c.cache.Set(key, true, watchGrantTTL)
	return nil
}
