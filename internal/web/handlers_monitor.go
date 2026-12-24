package web

import (
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The live monitor: /monitor lists the exams running now, /monitor/<schedule>
// shows one as it runs. For admins, managers and partners, each held to
// their scope; partners get no proctoring figures (core.MonitorSchedule).
func (a *App) monitorRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/monitor", a.pageMonitor, who)
	g.GET("/monitor/:schedule", a.pageMonitorSchedule, who)

	m := g.Group("/api/monitor", who)
	m.POST("/get_live", a.studio(a.mnLive))
	m.POST("/get_schedule", a.studio(a.mnSchedule))
}

type monitorPage struct {
	Live []liveCard
}

// pageMonitor lists the schedules running now, each a card that opens it.
func (a *App) pageMonitor(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	live, err := a.co(c).MonitorLive(sc)
	if err != nil {
		return err
	}
	now := a.core.Now().In(a.core.Location())
	p := monitorPage{Live: make([]liveCard, 0, len(live))}
	for _, l := range live {
		card := newLiveCard(l, now)
		card.Href, card.Monitor = monitorHref(l.ID), true
		p.Live = append(p.Live, card)
	}
	return a.render(c, http.StatusOK, "monitor", p)
}

type monitorSchedulePage struct {
	Monitor    *core.Monitor
	Proctoring bool
	Admin      bool
}

// pageMonitorSchedule is one schedule's live figures; the page refreshes
// them through monitor.get_schedule.
func (a *App) pageMonitorSchedule(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	u := auth.User(c)
	sc, err := core.ScopeFor(u)
	if err != nil {
		return err
	}
	name, err := pathParam(c, "schedule")
	if err != nil {
		return core.NotFound("Exam schedule")
	}
	m, err := a.co(c).MonitorSchedule(sc, name)
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "monitor_schedule",
		monitorSchedulePage{Monitor: m, Proctoring: m.Proctoring != nil, Admin: u.HasRole(models.RoleAdmin)})
}

func (a *App) mnLive(c echo.Context, sc core.Scope, _ args) error {
	live, err := a.co(c).MonitorLive(sc)
	if err != nil {
		return err
	}
	return ok(c, live)
}

func (a *App) mnSchedule(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).MonitorSchedule(sc, in.str("schedule")))
}

// monitorHref is the address of a schedule's live monitor.
func monitorHref(schedule string) string {
	return "/monitor/" + url.PathEscape(schedule)
}
