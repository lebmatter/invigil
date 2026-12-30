package core

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// MediaStore holds proctoring recordings: a directory on this server, or a
// Garage, S3 or R2 bucket (internal/media). Browsers upload to and play
// from the application, which streams to and from the store.
type MediaStore interface {
	Put(ctx context.Context, key, contentType string, size int64, body io.Reader) error
	// Get opens an object, or the part byteRange asks for. A missing
	// object is fs.ErrNotExist; a range it cannot satisfy is
	// models.ErrBadRange.
	Get(ctx context.Context, key, byteRange string) (*models.MediaObject, error)
	List(ctx context.Context, prefix string) ([]models.StoredObject, error)
	DeletePrefix(ctx context.Context, prefix string) (int, error)
}

// Limits for proctoring uploads.
const (
	MaxVideoChunkBytes = 10 << 20
	MaxScreenshotBytes = 2 << 20

	uploadURLTTL       = time.Minute
	videoMintEvery     = 5 * time.Second
	screenshotMintEach = 2 * time.Second
)

// An attempt's recording budget: what one attempt may upload in all,
// counted as each upload ticket is made. The exam page records webcam
// video at 100 kbps (about 0.7 MiB a minute; pages before that sent 150
// kbps, 1.1 MiB) and a screenshot every 30 to 120 seconds; the budget
// allows about three times the older rate. Without it, a
// tampered page could ask for a 10 MiB upload every 5 seconds, 120 MiB a
// minute, until the bucket's size limit stopped every exam at once.
const (
	VideoBudgetPerMinute      = 3 << 20
	ScreenshotBudgetPerMinute = 1 << 20
	// budgetBaseBytes covers the first minute or two, whatever the exam's
	// length.
	budgetBaseBytes = 16 << 20
	// budgetGraceMinutes covers uploads that finish after the end, and
	// clock drift.
	budgetGraceMinutes = 10
)

// Expected recording rates, for capacity estimates: what the exam page
// actually sends, not the budget.
const (
	videoBytesPerMinute      = 100_000 / 8 * 60
	screenshotBytesPerMinute = 200 << 10
)

// recordingBudget is how many bytes an attempt may upload in all.
func recordingBudget(exam *models.Exam, minutes int) int64 {
	m := int64(minutes + budgetGraceMinutes)
	var b int64 = budgetBaseBytes
	if exam.EnableVideoProctoring {
		b += m * VideoBudgetPerMinute
	}
	if exam.EnableScreenRecording {
		b += m * ScreenshotBudgetPerMinute
	}
	return b
}

// UploadTicket tells the exam page where and how to upload one file: a
// single-use URL of this application, good for uploadURLTTL.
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

// CheckStorage makes one real call to the recordings store, to find out
// whether it is reachable with the configured keys. Admins only.
func (c *Core) CheckStorage(ctx context.Context, u *models.User) error {
	if u == nil || !u.HasRole(models.RoleAdmin) {
		return Forbidden("")
	}
	if c.mediaStore() == nil {
		return Invalid("Recording storage is off")
	}
	if p, ok := c.mediaStore().(interface{ Ping(context.Context) error }); ok {
		return p.Ping(ctx)
	}
	_, err := c.mediaStore().List(ctx, "invigil-connectivity-check/")
	return err
}

// HasMedia reports whether recordings are stored anywhere.
func (c *Core) HasMedia() bool { return c.mediaStore() != nil }

