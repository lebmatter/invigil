package web

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The bulk import page (/imports): the history of every file imported, and
// a menu that opens the same import dialogs as the admin page and the
// studio. An admin sees every import; a manager or partner user their own.

func (a *App) importRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/imports", a.pageImports, who)
	o := g.Group("/api/imports", auth.RequireLogin)
	o.POST("/get_imports", a.imList)
	o.POST("/get_import", a.imGet)
}

// pageImports renders the history page with what its import menu offers:
// users (admins), users into a batch, questions into a category the caller
// may change, and exams (staff).
func (a *App) pageImports(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	cats, err := a.co(c).QueryCategories(sc, "", 0)
	if err != nil {
		return err
	}
	own := []models.Category{}
	for _, cat := range cats {
		if cat.Access == models.AccessManage {
			own = append(own, cat)
		}
	}
	batches, err := a.co(c).QueryBatches(sc)
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "imports", map[string]any{
		"isAdmin":    sc.All,
		"canUsers":   sc.All,
		"canExam":    sc.Staff(),
		"categories": categoryViews(own),
		"batches":    batchViews(batches),
	})
}

func (a *App) imList(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	before, err := in.int("before", 0)
	if err != nil {
		return err
	}
	limit, err := in.int("limit", 50)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).ListImports(sc, core.ImportHistoryFilter{Kind: in.str("kind"), Before: int64(before), Limit: limit}))
}

func (a *App) imGet(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	id, err := in.int("id", 0)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).GetImport(sc, int64(id)))
}
