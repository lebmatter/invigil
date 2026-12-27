package web

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/realtime"
	"github.com/lebmatter/invigil/models"
)

// subHandler is a handler for a call about one exam submission: it gets
// the signed-in user, the call's arguments and the submission id.
type subHandler func(c echo.Context, u *models.User, a args, id string) error

// onSubmission wraps a handler that needs an exam_submission argument. Who
// may do what with the submission is decided in core, per operation.
func (a *App) onSubmission(h subHandler) echo.HandlerFunc {
	return func(c echo.Context) error {
		in, err := readArgs(c)
		if err != nil {
			return err
		}
		id := in.str("exam_submission")
		if id == "" {
			return core.Invalid("Missing exam_submission")
		}
		u := auth.User(c)
		if err := a.requireSEB(c, u, id); err != nil {
			return err
		}
		return h(c, u, in, id)
	}
}

func (a *App) submissionRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.GET("/api/events", a.apiEvents, login)

	s := g.Group("/api/submission", login)
	post := func(name string, h subHandler) { s.POST("/"+name, a.onSubmission(h)) }

	post("start_exam", a.subStart)
	post("end_exam", a.subEnd)
	post("get_question", a.subQuestion)
	post("submit_question_response", a.subAnswer)
	post("exam_overview", a.subOverview)
	post("post_exam_message", a.subPostMessage)
	post("post_recording_quality", a.subRecordingQuality)
	post("exam_messages", a.subMessages)
	post("terminate_exam", a.subTerminate)
	post("get_video_upload_url", a.subVideoURL)
	post("get_screenshot_upload_url", a.subScreenshotURL)
	post("exam_video_list", a.subVideos)
	post("get_screenshot_list", a.subScreenshots)
	s.POST("/post_tracking_info", a.subTracking)

	// Recordings pass through here: Garage is never reachable from a
	// browser.
	g.PUT(core.UploadPath+":token", a.mediaUpload, login)
	g.GET(core.RecordingPath+":sub/*", a.mediaRecording, login)
}

// mediaUpload takes one webcam chunk or screenshot, sent with the token of
// an upload ticket, and streams it into the recordings bucket.
func (a *App) mediaUpload(c echo.Context) error {
	u := auth.User(c)
	token := c.Param("token")
	// An attempt taken in Safe Exam Browser uploads from it too.
	if sub, ok := a.co(c).UploadSubmission(token); ok {
		if err := a.requireSEB(c, u, sub); err != nil {
			return err
		}
	}
	r := c.Request()
	// A connection that stalls gives its upload slot back.
	ctx, cancel := a.transferDeadline(c)
	defer cancel()
	if err := a.co(c).ReceiveUpload(ctx, u, token, r.Header.Get("Content-Type"), r.ContentLength, r.Body); err != nil {
		return err
	}
	return c.NoContent(http.StatusNoContent)
}

// transferDeadline bounds one recording upload or playback: the
// connection's reads and writes, and the storage call behind them.
func (a *App) transferDeadline(c echo.Context) (context.Context, context.CancelFunc) {
	d := a.cfg.TransferTimeout
	if d <= 0 {
		d = time.Minute
	}
	rc := http.NewResponseController(c.Response())
	_ = rc.SetReadDeadline(time.Now().Add(d))
	// A little longer, so an upload cut off still gets its answer.
	_ = rc.SetWriteDeadline(time.Now().Add(d + 5*time.Second))
	ctx, cancel := context.WithTimeout(c.Request().Context(), d)
	return ctx, func() {
		cancel()
		// The server resets the read deadline for the connection's next
		// request but not the write one, which an event stream on the
		// same connection would inherit.
		_ = rc.SetWriteDeadline(time.Time{})
	}
}