// mintUpload makes a single-use upload ticket for a proctoring file.
//
// Everything is decided here, from the database: the submission must be the
// caller's own and under way (or just ended, recordingGrace), and the exam must record this kind of media.
// The object key is generated here, so a candidate can neither choose it,
// guess the next one, nor overwrite an earlier file. Size and content type
// are part of the signed ticket.
func (c *Core) mintUpload(ctx context.Context, u *models.User, id string, size int64, screenshot bool, format string) (*UploadTicket, error) {
	sub, sched, err := c.recordable(u, id)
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
	vf, ok := videoFormats[format]
	if !screenshot && !ok {
		return nil, Invalid("Unknown video format %q.", format)
	}
	ext, contentType, dir := vf.ext, vf.contentType, ""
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
	// Without a store there is nowhere to put the file.
	store, err := c.media()
	if err != nil {
		return nil, err
	}
	if !c.limit.Allow("mint:"+dir+sub.ID, 1, every) {
		return nil, Errorf(http.StatusTooManyRequests, "Upload URL requested too frequently.")
	}
	if err := c.roomFor(store, size); err != nil {
		return nil, err
	}
	// Count the upload against the attempt's budget before signing. The
	// size is signed into the URL, so what is counted is the most that
	// can arrive.
	budget := recordingBudget(exam, sched.Duration+sub.AdditionalTimeGiven)
	var used int64
	if err := c.q.ReserveMediaBytes.Get(&used, sub.ID, size, budget); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, Errorf(http.StatusTooManyRequests, "This attempt has used its recording upload allowance.")
		}
		return nil, err
	}

	suffix := make([]byte, 4)
	if _, err := rand.Read(suffix); err != nil {
		return nil, err
	}
	key := fmt.Sprintf("%s/%s%d-%s%s", sub.ID, dir, c.now().UnixMilli(), hex.EncodeToString(suffix), ext)
	token, err := c.signGrant(&uploadGrant{
		UserID: u.ID, Submission: sub.ID, Key: key, ContentType: contentType, Size: size, Screenshot: screenshot,
		Expires: c.now().Add(uploadURLTTL).UnixMilli(),
	})
	if err != nil {
		return nil, err
	}
	return &UploadTicket{
		URL: UploadPath + token, Method: http.MethodPut, Key: key, Headers: map[string]string{"Content-Type": contentType},
		ExpectedSize: size, MaxBytes: max, ExpiresIn: int(uploadURLTTL.Seconds()),
	}, nil
}

// VideoUploadURL signs an upload for one WebM webcam recording chunk.
func (c *Core) VideoUploadURL(ctx context.Context, u *models.User, id string, size int64) (*UploadTicket, error) {
	return c.mintUpload(ctx, u, id, size, false, VideoWebM)
}

// VideoUploadURLAs signs an upload for one webcam recording chunk in a
// format of videoFormats: "webm", or "mp4" from a browser that cannot
// record WebM (Safari before 18.4).
func (c *Core) VideoUploadURLAs(ctx context.Context, u *models.User, id string, size int64, format string) (*UploadTicket, error) {
	return c.mintUpload(ctx, u, id, size, false, format)
}

// ScreenshotUploadURL signs an upload for one screenshot.
func (c *Core) ScreenshotUploadURL(ctx context.Context, u *models.User, id string, size int64) (*UploadTicket, error) {
	return c.mintUpload(ctx, u, id, size, true, "")
}

// The formats a webcam chunk may come in. Browsers record WebM, except
// Safari before 18.4, which records only MP4 (H.264).
const (
	VideoWebM = "webm"
	VideoMP4  = "mp4"
)

type videoFormat struct{ ext, contentType string }

var videoFormats = map[string]videoFormat{
	VideoWebM: {".webm", "video/webm"},
	VideoMP4:  {".mp4", "video/mp4"},
}

