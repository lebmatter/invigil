package web

import (
	"fmt"
	"net/http"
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
	post("exam_messages", a.subMessages)
	post("terminate_exam", a.subTerminate)
	post("get_video_upload_url", a.subVideoURL)
	post("get_screenshot_upload_url", a.subScreenshotURL)
	post("exam_video_list", a.subVideos)
	post("get_screenshot_list", a.subScreenshots)
	s.POST("/post_tracking_info", a.subTracking)
}

func (a *App) subStart(c echo.Context, u *models.User, _ args, id string) error {
	end, err := a.core.StartExam(u, id)
	if err != nil {
		return err
	}
	// RFC 3339 with the offset, so the countdown is right in any time zone.
	return ok(c, map[string]any{"end_time": end.Format(time.RFC3339)})
}

func (a *App) subEnd(c echo.Context, u *models.User, _ args, id string) error {
	show, err := a.core.EndExam(u, id)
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
	q, err := a.core.PaperQuestion(u, id, n)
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
	res, err := a.core.SubmitAnswer(u, id, name, n, in.str("answer"), in.flag("markdflater"))
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) subOverview(c echo.Context, u *models.User, _ args, id string) error {
	o, err := a.core.ExamOverview(u, id)
	if err != nil {
		return err
	}
	return ok(c, o)
}

func (a *App) subPostMessage(c echo.Context, u *models.User, in args, id string) error {
	err := a.core.PostMessage(u, id, in.str("message"), in.str("type_of_message"), in.str("warning_type"))
	if err != nil {
		return err
	}
	return ok(c, map[string]int{"status": 1})
}

func (a *App) subMessages(c echo.Context, u *models.User, _ args, id string) error {
	msgs, err := a.core.Messages(u, id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"messages": msgs})
}

func (a *App) subTerminate(c echo.Context, u *models.User, _ args, id string) error {
	if err := a.core.TerminateExam(u, id); err != nil {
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
		tk, err = a.core.ScreenshotUploadURL(ctx, u, id, int64(size))
	} else {
		tk, err = a.core.VideoUploadURL(ctx, u, id, int64(size))
	}
	if err != nil {
		return err
	}
	return ok(c, tk)
}

func (a *App) subVideos(c echo.Context, u *models.User, _ args, id string) error {
	vids, err := a.core.Videos(c.Request().Context(), u, id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"videos": vids})
}

func (a *App) subScreenshots(c echo.Context, u *models.User, _ args, id string) error {
	shots, err := a.core.Screenshots(c.Request().Context(), u, id)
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
	if err := a.core.PostTracking(auth.User(c), info); err != nil {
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
