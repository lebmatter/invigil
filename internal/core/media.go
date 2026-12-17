package core

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// MediaStore is the bucket that holds proctoring recordings. The browser
// uploads to it and plays from it directly, through URLs signed here; the
// application never handles the bytes.
type MediaStore interface {
	PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, error)
	PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error)
	List(ctx context.Context, prefix string) ([]models.StoredObject, error)
	DeletePrefix(ctx context.Context, prefix string) (int, error)
}

// Limits for proctoring uploads.
const (
	MaxVideoChunkBytes = 10 << 20
	MaxScreenshotBytes = 2 << 20

	uploadURLTTL       = time.Minute
	playbackURLTTL     = 15 * time.Minute
	videoMintEvery     = 5 * time.Second
	screenshotMintEach = 2 * time.Second
)

// UploadTicket tells the exam page where and how to upload one file.
type UploadTicket struct {
	URL          string            `json:"url"`
	Method       string            `json:"method"`
	Key          string            `json:"key"`
	Headers      map[string]string `json:"headers"`
	ExpectedSize int64             `json:"expected_size"`
	MaxBytes     int64             `json:"max_bytes"`
	ExpiresIn    int               `json:"expires_in"`
}

func (c *Core) media() (MediaStore, error) {
	if c.mediaStore() == nil {
		return nil, Errorf(http.StatusServiceUnavailable, "Recording storage is not configured")
	}
	return c.mediaStore(), nil
}

// CheckStorage makes one real call to the recordings bucket, to find out
// whether it is reachable with the configured keys. Admins only.
func (c *Core) CheckStorage(ctx context.Context, u *models.User) error {
	if u == nil || !u.HasRole(models.RoleAdmin) {
		return Forbidden("")
	}
	if c.mediaStore() == nil {
		return Invalid("No recordings bucket is configured")
	}
	if p, ok := c.mediaStore().(interface{ Ping(context.Context) error }); ok {
		return p.Ping(ctx)
	}
	_, err := c.mediaStore().List(ctx, "invigil-connectivity-check/")
	return err
}

// HasMedia reports whether a recordings bucket is configured.
func (c *Core) HasMedia() bool { return c.mediaStore() != nil }

// mintUpload signs a single-use upload URL for a proctoring file.
//
// Everything is decided here, from the database: the submission must be the
// caller's own and under way, and the exam must record this kind of media.
// The object key is generated here, so a candidate can neither choose it,
// guess the next one, nor overwrite an earlier file. Size and content type
// are part of the signature.
func (c *Core) mintUpload(ctx context.Context, u *models.User, id string, size int64, screenshot bool) (*UploadTicket, error) {
	sub, _, err := c.writable(u, id)
	if err != nil {
		// Media endpoints answer 403 for any exam that is not active.
		if ErrCode(err) == http.StatusBadRequest {
			return nil, Forbidden("%s", err.Error())
		}
		return nil, err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, err
	}

	what, enabled, max, every := "Video proctoring", exam.EnableVideoProctoring, int64(MaxVideoChunkBytes), videoMintEvery
	ext, contentType, dir := ".webm", "video/webm", ""
	if screenshot {
		what, enabled, max, every = "Screen recording", exam.EnableScreenRecording, int64(MaxScreenshotBytes), screenshotMintEach
		ext, contentType, dir = ".jpg", "image/jpeg", "screenshots/"
	}
	if !enabled {
		return nil, Forbidden("%s is not enabled for this exam.", what)
	}
	if size < 1 || size > max {
		return nil, Invalid("File size must be between 1 and %d bytes.", max)
	}
	store, err := c.media()
	if err != nil {
		return nil, err
	}
	if !c.limit.Allow("mint:"+dir+sub.ID, 1, every) {
		return nil, Errorf(http.StatusTooManyRequests, "Upload URL requested too frequently.")
	}

	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s/%s%d-%s%s", sub.ID, dir, c.now().UnixMilli(), hex.EncodeToString(suffix), ext)
	url, err := store.PresignPut(ctx, key, contentType, size, uploadURLTTL)
	if err != nil {
		return nil, fmt.Errorf("core: signing upload for %s: %w", sub.ID, err)
	}
	return &UploadTicket{
		URL: url, Method: http.MethodPut, Key: key, Headers: map[string]string{"Content-Type": contentType},
		ExpectedSize: size, MaxBytes: max, ExpiresIn: int(uploadURLTTL.Seconds()),
	}, nil
}