// mediaRecording streams a recording, or the part a Range asks for, to
// the submission's proctor or staff.
func (a *App) mediaRecording(c echo.Context) error {
	r := c.Request()
	ctx, cancel := a.transferDeadline(c)
	defer cancel()
	rec, err := a.co(c).OpenRecording(ctx, auth.User(c), c.Param("sub"), c.Param("*"), r.Header.Get("Range"))
	if err != nil {
		return err
	}
	defer rec.Close()
	h := c.Response().Header()
	h.Set("Content-Type", rec.ContentType)
	h.Set("Content-Length", strconv.FormatInt(rec.Length, 10))
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Disposition", "inline")
	// A recording never changes, but who may see it can: keep it in this
	// browser only, briefly.
	h.Set("Cache-Control", "private, max-age=300")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	status := http.StatusOK
	if rec.ContentRange != "" {
		h.Set("Content-Range", rec.ContentRange)
		status = http.StatusPartialContent
	}
	if !rec.Modified.IsZero() {
		h.Set("Last-Modified", rec.Modified.UTC().Format(http.TimeFormat))
	}
	c.Response().WriteHeader(status)
	// A viewer who stops watching ends the copy; nothing to report.
	_, _ = io.Copy(c.Response(), rec.Body)
	return nil
}

func (a *App) subStart(c echo.Context, u *models.User, _ args, id string) error {
	end, err := a.co(c).StartExam(u, id)
	if err != nil {
		return err
	}
	// RFC 3339 with the offset, so the countdown is right in any time zone.
	return ok(c, map[string]any{"end_time": end.Format(time.RFC3339)})
}

func (a *App) subEnd(c echo.Context, u *models.User, _ args, id string) error {
	show, err := a.co(c).EndExam(u, id)
	if err != nil {
		return err
	}
	n := 0
	if show {
		n = 1
	}
	return ok(c, map[string]int{"show_result": n})
}

func (a *App) subQuestion(c echo.Context, u *models.User, in args, id string) error {
	n, err := in.int("qsno", 1)
	if err != nil {
		return err
	}
	q, err := a.co(c).PaperQuestion(u, id, n)
	if err != nil {
		return err
	}
	return ok(c, q)
}

func (a *App) subAnswer(c echo.Context, u *models.User, in args, id string) error {
	n, err := in.int("qs_no", 0)
	if err != nil {
		return err
	}
	name := in.str("qs_name")
	if name == "" {
		return core.Invalid("Missing qs_name")
	}
	res, err := a.co(c).SubmitAnswer(u, id, name, n, in.str("answer"), in.flag("markdflater"))
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) subOverview(c echo.Context, u *models.User, _ args, id string) error {
	o, err := a.co(c).ExamOverview(u, id)
	if err != nil {
		return err
	}
	return ok(c, o)
}

func (a *App) subPostMessage(c echo.Context, u *models.User, in args, id string) error {
	err := a.co(c).PostMessage(u, id, in.str("message"), in.str("type_of_message"), in.str("warning_type"))
	if err != nil {
		return err
	}
	return ok(c, map[string]int{"status": 1})
}

// subRecordingQuality takes the exam page's word that the webcam recording
// changed level: level, from (-1: started there) and reasons.
func (a *App) subRecordingQuality(c echo.Context, u *models.User, in args, id string) error {
	level, err := in.int("level", -1)
	if err != nil {
		return err
	}
	from, err := in.int("from", -1)
	if err != nil {
		return err
	}
	if err := a.co(c).PostRecordingQuality(u, id, level, from, in.list("reasons")); err != nil {
		return err
	}
	return ok(c, map[string]int{"status": 1})
}

func (a *App) subMessages(c echo.Context, u *models.User, _ args, id string) error {
	msgs, err := a.co(c).Messages(u, id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"messages": msgs})
}

func (a *App) subTerminate(c echo.Context, u *models.User, _ args, id string) error {
	if err := a.co(c).TerminateExam(u, id); err != nil {
		return err
	}
	return ok(c, map[string]string{"status": models.SubTerminated})
}

func (a *App) subVideoURL(c echo.Context, u *models.User, in args, id string) error {
	return a.uploadTicket(c, u, in, id, "chunk_size", false)
}

