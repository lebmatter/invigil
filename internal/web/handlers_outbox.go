package web

import (
	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/core"
)

// The outbox of the admin page (/admin/outbox): every message the site
// queued, of every type, and when it went out. Only read; o is the
// admin-only API group.
func (a *App) adminOutboxRoutes(o *echo.Group) {
	o.POST("/get_outbox", a.adOutbox)
	o.POST("/get_outbox_message", a.adOutboxMessage)
}

// adOutbox is the list, newest first, without the bodies, and how long
// finished messages are kept.
func (a *App) adOutbox(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	list, total, err := a.co(c).QueryOutbox(core.OutboxFilter{
		Search: in.str("search"), Type: in.str("type"), Status: in.str("status"), Recipient: in.str("recipient"), Sort: p.Sort,
	}, p.offset(), p.Size)
	if err != nil {
		return err
	}
	days, err := a.co(c).OutboxRetention()
	if err != nil {
		return err
	}
	// The retention is shown under the list.
	return ok(c, map[string]any{"outbox": list, "total": total, "page": p.Page, "page_size": p.Size, "retention_days": days})
}

// adOutboxMessage is one message with its body, for its page.
func (a *App) adOutboxMessage(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	id, err := in.int("id", 0)
	if err != nil {
		return core.NotFound("Message")
	}
	m, err := a.co(c).GetOutboxMessage(int64(id))
	if err != nil {
		return err
	}
	return ok(c, m)
}
