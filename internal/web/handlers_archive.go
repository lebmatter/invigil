package web

import (
	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/core"
)

// Archive and delete, for every kind of record (core.Kind*): the admin
// page calls them as admin.archive, admin.delete and admin.delete_impact,
// the studio as studio.archive and so on. Each takes "kind" and "name"
// (the record's id); archive also takes "archived" (true to archive,
// false to bring it back). The caller's scope decides what they reach.

func (a *App) archiveRoutes(post func(string, studioHandler)) {
	post("archive", a.arArchive)
	post("delete", a.arDelete)
	post("delete_impact", a.arImpact)
}

func (a *App) arArchive(c echo.Context, sc core.Scope, in args) error {
	kind, id := in.str("kind"), in.str("name")
	archived := !in.has("archived") || in.flag("archived")
	if err := a.co(c).SetArchived(sc, kind, id, archived); err != nil {
		return err
	}
	a.lo.Printf("archive: user %d %s %s %q", sc.UserID, map[bool]string{true: "archived", false: "unarchived"}[archived], kind, id)
	return ok(c, map[string]any{"archived": archived})
}

func (a *App) arDelete(c echo.Context, sc core.Scope, in args) error {
	kind, id := in.str("kind"), in.str("name")
	if err := a.co(c).Delete(c.Request().Context(), sc, kind, id); err != nil {
		return err
	}
	a.lo.Printf("delete: user %d deleted %s %q", sc.UserID, kind, id)
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) arImpact(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).DeleteImpact(sc, in.str("kind"), in.str("name")))
}

// replyArchived is reply for a paged list that can show its archived
// rows: archived is how many there are, for the "Archived N" button.
func (p listPage) replyArchived(c echo.Context, name string, rows any, total, archived int) error {
	return ok(c, map[string]any{name: rows, "total": total, "archived_total": archived, "page": p.Page, "page_size": p.Size})
}