// VideoUploadURL signs an upload for one webcam recording chunk.
func (c *Core) VideoUploadURL(ctx context.Context, u *models.User, id string, size int64) (*UploadTicket, error) {
	return c.mintUpload(ctx, u, id, size, false)
}

// ScreenshotUploadURL signs an upload for one screenshot.
func (c *Core) ScreenshotUploadURL(ctx context.Context, u *models.User, id string, size int64) (*UploadTicket, error) {
	return c.mintUpload(ctx, u, id, size, true)
}

// watchable loads a submission for someone allowed to see its recordings:
// its proctor or staff. Candidates do not get their own recordings back.
func (c *Core) watchable(u *models.User, id string) (*models.Submission, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	if rel := c.relation(u, sub); rel != asProctor && rel != asStaff {
		return nil, Forbidden("No permission to access this exam submission.")
	}
	return sub, nil
}

// Videos returns signed playback URLs for a submission's webcam chunks,
// keyed by "<unix ms>-<suffix>", which the player sorts on. It is empty
// when the exam records no video or no bucket is configured.
func (c *Core) Videos(ctx context.Context, u *models.User, id string) (map[string]string, error) {
	sub, err := c.watchable(u, id)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, err
	}
	if !exam.EnableVideoProctoring || c.mediaStore() == nil {
		return out, nil
	}
	// The proctor page polls this for every tile; reuse the signed URLs
	// for a few seconds instead of re-listing the bucket each time.
	cacheKey := "videos:" + sub.ID
	if v, ok := c.cache.Get(cacheKey); ok {
		return v.(map[string]string), nil
	}
	objs, err := c.mediaStore().List(ctx, sub.ID+"/")
	if err != nil {
		return nil, err
	}
	for _, o := range objs {
		// Chunks sit directly under the submission; screenshots are deeper.
		name := strings.TrimPrefix(o.Key, sub.ID+"/")
		if strings.Contains(name, "/") || path.Ext(name) != ".webm" {
			continue
		}
		url, err := c.mediaStore().PresignGet(ctx, o.Key, playbackURLTTL)
		if err != nil {
			return nil, err
		}
		out[strings.TrimSuffix(name, ".webm")] = url
	}
	c.cache.Set(cacheKey, out, 15*time.Second)
	return out, nil
}

// Screenshot is one captured screen image of a submission.
type Screenshot struct {
	Key      string `json:"key"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
}

// Screenshots returns a submission's screenshots, oldest first, with
// signed URLs.
func (c *Core) Screenshots(ctx context.Context, u *models.User, id string) ([]Screenshot, error) {
	sub, err := c.watchable(u, id)
	if err != nil {
		return nil, err
	}
	out := []Screenshot{}
	if c.mediaStore() == nil {
		return out, nil
	}
	objs, err := c.mediaStore().List(ctx, sub.ID+"/screenshots/")
	if err != nil {
		return nil, err
	}
	for _, o := range objs {
		url, err := c.mediaStore().PresignGet(ctx, o.Key, playbackURLTTL)
		if err != nil {
			return nil, err
		}
		out = append(out, Screenshot{Key: o.Key, Filename: path.Base(o.Key), Size: o.Size, URL: url})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// deleteRecordings removes everything recorded for a submission.
func (c *Core) deleteRecordings(ctx context.Context, submission string) error {
	if c.mediaStore() == nil || submission == "" {
		return nil
	}
	_, err := c.mediaStore().DeletePrefix(ctx, submission+"/")
	c.cache.Delete("videos:" + submission)
	return err
}
