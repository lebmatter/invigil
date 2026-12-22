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
	// SEBQuit offers to quit Safe Exam Browser, when SEB opened the session.
	SEBQuit bool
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
	o, err := a.co(c).CreatePaymentOrder(c.Request().Context(), auth.User(c), in.str("schedule_id"))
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
	sub, err := a.co(c).VerifyPayment(auth.User(c), in.str("razorpay_order_id"), in.str("razorpay_payment_id"), in.str("razorpay_signature"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "message": "Payment verified and registration complete.", "submission_id": sub})
}

// pageDashboard is where a login lands and where a page that is not for
// the user sends them: there is no dashboard page any more. Someone who
// only sits exams goes to My exams (an old ?tab= becomes its section);
// everyone else to the studio's overview.
func (a *App) pageDashboard(c echo.Context) error {
	if !auth.User(c).OnlyCandidate() {
		return c.Redirect(http.StatusFound, "/studio")
	}
	to := "/my-exams"
	if tab := c.QueryParam("tab"); tab == "live" || tab == "upcoming" || tab == "completed" {
		to += "#" + tab
	}
	return c.Redirect(http.StatusFound, to)
}

type offerPage struct {
	Offer *core.Offer
	Start string
	Paid  bool
	// PayEnabled is true when the site can take payments online.
	PayEnabled bool
}

func (a *App) newOfferPage(o *core.Offer) offerPage {
	p := offerPage{Offer: o}
	if o.Valid {
		p.Start = o.Schedule.StartDateTime.In(a.core.Location()).Format("02 Jan 2006, 03:04 PM")
		p.Paid = o.Exam.EnablePayment && o.Exam.Price > 0
	}
	return p
}

// pageInvite is where an invite link lands. Whoever holds the link may
// join the schedule.
func (a *App) pageInvite(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	o, err := a.co(c).Invitation(auth.User(c), c.Param("code"))
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "exam_invite", a.newOfferPage(o))
}

// pageRegister is the registration page of one schedule of a public exam.
func (a *App) pageRegister(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	o, err := a.co(c).Registration(auth.User(c), c.Param("code"))
	if err != nil {
		return err
	}
	p := a.newOfferPage(o)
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
		name := at(e).In(now.Location()).Format("January 2006")
		if n := len(months); n == 0 || months[n-1].Name != name {
			months = append(months, openMonth{Name: name})
		}
		months[len(months)-1].Exams = append(months[len(months)-1].Exams, e)
	}
	return months
}

func (a *App) pageOpenExams(c echo.Context) error {
	open, err := a.co(c).OpenExams()
	if err != nil {
		return err
	}
	// The practice exam is one of the cards, when its paper can be drawn.
	practice, err := a.co(c).PracticePaper()
	if err != nil {
		practice = nil
	}
	return a.render(c, http.StatusOK, "open_exams", map[string]any{
		"Months": openMonths(open, a.core.Now().In(a.core.Location())), "Practice": practice, "LoggedIn": auth.User(c) != nil,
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
	d, err := a.co(c).CandidateDashboard(auth.User(c), page)
	if err != nil {
		return err
	}
	p := myExamsPage{Dash: d, LoggedIn: true}
	open, err := a.co(c).OpenExams()
	if err != nil {
		return err
	}
	p.Open = len(open)
	if len(d.Live)+len(d.Upcoming)+d.PastPage.Total == 0 {
		// The practice exam is offered when its paper can be drawn.
		if p.Practice, err = a.co(c).PracticePaper(); err != nil {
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
	added, err := a.co(c).AcceptInvitation(auth.User(c), in.str("invite_code"))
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
	added, err := a.co(c).RegisterFree(auth.User(c), in.str("schedule_id"))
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
		sub, err := a.co(c).Submission(u, c.QueryParam("submission"))
		if err != nil || sub.Candidate != u.Email {
			return c.Redirect(http.StatusFound, "/dashboard")
		}
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title: "Exam Auto-Submitted",
			Text:  "Your exam time has expired and your exam has been automatically submitted.",
			Actions: a.withSEBQuit(c, []alertAction{
				{Label: "View Result", Icon: "file-text", Href: "/exam/" + url.PathEscape(sub.ID), Primary: true},
				{Label: "My exams", Icon: "list", Href: "/my-exams#completed"},
			}),
		}})
	}

	exam, err := a.co(c).LiveExam(u)
	if err != nil {
		return err
	}
	switch {
	case exam == nil:
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title:   "No exams scheduled.",
			Text:    "You do not have any live or upcoming exams.",
			Actions: a.withSEBQuit(c, dashboardActions),
		}})
	case !exam.IsLive:
		return a.render(c, http.StatusOK, "exam", examPage{Alert: &pageAlert{
			Title:   "You have an upcoming exam.",
			Text:    exam.Title + " starts at " + exam.StartTime.In(a.core.Location()).Format("02 Jan 2006, 3:04 PM"),
			Actions: a.withSEBQuit(c, dashboardActions),
		}})
	}
	if exam.RequireSEB {
		// Outside Safe Exam Browser the page offers to open the exam there
		// and draws none of the exam.
		if exam.InSEB = a.inSEB(c, u, exam.ExamSubmission); !exam.InSEB {
			return a.render(c, http.StatusOK, "exam_seb", sebPage{
				Exam: exam, Verify: a.auth.SessionString(c, sessSEBLaunch) != "",
				Start: exam.StartTime.In(a.core.Location()).Format("02 Jan 2006, 3:04 PM"),
			})
		}
	}
	return a.render(c, http.StatusOK, "exam", examPage{Exam: exam})
}

// sebPage is the exam page of an SEB exam outside SEB: how to open it there.
type sebPage struct {
	Exam  *core.LiveExam
	Start string
	// Verify is set inside SEB (the session came from a launch) when SEB
	// sent no header: the page proves itself with SEB's JavaScript API.
	Verify bool
}

// withSEBQuit adds a way out of Safe Exam Browser to a page's actions when
// the session is one SEB opened.
func (a *App) withSEBQuit(c echo.Context, actions []alertAction) []alertAction {
	if a.auth.SessionString(c, sessSEBLaunch) == "" {
		return actions
	}
	out := append([]alertAction{}, actions...)
	return append(out, alertAction{Label: "Quit Safe Exam Browser", Icon: "log-out", Href: core.SEBQuitPath})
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
	paper, err := a.co(c).PracticePaper()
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
	lb, err := a.co(c).Leaderboard(auth.User(c), c.Param("submission"))
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "leaderboard", lb)
}

// pageExamResult shows a finished exam to its candidate (or staff): the
// score when the exam's policy allows it, otherwise why not yet.
func (a *App) pageExamResult(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	v, err := a.co(c).Result(auth.User(c), c.Param("submission"))
	if err != nil {
		return err
	}
	p := resultPage{ResultView: v, SEBQuit: a.auth.SessionString(c, sessSEBLaunch) != ""}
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
