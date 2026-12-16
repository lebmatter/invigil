package web

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// pageAlert is a full-page notice with links onward, shown in place of an
// exam when there is none to take.
type pageAlert struct {
	Title   string
	Text    string
	Actions []alertAction
}

type alertAction struct {
	Label, Icon, Href string
	Primary           bool
}

type examPage struct {
	Alert *pageAlert
	Exam  *core.LiveExam
}

type resultPage struct {
	*core.ResultView
	// Share is what the share buttons work from; it reaches the page as
	// JSON inside a script element.
	Share map[string]any
}

var dashboardActions = []alertAction{
	{Label: "Go to Dashboard", Icon: "home", Href: "/dashboard", Primary: true},
	{Label: "My Exams", Icon: "list", Href: "/dashboard?tab=completed"},
}

func (a *App) examRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.GET("/dashboard", a.pageDashboard, login)
	g.GET("/exam", a.pageExam, login)
	g.GET("/exam/:submission", a.pageExamResult, login)
	g.GET("/leaderboard/:submission", a.pageLeaderboard, login)
	g.GET("/exam/invite/:code", a.pageInvite, login)
	g.GET("/exams/register/:code", a.pageRegister, login)
	g.GET("/open-exams", a.pageOpenExams)
	g.GET("/exams", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/open-exams") })
	g.GET("/my-exams", func(c echo.Context) error {
		return c.Redirect(http.StatusFound, "/dashboard?tab=completed")
	})

	g.POST("/api/schedule/accept_invitation", a.apiAcceptInvitation, login)
	g.POST("/api/payment/register_for_free", a.apiRegisterFree, login)
	g.POST("/api/payment/create_razorpay_order", a.apiCreateOrder, login)
	g.POST("/api/payment/verify_payment", a.apiVerifyPayment, login)
}

// apiCreateOrder opens a payment order for a paid public exam.
func (a *App) apiCreateOrder(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	o, err := a.core.CreatePaymentOrder(c.Request().Context(), auth.User(c), in.str("schedule_id"))
	if err != nil {
		return err
	}
	return ok(c, o)
}

// apiVerifyPayment checks what the checkout returned and registers the
// payer. Which schedule that is comes from the order, not the request.
func (a *App) apiVerifyPayment(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sub, err := a.core.VerifyPayment(auth.User(c), in.str("razorpay_order_id"), in.str("razorpay_payment_id"), in.str("razorpay_signature"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "message": "Payment verified and registration complete.", "submission_id": sub})
}

type dashboardPage struct {
	Dash       *core.Dashboard
	Open       []core.OpenExam
	Tab        string
	Subheading string
}

// pageDashboard is everyone's landing page: exams open for registration,
// and the user's own live, upcoming and finished exams.
func (a *App) pageDashboard(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	page, _ := strconv.Atoi(c.QueryParam("completed_page"))
	u := auth.User(c)
	dash, err := a.core.CandidateDashboard(u, page)
	if err != nil {
		return err
	}
	// Examiners see their sessions next to their own exams.
	scope := "exams"
	if u.HasRole(models.RoleProctor) {
		live, upcoming, err := a.core.ProctorCards(u)
		if err != nil {
			return err
		}
		dash.Live = append(dash.Live, live...)
		dash.Upcoming = append(dash.Upcoming, upcoming...)
		sort.SliceStable(dash.Upcoming, func(i, j int) bool { return dash.Upcoming[i].StartTime.Before(dash.Upcoming[j].StartTime) })
		scope = "exams and proctoring"
	}
	if u.HasRole(models.RoleEvaluator) {
		cards, err := a.core.EvaluatorCards(u)
		if err != nil {
			return err
		}
		dash.Live = append(dash.Live, cards...)
		if scope == "exams" {
			scope = "exams and evaluation"
		} else {
			scope = "exams, proctoring and evaluation"
		}
	}
	open, err := a.core.OpenExams()
	if err != nil {
		return err
	}
	tab := c.QueryParam("tab")
	if tab != "upcoming" && tab != "completed" {
		tab = "live"
	}
	return a.render(c, http.StatusOK, "dashboard", dashboardPage{
		Dash: dash, Open: open, Tab: tab, Subheading: "Your live and upcoming " + scope + ".",
	})
}

type offerPage struct {
	Offer *core.Offer
	Start string
	Paid  bool
	// PayEnabled is true when the site can take payments online.
	PayEnabled bool
}

