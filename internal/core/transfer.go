package core

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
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

// How many recordings may stream through the application at once. A
// request beyond that waits up to transferWait for a slot, then gets a 503;
// the exam page drops that chunk and carries on.
const (
	maxUploads   = 128
	maxPlaybacks = 64
	transferWait = 5 * time.Second
)

// uploadGrant is what an upload ticket allows: one file, of this size and
// type, under this key, from this user, once.
type uploadGrant struct {
	userID      int64
	submission  string
	key         string
	contentType string
	size        int64
	screenshot  bool
}

func uploadGrantKey(token string) string { return "upload:" + token }

func randomToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

var tokenRe = regexp.MustCompile(`^[0-9a-f]{64}$`)

// UploadSubmission returns the submission an upload token is for, without
// using it up, so the caller can apply the submission's checks (Safe Exam
// Browser) first.
func (c *Core) UploadSubmission(token string) (string, bool) {
	if !tokenRe.MatchString(token) {
		return "", false
	}
	v, ok := c.cache.Get(uploadGrantKey(token))
	if !ok {
		return "", false
	}
	return v.(*uploadGrant).submission, true
}

// File signatures: what a recording must start with.
var (
	webmMagic = []byte{0x1A, 0x45, 0xDF, 0xA3}
	jpegMagic = []byte{0xFF, 0xD8, 0xFF}
)

// ReceiveUpload takes one file the exam page sends with an upload ticket's
// token and streams it into the bucket. The token is used up whatever
// happens. The file must be the size, type and kind of file the ticket
// was made for, from the same user, while the attempt is still under way.
func (c *Core) ReceiveUpload(ctx context.Context, u *models.User, token, contentType string, length int64, body io.Reader) error {
	if !tokenRe.MatchString(token) {
		return NotFound("Upload link")
	}
	key := uploadGrantKey(token)
	v, ok := c.cache.Get(key)
	if !ok {
		return Errorf(http.StatusGone, "This upload link has expired or was used already.")
	}
	c.cache.Delete(key)
	g := v.(*uploadGrant)
	if u == nil || g.userID != u.ID {
		return Forbidden("This upload link is someone else's.")
	}
	// The attempt may have ended since the ticket was made.
	if _, _, err := c.writable(u, g.submission); err != nil {
		if ErrCode(err) == http.StatusBadRequest {
			return Forbidden("%s", err.Error())
		}
		return err
	}
	if mt, _, _ := strings.Cut(contentType, ";"); strings.TrimSpace(strings.ToLower(mt)) != g.contentType {
		return Invalid("The file must be %s.", g.contentType)
	}
	if length != g.size {
		return Invalid("The file must be exactly %d bytes.", g.size)
	}
	store, err := c.media()
	if err != nil {
		return err
	}

	// Look at the first bytes: a webcam chunk is WebM, a screenshot JPEG.
	br := bufio.NewReaderSize(body, 512)
	magic := webmMagic
	if g.screenshot {
		magic = jpegMagic
	}
	head, err := br.Peek(len(magic))
	if err != nil || !bytes.Equal(head, magic) {
		return Invalid("The file is not a %s.", g.contentType)
	}

	release, err := acquire(ctx, c.uploads)
	if err != nil {
		return err
	}
	defer release()
	if err := store.Put(ctx, g.key, g.contentType, g.size, &exactReader{r: br, left: g.size}); err != nil {
		var short *shortBodyError
		if errors.As(err, &short) {
			return Invalid("%s", short.Error())
		}
		return fmt.Errorf("core: storing %s: %w", g.key, err)
	}
	c.cache.Delete("videos:" + g.submission)
	return nil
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
var recordingNameRe = regexp.MustCompile(`^(?:\d{13}-[0-9a-f]{8}\.webm|screenshots/\d{13}-[0-9a-f]{8}\.jpg)$`)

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
func (c *Core) OpenRecording(ctx context.Context, u *models.User, submission, name, byteRange string) (*Recording, error) {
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
	if strings.HasSuffix(name, ".jpg") {
		ct = "image/jpeg"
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
