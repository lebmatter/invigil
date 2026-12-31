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
	post("bulk_archive", a.arBulkArchive)
	post("bulk_delete", a.arBulkDelete)
	post("bulk_delete_impact", a.arBulkImpact)
}

// bulkNames reads a bulk call's records: kind (questions only, for now)
// and names, the list of their ids.
func bulkNames(in args) ([]string, error) {
	if k := in.str("kind"); k != core.KindQuestion {
		return nil, core.Invalid("Only questions archive and delete many at a time, not %q", k)
	}
	var names []string
	if err := in.decode("names", &names); err != nil {
		return nil, err
	}
	return names, nil
}

func (a *App) arBulkArchive(c echo.Context, sc core.Scope, in args) error {
	names, err := bulkNames(in)
	if err != nil {
		return err
	}
	archived := !in.has("archived") || in.flag("archived")
	n, err := a.co(c).ArchiveQuestions(sc, names, archived)
	if err != nil {
		return err
	}
	a.lo.Printf("archive: user %d %s %d questions", sc.UserID, map[bool]string{true: "archived", false: "unarchived"}[archived], n)
	return ok(c, map[string]any{"archived": archived, "count": n})
}

func (a *App) arBulkDelete(c echo.Context, sc core.Scope, in args) error {
	names, err := bulkNames(in)
	if err != nil {
		return err
	}
	n, err := a.co(c).DeleteQuestions(sc, names)
	if err != nil {
		return err
	}
	a.lo.Printf("delete: user %d deleted %d questions", sc.UserID, n)
	return ok(c, map[string]any{"deleted": true, "count": n})
}

func (a *App) arBulkImpact(c echo.Context, sc core.Scope, in args) error {
	names, err := bulkNames(in)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QuestionsImpact(sc, names))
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