func (a *App) subScreenshotURL(c echo.Context, u *models.User, in args, id string) error {
	return a.uploadTicket(c, u, in, id, "file_size", true)
}

func (a *App) uploadTicket(c echo.Context, u *models.User, in args, id, sizeArg string, screenshot bool) error {
	if !in.has(sizeArg) {
		return core.Invalid("%s is required.", sizeArg)
	}
	size, err := in.int(sizeArg, 0)
	if err != nil {
		return err
	}
	ctx := c.Request().Context()
	var tk *core.UploadTicket
	if screenshot {
		tk, err = a.co(c).ScreenshotUploadURL(ctx, u, id, int64(size))
	} else {
		// A page from before formats were sent records WebM.
		format := in.str("format")
		if format == "" {
			format = core.VideoWebM
		}
		tk, err = a.co(c).VideoUploadURLAs(ctx, u, id, int64(size), format)
	}
	if err != nil {
		return err
	}
	return ok(c, tk)
}

func (a *App) subVideos(c echo.Context, u *models.User, _ args, id string) error {
	vids, err := a.co(c).Videos(c.Request().Context(), u, id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"videos": vids})
}

func (a *App) subScreenshots(c echo.Context, u *models.User, _ args, id string) error {
	shots, err := a.co(c).Screenshots(c.Request().Context(), u, id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"screenshots": shots})
}

// subTracking takes one batch of proctoring measurements. The page sends
// them as a single "info" argument holding an object or its JSON text.
func (a *App) subTracking(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	var info core.TrackingInfo
	if err := in.decode("info", &info); err != nil {
		return err
	}
	if info.ExamSubmission == "" {
		return core.Invalid("Missing exam_submission")
	}
	if err := a.requireSEB(c, auth.User(c), info.ExamSubmission); err != nil {
		return err
	}
	if err := a.co(c).PostTracking(auth.User(c), info); err != nil {
		return err
	}
	return ok(c, map[string]string{"status": "success"})
}

// How often an idle stream is pinged, and how long one stream may live. A
// stream is authenticated once, when it opens; capping its life makes the
// browser reconnect and be checked again.
const (
	defaultEventPing = 25 * time.Second
	maxStreamAge     = 30 * time.Minute
)

// apiEvents is the signed-in user's event stream (Server-Sent Events).
func (a *App) apiEvents(c echo.Context) error {
	if a.cfg.Hub == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Realtime updates are not available")
	}
	sub := a.cfg.Hub.Subscribe(realtime.UserTopic(auth.User(c).ID), realtime.MaxPerUser)
	if sub == nil {
		return core.TooMany()
	}
	defer a.cfg.Hub.Unsubscribe(sub)
	return a.stream(c, sub)
}

// stream writes a subscription's events to the response until the client
// goes away, the hub closes or the stream reaches its maximum age.
func (a *App) stream(c echo.Context, sub *realtime.Sub) error {
	w := c.Response()
	h := w.Header()
	h.Set(echo.HeaderContentType, "text/event-stream")
	h.Set(echo.HeaderCacheControl, "no-cache, no-store")
	// Tell reverse proxies (nginx) not to buffer the stream.
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if _, err := fmt.Fprint(w, "retry: 3000\n: connected\n\n"); err != nil {
		return nil
	}
	w.Flush()

	every := a.cfg.EventPing
	if every <= 0 {
		every = defaultEventPing
	}
	ping := time.NewTicker(every)
	defer ping.Stop()
	expire := time.NewTimer(maxStreamAge)
	defer expire.Stop()

	for {
		select {
		case <-c.Request().Context().Done():
			return nil
		case <-expire.C:
			return nil
		case msg, open := <-sub.C:
			if !open {
				return nil
			}
			// The payload is compact JSON: one line, safe as a data field.
			if _, err := fmt.Fprintf(w, "data: %s\n\n", msg); err != nil {
				return nil
			}
			w.Flush()
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return nil
			}
			w.Flush()
		}
	}
}
