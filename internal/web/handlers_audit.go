package web

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The audit log page (/audit): who changed what, for admins, managers and
// partner users, each seeing the rows of their own scope (core.QueryAuditLog).

func (a *App) auditRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/audit", a.pageAudit, who)
	g.GET("/audit/:item", a.pageAudit, who)
	g.GET("/audit/:item/:view", a.pageAudit, who)
	o := g.Group("/api/audit", auth.RequireLogin)
	o.POST("/get_audit_log", a.auGetLog)
	o.POST("/get_audit_entry", a.auGetEntry)
	o.GET("/export_audit_log", a.auExport)
}

// auditViews are the tabs of one entry's page, /audit/<id>[/<tab>]: the
// first is the bare address's.
var auditViews = []string{"details", "changes", "history"}

// pageAudit renders the log; /audit/<id> opens one entry on it. The page
// reads the entry itself, so one the caller may not see says so there.
func (a *App) pageAudit(c echo.Context) error {
	if _, err := core.ScopeFor(auth.User(c)); err != nil {
		return err
	}
	item, view := c.Param("item"), c.Param("view")
	if item != "" {
		if n, err := strconv.ParseInt(item, 10, 64); err != nil || n <= 0 {
			return c.Redirect(http.StatusFound, "/audit")
		}
		if view != "" && !slices.Contains(auditViews, view) {
			return c.Redirect(http.StatusFound, "/audit/"+item)
		}
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "audit", map[string]any{"item": item, "view": view})
}

// auditFilter reads a filter from the call's arguments, or for the
// download from the query string (the same names).
func auditFilter(get func(string) string, loc *time.Location) (core.AuditLogFilter, error) {
	f := core.AuditLogFilter{
		Kind: get("kind"), Entity: get("entity"), EntityID: get("id"), TokenID: get("token"),
		Channel: get("channel"), Outcome: get("outcome"), Team: get("team"), Search: get("search"),
		Cursor: get("cursor"),
	}
	if v := get("actor"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return f, core.Invalid("Unknown person")
		}
		f.ActorID = n
	}
	if v := get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return f, core.Invalid("Invalid limit")
		}
		f.Limit = n
	}
	day := func(key string, next bool) (*time.Time, error) {
		v := get(key)
		if v == "" {
			return nil, nil
		}
		// A day is the site's day.
		t, err := time.ParseInLocation("2006-01-02", v, loc)
		if err != nil {
			if t, err = core.ParseTimeIn(v, loc); err != nil {
				return nil, core.Invalid("Invalid date: %s", v)
			}
			return &t, nil
		}
		// A day "to" takes in the whole of that day.
		if next {
			t = t.AddDate(0, 0, 1)
		}
		return &t, nil
	}
	var err error
	if f.From, err = day("from", false); err != nil {
		return f, err
	}
	if f.To, err = day("to", true); err != nil {
		return f, err
	}
	return f, nil
}

func (a *App) auGetLog(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	f, err := auditFilter(in.str, a.core.Location())
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QueryAuditLog(sc, f))
}

func (a *App) auGetEntry(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	id, err := strconv.ParseInt(in.str("id"), 10, 64)
	if err != nil {
		return core.NotFound("Audit log entry")
	}
	return reply(c)(a.co(c).AuditEntry(sc, id))
}

func (a *App) auExport(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	f, err := auditFilter(func(k string) string { return strings.TrimSpace(c.QueryParam(k)) }, a.core.Location())
	if err != nil {
		return err
	}
	rows, err := a.co(c).ExportAuditLog(sc, f)
	if err != nil {
		return err
	}
	return sendCSV(c, "audit-log-"+a.co(c).Now().UTC().Format("2006-01-02"), rows)
}
