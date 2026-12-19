package web

import (
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"time"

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
	// Practice is the paper of the practice page; nil on a real exam.
	Practice *core.PracticePaper
}

type resultPage struct {
	*core.ResultView
	// Share is what the share buttons work from; it reaches the page as
	// JSON inside a script element.
	Share map[string]any
}

var dashboardActions = []alertAction{
	{Label: "My exams", Icon: "list", Href: "/my-exams", Primary: true},
	{Label: "Open exams", Icon: "globe", Href: "/open-exams"},
}

func (a *App) examRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.GET("/dashboard", a.pageDashboard, login)
	g.GET("/exam", a.pageExam, login)
	g.GET("/practice", a.pagePractice, login)
	g.GET("/exam/:submission", a.pageExamResult, login)
	g.GET("/leaderboard/:submission", a.pageLeaderboard, login)
	g.GET("/exam/invite/:code", a.pageInvite, login)
	g.GET("/exams/register/:code", a.pageRegister, login)
	g.GET("/open-exams", a.pageOpenExams)
	g.GET("/exams", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/open-exams") })
	g.GET("/my-exams", a.pageMyExams, login)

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

// dashboardPage is everyone's landing page. Which blocks it has depends on
// the roles of the user: a block that is not theirs is left empty.
type dashboardPage struct {
	Subheading string

	// Ops is nil unless the user runs exams (staff, or a partner user).
	Ops     *core.Operations
	Stats   []statTile
	Running []runningRow
	// Bars is the 14-day chart, staff only; BarsMax is its tallest day.
	Bars    []dayBar
	BarsMax int

	// Work is what a proctor or evaluator has been assigned.
	ShowWork bool
	Work     []core.DashCard

	// Dash is the user's own exams, shown when they have any, or when
	// there is nothing else to show them.
	ShowMine bool
	Dash     *core.Dashboard
	Tab      string

	// Open exams are offered to people who sit exams, not to those who run them.
	ShowOpen bool
	Open     []core.OpenExam
}

// statTile is one number at the top of the dashboard. Href may be "".
type statTile struct {
	Label string
	Value int
	Href  string
}

// runningRow is a schedule open right now.
type runningRow struct {
	Name, Title, Ends, Href string
	Sitting, Submitted      int
}

// dayBar is one day of the chart: its count and its height in percent.
type dayBar struct {
	Label   string
	Started int
	Height  int
}

// pageDashboard builds the dashboard out of the blocks the user's roles
// call for; someone with several roles gets all of their blocks.
func (a *App) pageDashboard(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	u := auth.User(c)
	// Someone who only sits exams has My exams for a dashboard.
	if u.OnlyCandidate() {
		to := "/my-exams"
		if tab := c.QueryParam("tab"); tab == "live" || tab == "upcoming" || tab == "completed" {
			to += "#" + tab
		}
		return c.Redirect(http.StatusFound, to)
	}
	admin := u.HasRole(models.RoleAdmin)
	p := dashboardPage{Subheading: "Your live and upcoming exams."}

	ops, err := a.core.DashboardOperations(u)
	if err != nil {
		return err
	}
	if ops != nil {
		p.Ops = ops
		p.Subheading = "What is running for your partner."
		switch {
		case ops.Site:
			p.Subheading = "What is running across the site."
		case u.IsStaff():
			p.Subheading = "What is running in your exams."
		}
		pending := ""
		if admin {
			pending = "/admin/submissions"
		}
		p.Stats = []statTile{
			{"Exams in progress", ops.InProgress, "#running"},
			{"Awaiting evaluation", ops.PendingEvaluation, pending},
			{"Upcoming schedules", ops.UpcomingSchedules, "/calendar"},
		}
		if admin {
			p.Stats = append(p.Stats, statTile{"Active users", ops.Users, "/admin/users"})
		}
		// Admins open the live board; managers and partners the schedule page.
		link := "/partner/schedule/"
		if admin {
			link = "/admin/schedules/"
		}
		for _, r := range ops.Running {
			p.Running = append(p.Running, runningRow{
				Name: r.ID, Title: r.ExamTitle, Ends: r.End().Local().Format("02 Jan, 15:04"),
				Href: link + url.PathEscape(r.ID), Sitting: r.Sitting, Submitted: r.Submitted,
			})
		}
		for _, d := range ops.Daily {
			p.BarsMax = max(p.BarsMax, d.Started)
		}
		for i, d := range ops.Daily {
			bar := dayBar{Started: d.Started}
			if day, err := time.Parse("2006-01-02", d.Day); err == nil && i%2 == 1 {
				bar.Label = day.Format("2 Jan")
			}
			if d.Started > 0 {
				bar.Height = max(2, d.Started*100/p.BarsMax)
			}
			p.Bars = append(p.Bars, bar)
		}
	}

	if u.HasRole(models.RoleProctor) {
		live, upcoming, err := a.core.ProctorCards(u)
		if err != nil {
			return err
		}
		p.ShowWork = true
		p.Work = append(live, upcoming...)
	}
	if u.HasRole(models.RoleEvaluator) {
		cards, err := a.core.EvaluatorCards(u)
		if err != nil {
			return err
		}
		p.ShowWork = true
		p.Work = append(p.Work, cards...)
	}
	if ops == nil && p.ShowWork {
		p.Subheading = "Your proctoring and evaluation work."
	}

	page, _ := strconv.Atoi(c.QueryParam("completed_page"))
	if p.Dash, err = a.core.CandidateDashboard(u, page); err != nil {
		return err
	}
	has := len(p.Dash.Live)+len(p.Dash.Upcoming)+p.Dash.PastPage.Total > 0
	p.ShowMine = has || (ops == nil && !p.ShowWork)
	p.Tab = c.QueryParam("tab")
	if p.Tab != "upcoming" && p.Tab != "completed" {
		p.Tab = "live"
	}

	if ops == nil && !u.IsStaff() && !u.HasRole(models.RolePartner) {
		p.ShowOpen = true
		if p.Open, err = a.core.OpenExams(); err != nil {
			return err
		}
	}
	return a.render(c, http.StatusOK, "dashboard", p)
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
// openMonth is the open exams whose first date falls in one month.
type openMonth struct {
	Name  string
	Exams []core.OpenExam
}

// openMonths puts open exams in the order of their first date, under the
// month it falls in. An exam whose window is already open counts as now.
func openMonths(open []core.OpenExam, now time.Time) []openMonth {
	at := func(e core.OpenExam) time.Time {
		if e.First.Before(now) {
			return now
		}
		return e.First
	}
	sort.SliceStable(open, func(i, j int) bool { return at(open[i]).Before(at(open[j])) })
	months := []openMonth{}
	for _, e := range open {
		name := at(e).Local().Format("January 2006")
		if n := len(months); n == 0 || months[n-1].Name != name {
			months = append(months, openMonth{Name: name})
		}
		months[len(months)-1].Exams = append(months[len(months)-1].Exams, e)
	}
	return months
}

func (a *App) pageOpenExams(c echo.Context) error {
	open, err := a.core.OpenExams()
	if err != nil {
		return err
	}
	// The practice exam is one of the cards, when its paper can be drawn.
	practice, err := a.core.PracticePaper()
	if err != nil {
		practice = nil
	}
	return a.render(c, http.StatusOK, "open_exams", map[string]any{
		"Months": openMonths(open, a.core.Now()), "Practice": practice, "LoggedIn": auth.User(c) != nil,
	})
}

// myExamsPage is a user's own exams, drawn like the open exams page.
type myExamsPage struct {
	Dash *core.Dashboard
	// Open is how many public exams can be registered for now.
	Open int
	// Practice and LoggedIn are for the practice card, shown when the user
	// has no exams yet.
	Practice *core.PracticePaper
	LoggedIn bool
}

// pageMyExams is the candidate's dashboard: live, upcoming and finished
// exams, on the public layout beside Open exams.
func (a *App) pageMyExams(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	page, _ := strconv.Atoi(c.QueryParam("page"))
	d, err := a.core.CandidateDashboard(auth.User(c), page)
	if err != nil {
		return err
	}
	p := myExamsPage{Dash: d, LoggedIn: true}
	open, err := a.core.OpenExams()
	if err != nil {
		return err
	}
	p.Open = len(open)
	if len(d.Live)+len(d.Upcoming)+d.PastPage.Total == 0 {
		// The practice exam is offered when its paper can be drawn.
		if p.Practice, err = a.core.PracticePaper(); err != nil {
			p.Practice = nil
		}
	}
	return a.render(c, http.StatusOK, "my_exams", p)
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
				{Label: "My exams", Icon: "list", Href: "/my-exams#completed"},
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

// practiceInstructions is shown on the practice page in place of an
// exam's own instructions.
const practiceInstructions = `<p><strong>This is a practice run.</strong> It works like a real exam so that you can get used to the page, but nothing you do here is recorded: no answers, no video, no warnings, no score.</p>
<ul>
  <li>The exam runs in fullscreen, with your camera preview at the left. In a real exam the camera is recorded and leaving fullscreen or the tab is reported to the proctor.</li>
  <li>Use the chat at the left to message your proctor. Here an automatic reply stands in for the proctor.</li>
  <li>Some questions show a short text to read, or a quick check, before or after the question.</li>
  <li>Answer in any order using the question numbers, and mark a question "Review later" to come back to it.</li>
  <li>Press Submit when you are done, or let the timer run out.</li>
</ul>`

// pagePractice is the exam page over a demo paper, for getting used to it:
// chat and camera on, as in a proctored exam. The run lives in the browser
// (static/js/practice.js answers the page's API calls); the server stores
// nothing and only decides which state of the page to draw.
func (a *App) pagePractice(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if c.QueryParam("done") != "" {
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title: "Practice complete",
			Text:  "That was a practice run: nothing was recorded and there is no score. A real exam works the same way.",
			Actions: []alertAction{
				{Label: "My exams", Icon: "list", Href: "/my-exams", Primary: true},
				{Label: "Practise again", Icon: "refresh-cw", Href: "/practice"},
			},
		}})
	}
	paper, err := a.core.PracticePaper()
	if err != nil {
		return err
	}
	status := models.SubRegistered
	if c.QueryParam("started") != "" {
		status = models.SubStarted
	}
	return a.render(c, http.StatusOK, "exam", examPage{Practice: paper, Exam: &core.LiveExam{
		ExamSubmission: "practice", Exam: "practice", Name: "practice",
		Title: "Practice: " + paper.Title, Instructions: practiceInstructions,
		StartTime: time.Now(), SubmissionStatus: status, Duration: paper.Duration, IsLive: true,
		EnableCalculator: true, EnableVideoProctoring: true, EnableChat: true, DisableCopyPaste: true,
		ExamMode: "Exam", CurrentQs: 1, Practice: true,
	}})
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
