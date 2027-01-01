package web

import (
	"fmt"
	"net/http"
	"time"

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
	post("upload_pdf", a.trUploadPDF)
	s.GET("/file/:name", a.studio(staffOnly(a.trFile)))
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

// trUploadPDF stores a PDF and draws its pages, for a slide of the editor.
func (a *App) trUploadPDF(c echo.Context, sc core.Scope, _ args) error {
	if !a.co(c).Limiter().Allow(fmt.Sprintf("training-pdf:%d", sc.UserID), 30, time.Hour) {
		return core.TooMany()
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return core.Invalid("Choose a PDF to upload")
	}
	f, err := fh.Open()
	if err != nil {
		return core.Invalid("Could not read the uploaded file")
	}
	defer f.Close()
	data, err := core.ReadPDFUpload(f)
	if err != nil {
		return core.Invalid("Could not read the uploaded file")
	}
	return reply(c)(a.co(c).SaveTrainingPDF(c.Request().Context(), sc, data))
}

// trFile serves a page of a PDF slide to staff who may change the training
// (or who have just uploaded it). Its name is unguessable but it is not
// public, so it is never cached by a shared cache.
func (a *App) trFile(c echo.Context, sc core.Scope, _ args) error {
	data, ctype, err := a.co(c).TrainingFile(sc, c.Param("name"))
	if err != nil {
		return err
	}
	return servePrivateImage(c, ctype, data)
}

// servePrivateImage sends an image that only some may see.
func servePrivateImage(c echo.Context, ctype string, data []byte) error {
	h := c.Response().Header()
	h.Set("Cache-Control", "private, max-age=86400, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set(echo.HeaderContentDisposition, "inline")
	return c.Blob(http.StatusOK, ctype, data)
}
