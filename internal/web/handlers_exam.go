package web

import (
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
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
	g.GET("/exam", a.pageExam, login)
	g.GET("/exam/:submission", a.pageExamResult, login)
	g.GET("/my-exams", func(c echo.Context) error {
		return c.Redirect(http.StatusFound, "/dashboard?tab=completed")
	})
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
