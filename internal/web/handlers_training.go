package web

import (
	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
)

// Trainings. The studio's Trainings tab writes them through
// /api/trainingstudio; archive and delete go through the studio's own
// calls with kind "training".
func (a *App) trainingRoutes(g *echo.Group) {
	s := g.Group("/api/trainingstudio", auth.RequireLogin)
	post := func(name string, h studioHandler) { s.POST("/"+name, a.studio(staffOnly(h))) }
	post("get_trainings", a.trList)
	post("get_training", a.trDetail)
	post("save_training", a.trSave)
	post("duplicate_training", a.trDuplicate)
}

// staffOnly refuses partner members before the call's arguments are read:
// trainings are for admins and managers.
func staffOnly(h studioHandler) studioHandler {
	return func(c echo.Context, sc core.Scope, in args) error {
		if !sc.Staff() {
			return core.Forbidden("")
		}
		return h(c, sc, in)
	}
}

func (a *App) trList(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).Trainings(sc, core.WithArchived)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"trainings": list})
}

func (a *App) trDetail(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).GetTraining(sc, in.str("name")))
}

func (a *App) trSave(c echo.Context, sc core.Scope, in args) error {
	var data core.TrainingInput
	if err := in.decode("data", &data); err != nil {
		return err
	}
	return reply(c)(a.co(c).SaveTraining(sc, data))
}

func (a *App) trDuplicate(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).DuplicateTraining(sc, in.str("name")))
}
