package web

import (
	"encoding/csv"
	"errors"
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The analysis page (/analyse): every exam, one exam, one schedule or one
// candidate, for admins, managers and partners. core.Analyse decides which
// cards each may see. /exam-analytics, the page it replaced, sends old
// links to it.
func (a *App) analyseRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/analyse", a.pageAnalyse, who)
	g.GET("/exam-analytics", a.redirectExamAnalytics, who)
	g.GET("/api/analytics/export_incidents_csv", a.anExportIncidents, who)
	g.POST("/api/analyse/get", a.anGet, who)
}

// reply turns a (value, error) pair into the API response.
func reply(c echo.Context) func(v any, err error) error {
	return func(v any, err error) error {
		if err != nil {
			return err
		}
		return ok(c, v)
	}
}

type analysePage struct {
	Analysed *core.Analysed
	// Notice says that a choice in the address could not be opened.
	Notice string
}

// pageAnalyse draws the page at the level its address asks for. A choice
// the caller may not open (or that does not exist) is dropped, the
// narrowest first, and the page says so.
func (a *App) pageAnalyse(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	u := auth.User(c)
	q := core.AnalyseQuery{Exam: c.QueryParam("exam"), Schedule: c.QueryParam("schedule"),
		Candidate: c.QueryParam("candidate"), Period: c.QueryParam("period")}
	res, err := a.co(c).Analyse(u, q)
	notice := ""
	for err != nil && unavailable(err) && q.Exam != "" {
		switch {
		case q.Candidate != "":
			q.Candidate, notice = "", "That candidate is not in this schedule."
		case q.Schedule != "":
			q.Schedule, q.Candidate, notice = "", "", "That schedule is not one of this exam's."
		default:
			q = core.AnalyseQuery{Period: q.Period}
			notice = "That exam is not one you can analyse."
		}
		res, err = a.co(c).Analyse(u, q)
	}
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "analyse", analysePage{Analysed: res, Notice: notice})
}

// unavailable reports whether err says a choice cannot be opened.
func unavailable(err error) bool {
	var ce *core.Error
	return errors.As(err, &ce) && (ce.Code == http.StatusNotFound || ce.Code == http.StatusForbidden)
}

// anGet is the page at another level, as the picker changes.
func (a *App) anGet(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).Analyse(auth.User(c), core.AnalyseQuery{Exam: in.str("exam"), Schedule: in.str("schedule"),
		Candidate: in.str("candidate"), Period: in.str("period")}))
}

// redirectExamAnalytics sends the old analytics address to the same exam
// and schedule on the analysis page.
func (a *App) redirectExamAnalytics(c echo.Context) error {
	return c.Redirect(http.StatusFound, analyseHref(c.QueryParam("exam"), c.QueryParam("schedule")))
}

// analyseHref is the analysis page of an exam (and a schedule of it).
func analyseHref(exam, schedule string) string {
	v := url.Values{}
	if exam != "" {
		v.Set("exam", exam)
		if schedule != "" {
			v.Set("schedule", schedule)
		}
	}
	if len(v) == 0 {
		return "/analyse"
	}
	return "/analyse?" + v.Encode()
}

func (a *App) anExportIncidents(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	rows, err := a.co(c).ExportIncidents(sc, c.QueryParam("exam_name"), c.QueryParam("schedule_name"))
	if err != nil {
		return err
	}
	h := c.Response().Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="incidents.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	c.Response().WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.Response())
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return w.Error()
}