func newOfferPage(o *core.Offer) offerPage {
	p := offerPage{Offer: o}
	if o.Valid {
		p.Start = o.Schedule.StartDateTime.Local().Format("02 Jan 2006, 03:04 PM")
		p.Paid = o.Exam.EnablePayment && o.Exam.Price > 0
	}
	return p
}

// pageInvite is where an invite link lands. Whoever holds the link may
// join the schedule.
func (a *App) pageInvite(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	o, err := a.core.Invitation(auth.User(c), c.Param("code"))
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "exam_invite", newOfferPage(o))
}

// pageRegister is the registration page of one schedule of a public exam.
func (a *App) pageRegister(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	o, err := a.core.Registration(auth.User(c), c.Param("code"))
	if err != nil {
		return err
	}
	p := newOfferPage(o)
	p.PayEnabled = a.core.PaymentsEnabled()
	return a.render(c, http.StatusOK, "exam_register", p)
}

// pageOpenExams lists public exams; it needs no login.
func (a *App) pageOpenExams(c echo.Context) error {
	open, err := a.core.OpenExams()
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "open_exams", map[string]any{"Exams": open, "LoggedIn": auth.User(c) != nil})
}

func (a *App) apiAcceptInvitation(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	added, err := a.core.AcceptInvitation(auth.User(c), in.str("invite_code"))
	if err != nil {
		return err
	}
	msg := "Invitation accepted successfully."
	if !added {
		msg = "You have already accepted this invitation."
	}
	return ok(c, map[string]any{"success": true, "message": msg})
}

func (a *App) apiRegisterFree(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	added, err := a.core.RegisterFree(auth.User(c), in.str("schedule_id"))
	if err != nil {
		return err
	}
	msg := "Registration complete."
	if !added {
		msg = "You are already registered for this exam."
	}
	return ok(c, map[string]any{"success": true, "message": msg})
}

// pageExam is where a candidate takes their exam: the one under way, or
// the one open to them now. With none, it says so.
func (a *App) pageExam(c echo.Context) error {
	u := auth.User(c)
	// The exam page changes with the clock; it must never come from a cache.
	c.Response().Header().Set("Cache-Control", "no-store")

	if c.QueryParam("auto_submitted") != "" {
		// Sent here by the page's own timer when time ran out.
		sub, err := a.core.Submission(u, c.QueryParam("submission"))
		if err != nil || sub.Candidate != u.Email {
			return c.Redirect(http.StatusFound, "/dashboard")
		}
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title: "Exam Auto-Submitted",
			Text:  "Your exam time has expired and your exam has been automatically submitted.",
			Actions: []alertAction{
				{Label: "View Result", Icon: "file-text", Href: "/exam/" + url.PathEscape(sub.ID), Primary: true},
				{Label: "My Exams", Icon: "list", Href: "/dashboard?tab=completed"},
			},
		}})
	}

	exam, err := a.core.LiveExam(u)
	if err != nil {
		return err
	}
	switch {
	case exam == nil:
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title:   "No exams scheduled.",
			Text:    "You do not have any live or upcoming exams.",
			Actions: dashboardActions,
		}})
	case !exam.IsLive:
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title:   "You have an upcoming exam.",
			Text:    exam.Title + " starts at " + exam.StartTime.Local().Format("02 Jan 2006, 3:04 PM"),
			Actions: dashboardActions,
		}})
	}
	return a.render(c, http.StatusOK, "exam", examPage{Exam: exam})
}

// pageLeaderboard shows the ranking for one of the candidate's own
// submissions, when the exam has a leaderboard and the score is published.
func (a *App) pageLeaderboard(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	lb, err := a.core.Leaderboard(auth.User(c), c.Param("submission"))
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "leaderboard", lb)
}

// pageExamResult shows a finished exam to its candidate (or staff): the
// score when the exam's policy allows it, otherwise why not yet.
func (a *App) pageExamResult(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	v, err := a.core.Result(auth.User(c), c.Param("submission"))
	if err != nil {
		return err
	}
	p := resultPage{ResultView: v}
	if v.Type == core.ResultScorecard {
		name := v.Submission.CandidateName
		if name == "" {
			name = v.Submission.Candidate
		}
		p.Share = map[string]any{
			"examName":         v.ExamTitle,
			"candidateName":    name,
			"score":            v.Submission.TotalMarks,
			"maxScore":         v.ExamTotalMarks,
			"status":           v.Submission.ResultStatus,
			"linkedinTemplate": v.LinkedinShareText,
			"xTemplate":        v.XShareText,
		}
	}
	return a.render(c, http.StatusOK, "exam_result", p)
}