// isVideoChunk reports whether a stored name is a webcam chunk, of any
// format, and returns it without its extension.
func isVideoChunk(name string) (string, bool) {
	for _, f := range videoFormats {
		if strings.HasSuffix(name, f.ext) {
			return strings.TrimSuffix(name, f.ext), true
		}
	}
	return "", false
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

// Videos returns the playback URLs of all of a submission's webcam
// chunks, keyed by "<unix ms>-<suffix>", which the player sorts on. It is
// empty when the exam records no video or no bucket is configured. The
// live board uses VideosBatch.
func (c *Core) Videos(ctx context.Context, u *models.User, id string) (map[string]string, error) {
	sub, err := c.watchable(u, id)
	if err != nil {
		return nil, err
	}
	exam, err := c.getExam(sub.ExamID)
	if err != nil {
		return nil, err
	}
	store := c.mediaStore()
	if !exam.EnableVideoProctoring || store == nil {
		return map[string]string{}, nil
	}
	return listVideos(ctx, store, sub.ID, -1)
}

// Screenshot is one captured screen image of a submission.
type Screenshot struct {
	Key      string `json:"key"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	URL      string `json:"url"`
}

// Screenshots returns a submission's screenshots, oldest first, with the
// URLs they are served from.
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
		out = append(out, Screenshot{Key: o.Key, Filename: path.Base(o.Key), Size: o.Size, URL: RecordingURL(o.Key)})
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

// StorageReport is Admin > Settings > Storage: what recordings take and
// the room left, and what the coming week's proctored exams may record.
type StorageReport struct {
	// Provider is where recordings are kept: "filesystem", "garage", "s3"
	// or "r2"; empty when nowhere.
	Provider string `json:"provider"`
	// Usage is nil when the store could not say; UsageError then says why.
	Usage      *models.StorageUsage `json:"usage"`
	UsageError string               `json:"usage_error,omitempty"`
	// Upcoming is the next week's estimate.
	Upcoming RecordingEstimate `json:"upcoming"`
	// RetentionDays is how long recordings are kept.
	RetentionDays int `json:"retention_days"`
	// Warnings are reasons to act before the exams run.
	Warnings []string `json:"warnings"`
}

// RecordingEstimate is what scheduled attempts are expected to record.
type RecordingEstimate struct {
	Days      int   `json:"days"`
	Schedules int   `json:"schedules"`
	Attempts  int   `json:"attempts"`
	Bytes     int64 `json:"bytes"`
}

// usageReporter is a store that can report its own usage: media.Disk, and
// media.Bucket for Garage with its admin API.
type usageReporter interface {
	Usage(ctx context.Context) (*models.StorageUsage, error)
}

// estimateDays is how far ahead the capacity estimate looks.
const estimateDays = 7

// StorageReport reports the recordings cluster's usage and whether the
// coming week's exams fit. Admins only.
func (c *Core) StorageReport(ctx context.Context, u *models.User) (*StorageReport, error) {
	if u == nil || !u.HasRole(models.RoleAdmin) {
		return nil, Forbidden("")
	}
	settings, err := c.GetSettings()
	if err != nil {
		return nil, err
	}
	rep := &StorageReport{RetentionDays: settings.RetentionDays(), Warnings: []string{}}
	est, err := c.estimateRecordings(estimateDays)
	if err != nil {
		return nil, err
	}
	rep.Upcoming = *est

	store := c.mediaStore()
	if store == nil {
		rep.UsageError = "Recording storage is off."
		if est.Attempts > 0 {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s in the next %d days record video or screens, but recording storage is off.", plural(est.Attempts, "attempt"), est.Days))
		}
		return rep, nil
	}
	rep.Provider = storeProvider(store)
	var usage *models.StorageUsage
	if ur, ok := reportsOwnUsage(store); ok {
		if usage, err = ur.Usage(ctx); err != nil {
			// The cause (which may name the admin endpoint) is for the log.
			rep.UsageError = "The recordings directory could not be measured."
			if rep.Provider == "garage" {
				rep.UsageError = "Garage's admin API did not answer. Check storage.admin_endpoint and storage.admin_token."
			}
			return rep, fmt.Errorf("%w: %v", errUsage, err)
		}
	} else if usage, err = c.storedUsage(store); err != nil {
		return nil, err
	}
	rep.Usage = usage
	rep.Warnings = append(rep.Warnings, capacityWarnings(usage, est)...)
	return rep, nil
}

// errUsage marks a report whose usage part failed; the rest is still good.
var errUsage = errors.New("core: storage usage")

// IsUsageError reports whether StorageReport's error only concerns the
// usage part, so the report can still be shown.
func IsUsageError(err error) bool { return errors.Is(err, errUsage) }

func (c *Core) estimateRecordings(days int) (*RecordingEstimate, error) {
	var row struct {
		VideoMinutes  int64 `db:"video_minutes"`
		ScreenMinutes int64 `db:"screen_minutes"`
		Schedules     int   `db:"schedules"`
		Attempts      int   `db:"attempts"`
	}
	if err := c.q.UpcomingRecordingMinutes.Get(&row, c.now().AddDate(0, 0, days), c.now()); err != nil {
		return nil, err
	}
	return &RecordingEstimate{
		Days: days, Schedules: row.Schedules, Attempts: row.Attempts,
		Bytes: row.VideoMinutes*videoBytesPerMinute + row.ScreenMinutes*screenshotBytesPerMinute,
	}, nil
}

// Thresholds for capacity warnings.
const (
	warnFullFraction = 0.8
	// warnHeadroom asks for this much more room than the estimate, as the
	// estimate is an average.
	warnHeadroom = 1.5
)

func capacityWarnings(u *models.StorageUsage, est *RecordingEstimate) []string {
	var out []string
	if u.Health != "" && u.Health != "healthy" {
		out = append(out, fmt.Sprintf("The Garage cluster is %s: %d of %d storage nodes are up.", u.Health, u.StorageNodesUp, u.StorageNodes))
	}
	for _, n := range u.Nodes {
		if n.Total > 0 && float64(n.Total-n.Available) >= warnFullFraction*float64(n.Total) {
			if n.ID == "local" {
				out = append(out, fmt.Sprintf("The recordings disk is %d%% full.", 100*(n.Total-n.Available)/n.Total))
			} else {
				out = append(out, fmt.Sprintf("Node %s's data disk is %d%% full.", n.ID, 100*(n.Total-n.Available)/n.Total))
			}
		}
	}
	if u.QuotaBytes != nil && *u.QuotaBytes > 0 && float64(u.BucketBytes) >= warnFullFraction*float64(*u.QuotaBytes) {
		out = append(out, fmt.Sprintf("Recordings are at %d%% of their size limit.", 100*u.BucketBytes / *u.QuotaBytes))
	}
	need := int64(float64(est.Bytes) * warnHeadroom)
	if est.Bytes > 0 && u.FreeBytes >= 0 && need > u.FreeBytes {
		out = append(out, fmt.Sprintf("The next %d days' exams may record about %s, more than the %s free on the fullest disk.", est.Days, humanBytes(est.Bytes), humanBytes(u.FreeBytes)))
	}
	if est.Bytes > 0 && u.QuotaBytes != nil && *u.QuotaBytes > 0 && need > *u.QuotaBytes-u.BucketBytes {
		out = append(out, fmt.Sprintf("The next %d days' exams may record about %s, more than the %s left under the size limit.", est.Days, humanBytes(est.Bytes), humanBytes(max(*u.QuotaBytes-u.BucketBytes, 0))))
	}
	return out
}

// humanBytes writes a size in binary units: 1.5 GiB.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit && exp < 4; m /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp])
}

// PurgeRecordings deletes the recordings of up to limit attempts that
// ended longer ago than the retention setting, oldest first, and returns
// how many attempts it cleared. Without a bucket it does nothing, so
// nothing is marked as deleted that was not.
func (c *Core) PurgeRecordings(ctx context.Context, limit int) (int, error) {
	if err := c.ForgetUploadClaims(); err != nil {
		return 0, err
	}
	if c.mediaStore() == nil {
		return 0, nil
	}
	// First the recordings of deleted attempts that could not be deleted
	// with them.
	if _, err := c.drainRecordingDeletions(ctx, nil); err != nil {
		return 0, fmt.Errorf("core: deleting recordings of deleted attempts: %w", err)
	}
	settings, err := c.GetSettings()
	if err != nil {
		return 0, err
	}
	cutoff := c.now().AddDate(0, 0, -settings.RetentionDays())
	var ids []string
	if err := c.q.ListRecordingsDue.Select(&ids, cutoff, limit); err != nil {
		return 0, err
	}
	done := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if err := c.deleteRecordings(ctx, id); err != nil {
			return done, fmt.Errorf("core: deleting recordings of %s: %w", id, err)
		}
		if _, err := c.q.MarkRecordingsPurged.Exec(id); err != nil {
			return done, err
		}
		c.forgetStored()
		done++
	}
	return done, nil
}
