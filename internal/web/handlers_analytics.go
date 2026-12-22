package web

import (
	"encoding/csv"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Exam analytics is for staff and for partners on their own exams; the
// Scope each call carries decides which exams it may read.
func (a *App) analyticsRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/exam-analytics", a.pageExamAnalytics, who)
	g.GET("/api/analytics/export_incidents_csv", a.anExportIncidents, who)

	an := g.Group("/api/analytics", who)
	an.POST("/get_exam_meta", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsMeta(sc, in.str("exam_name")))
	}))
	an.POST("/get_exam_schedules", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsSchedules(sc, in.str("exam_name")))
	}))
	an.POST("/get_exam_summary", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsSummary(sc, in.str("exam_name"), in.str("schedule_name")))
	}))
	an.POST("/get_question_stats", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsQuestions(sc, in.str("exam_name"), in.str("schedule_name")))
	}))
	an.POST("/get_incident_stats", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsIncidents(sc, in.str("exam_name"), in.str("schedule_name")))
	}))
	an.POST("/get_schedule_comparison", a.studio(func(c echo.Context, sc core.Scope, in args) error {
		return reply(c)(a.co(c).AnalyticsScheduleComparison(sc, in.str("exam_name")))
	}))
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

type analyticsPage struct {
	ExamName, ExamTitle, ScheduleName string
}

// pageExamAnalytics opens the analytics of one exam, optionally narrowed
// to a schedule. An exam the caller may not read looks like no exam.
func (a *App) pageExamAnalytics(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	p := analyticsPage{}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	if exam := c.QueryParam("exam"); exam != "" {
		if meta, err := a.co(c).AnalyticsMeta(sc, exam); err == nil {
			p.ExamName, p.ExamTitle = meta.Name, meta.Title
			if schedule := c.QueryParam("schedule"); schedule != "" {
				if s, err := a.co(c).ViewSchedule(sc, schedule); err == nil && s.ExamID == meta.Name {
					p.ScheduleName = s.ID
				}
			}
		}
	}
	return a.render(c, http.StatusOK, "exam_analytics", p)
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
