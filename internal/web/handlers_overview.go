package web

import (
	"net/http"
	"net/url"
	"strconv"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
)

// overviewPage is the studio's Overview tab (templates/pages/studio_overview.html).
type overviewPage struct {
	*core.StudioHome
	Live []liveCard
	// Activity reaches the page as JSON; Alpine switches the period.
	Activity []activityView
	Admin    []actionCard
	Author   []featureCard
	// NewExam shows the New exam button (staff only); Upcoming is the
	// calendar button's count ("" for none).
	NewExam  bool
	Upcoming string
	// EvalCount is the evaluator's waiting papers ("" for none).
	EvalCount string
	// PendingHref is where the awaiting-evaluation tile leads, if anywhere
	// the user may go.
	PendingHref string
}

// liveCard is one running schedule as the page draws it.
type liveCard struct {
	core.LiveSchedule
	Ends, Left, Href, LinkText string
	// Percentages of the progress bar.
	DonePct, SitPct, TermPct float64
}

// actionCard is one link card of a role section. Count is shown when not "".
type actionCard struct {
	Title, Text, Icon, Href, Count string
	Primary                        bool
}

// featureCard is one of the large authoring cards. Art names its drawing
// (the "feature-art" template), Tint its colour; Count of Noun is shown
// when Noun is set.
type featureCard struct {
	Title, Text, Art, Tint, Href, Noun string
	Count                              int
}

// CountText is "12 exams", "1 exam" or "No exams yet".
func (f featureCard) CountText() string {
	switch f.Count {
	case 0:
		return "No " + f.Noun + "s yet"
	case 1:
		return "1 " + f.Noun
	}
	return strconv.Itoa(f.Count) + " " + f.Noun + "s"
}

type activityView struct {
	Key        string `json:"key"`
	Held       int    `json:"held"`
	Candidates int    `json:"candidates"`
	Done       int    `json:"done"`
	Evaluated  int    `json:"evaluated"`
	PassRate   int    `json:"pass_rate"`
	Bars       []bar  `json:"bars"`
	Max        int    `json:"max"`
	Title      string `json:"title"`
}

type bar struct {
	Label   string `json:"l"`
	Started int    `json:"v"`
}

var chartTitles = map[string]string{
	"24h": "Exams started, by hour",
	"7d":  "Exams started, by day",
	"30d": "Exams started, by day",
	"all": "Exams started, by month (last 12 months)",
}

func count(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

func pct(n, of int) float64 {
	if of == 0 {
		return 0
	}
	return float64(n) * 100 / float64(of)
}

// pageStudioOverview is /studio: a section per role the user holds, what
// is live, and activity, all cut to what the user may see.
func (a *App) pageStudioOverview(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	u := auth.User(c)
	h, err := a.core.StudioOverview(u)
	if err != nil {
		return err
	}
	now := a.core.Now()
	p := overviewPage{StudioHome: h, Live: []liveCard{}, Activity: []activityView{}}
	for _, l := range h.Live {
		card := liveCard{
			LiveSchedule: l, Left: l.Left(now),
			DonePct: pct(l.Submitted, l.Registered), SitPct: pct(l.Sitting, l.Registered), TermPct: pct(l.Terminated, l.Registered),
		}
		end := l.End().Local()
		card.Ends = end.Format("15:04")
		if end.YearDay() != now.Local().YearDay() || end.Year() != now.Local().Year() {
			card.Ends = end.Format("02 Jan, 15:04")
		}
		// Admins open the live board, other content users the schedule
		// page, a proctor without content scope their proctor view.
		switch {
		case h.Admin:
			card.Href, card.LinkText = "/admin/schedules/"+url.PathEscape(l.ID), "Open live board"
		case h.Authoring:
			card.Href, card.LinkText = "/partner/schedule/"+url.PathEscape(l.ID), "Open schedule"
		default:
			card.Href, card.LinkText = "/proctor", "Open proctor view"
		}
		p.Live = append(p.Live, card)
	}
	for _, act := range h.Activity {
		v := activityView{
			Key: act.Key, Held: act.Held, Candidates: act.Candidates, Done: act.Done,
			Evaluated: act.Passed + act.Failed, PassRate: act.PassRate(), Max: act.BarsMax, Title: chartTitles[act.Key],
		}
		for _, b := range act.Bars {
			v.Bars = append(v.Bars, bar{Label: b.Label, Started: b.Started})
		}
		p.Activity = append(p.Activity, v)
	}
	p.EvalCount = count(h.EvalPending)
	switch {
	case h.Admin:
		p.PendingHref = "/admin/submissions"
	case h.Evaluation:
		p.PendingHref = "/evaluate"
	}
	if h.Admin {
		p.Admin = []actionCard{
			{Title: "Schedules", Text: "Every schedule and its live board", Icon: "calendar-clock", Href: "/admin/schedules"},
			{Title: "Submissions", Text: "Attempts, marks and recordings", Icon: "inbox", Href: "/admin/submissions", Count: count(h.Pending)},
			{Title: "Users", Text: "Accounts, roles and imports", Icon: "users", Href: "/admin/users", Count: count(h.Users)},
			{Title: "Teams", Text: "Who manages which exams", Icon: "users-group", Href: "/admin/teams"},
			{Title: "Partners", Text: "Exam partners and their members", Icon: "building", Href: "/admin/partners"},
			{Title: "Certificates", Text: "Templates and issued certificates", Icon: "certificate", Href: "/admin/certificates"},
			{Title: "Payments", Text: "Orders from paid exams", Icon: "credit-card", Href: "/admin/payments"},
			{Title: "Settings", Text: "Login, storage, AI and demo", Icon: "settings", Href: "/admin/settings"},
			{Title: "Email templates", Text: "The wording of every mail", Icon: "mail", Href: "/admin/email"},
		}
	}
	if h.Authoring {
		// The main work, as large cards in the website's colours and
		// drawings; making an exam (staff only) and the calendar are
		// buttons in the section's head.
		p.NewExam = u.IsStaff()
		p.Upcoming = count(h.Upcoming)
		p.Author = []featureCard{
			{Title: "Exams", Text: "Build papers, schedule them, invite candidates and follow the results.", Art: "exams", Tint: "lav",
				Href: "/studio/exams", Count: h.Exams, Noun: "exam"},
			{Title: "Quick quiz", Text: "Share a short quiz, or host a live game with a leaderboard.", Art: "quiz", Tint: "sun",
				Href: "/studio/quiz"},
			{Title: "Batches", Text: "Group candidates once and add them to any schedule.", Art: "batches", Tint: "coral",
				Href: "/studio/batches"},
			{Title: "Question bank", Text: "Categories and questions, written by hand or generated with AI.", Art: "bank", Tint: "mint",
				Href: "/studio/questions", Count: h.Questions, Noun: "question"},
		}
	}
	return a.render(c, http.StatusOK, "studio_overview", p)
}
