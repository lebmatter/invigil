package core_test

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/models"
)

// mp4 is the start of an MP4 file, as Safari records one: the size of the
// ftyp box, then "ftyp" and the brand.
var mp4 = []byte{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm', 0, 0, 2, 0}

// A browser that cannot record WebM (Safari before 18.4) sends MP4 chunks:
// they get .mp4 tickets, must be MP4, are listed with the WebM ones and
// play back as video/mp4.
func TestMP4Chunks(t *testing.T) {
	c := setup(t)
	dir := filepath.Join(t.TempDir(), "recordings")
	disk, err := media.NewDisk(dir, 0)
	noErr(t, err)
	defer disk.Close()
	c.SetMedia(disk)
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	u, id := recording(t, c, "safari@example.com")

	// A WebM chunk from before the candidate's browser changed, then an MP4.
	wk, err := c.VideoUploadURL(ctx, u, id, int64(len(webm)))
	noErr(t, err)
	noErr(t, c.ReceiveUpload(ctx, u, token(t, wk.URL), "video/webm", int64(len(webm)), bytes.NewReader(webm)))
	clock.Advance(6 * time.Second)

	mk, err := c.VideoUploadURLAs(ctx, u, id, int64(len(mp4)), core.VideoMP4)
	noErr(t, err)
	if !strings.HasSuffix(mk.Key, ".mp4") || mk.Headers["Content-Type"] != "video/mp4" {
		t.Fatalf("mp4 ticket %+v", mk)
	}
	// It must be sent as MP4, and be one.
	wantMsg(t, c.ReceiveUpload(ctx, u, token(t, mk.URL), "video/webm", int64(len(mp4)), bytes.NewReader(mp4)), 400, "video/mp4")
	fake := append([]byte{}, webm...)
	fake = append(fake, make([]byte, len(mp4)-len(webm))...)
	wantMsg(t, c.ReceiveUpload(ctx, u, token(t, mk.URL), "video/mp4", int64(len(fake)), bytes.NewReader(fake)), 400, "not a video/mp4")
	noErr(t, c.ReceiveUpload(ctx, u, token(t, mk.URL), "video/mp4; codecs=avc1", int64(len(mp4)), bytes.NewReader(mp4)))

	// A WebM ticket still takes only WebM.
	clock.Advance(6 * time.Second)
	wk2, err := c.VideoUploadURLAs(ctx, u, id, int64(len(mp4)), core.VideoWebM)
	noErr(t, err)
	wantMsg(t, c.ReceiveUpload(ctx, u, token(t, wk2.URL), "video/webm", int64(len(mp4)), bytes.NewReader(mp4)), 400, "not a video/webm")

	// No other format.
	clock.Advance(6 * time.Second)
	_, err = c.VideoUploadURLAs(ctx, u, id, 1000, "avi")
	wantMsg(t, err, 400, "video format")

	// Both chunks are listed, by name without the extension, oldest first
	// by name; each plays as its own type.
	videos, err := c.Videos(ctx, admin, id)
	noErr(t, err)
	if len(videos) != 2 {
		t.Fatalf("videos %v", videos)
	}
	for _, k := range []*core.UploadTicket{wk, mk} {
		name := strings.TrimPrefix(k.Key, id+"/")
		base := name[:strings.LastIndex(name, ".")]
		if videos[base] != core.RecordingURL(k.Key) {
			t.Fatalf("listing %v lacks %s", videos, k.Key)
		}
		r, err := c.OpenRecording(ctx, admin, id, name, "")
		noErr(t, err)
		b, _ := io.ReadAll(r.Body)
		r.Close()
		want, wantType := webm, "video/webm"
		if strings.HasSuffix(name, ".mp4") {
			want, wantType = mp4, "video/mp4"
		}
		if !bytes.Equal(b, want) || r.ContentType != wantType {
			t.Fatalf("%s: %v %q", name, b, r.ContentType)
		}
	}
	// Nothing else is served.
	_, err = c.OpenRecording(ctx, admin, id, "1700000000000-0123abcd.mov", "")
	wantCode(t, err, 404)
}
