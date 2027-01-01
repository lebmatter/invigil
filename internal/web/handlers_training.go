package web

import (
	"encoding/csv"
	"fmt"
	"net/http"
	"strconv"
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
	post("get_assignments", a.trAssignments)
	post("assign", a.trAssign)
	post("unassign", a.trUnassign)
	post("get_progress", a.trProgress)
	s.GET("/export_progress", a.studio(staffOnly(a.trExportProgress)))

	// The learner's side.
	login := auth.RequireLogin
	g.GET("/my-trainings", a.pageMyTrainings, login)
	g.GET("/training/:uuid", a.pageTraining, login)
	g.GET("/training/:uuid/page/:slide/:n", a.trainingPage, login)
	l := g.Group("/api/training", login)
	l.POST("/my_trainings", a.lrMine)
	l.POST("/open", a.lrOpen)
	l.POST("/record", a.lrRecord)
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

// trList lists the live trainings: the studio shows no archived records.
func (a *App) trList(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).Trainings(sc, core.Live)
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

func (a *App) trAssignments(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).TrainingAssignments(sc, in.str("name")))
}

func (a *App) trAssign(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).AssignTraining(sc, core.AssignInput{Training: in.str("name"), Batches: in.list("batches"),
		Emails: in.list("emails"), Due: in.str("due")}))
}

func (a *App) trUnassign(c echo.Context, sc core.Scope, in args) error {
	id, err := in.int("id", 0)
	if err != nil {
		return err
	}
	if err := a.co(c).UnassignTraining(sc, in.str("name"), int64(id)); err != nil {
		return err
	}
	return ok(c, map[string]any{"removed": id})
}

// pageMyTrainings lists the trainings the user is assigned or has taken.
func (a *App) pageMyTrainings(c echo.Context) error {
	list, err := a.co(c).MyTrainings(auth.User(c))
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "my_trainings", map[string]any{"Trainings": list})
}

// pageTraining is the player. The training is loaded by training.open, so
// a learner who may not take it gets the page's message, not a bare error.
func (a *App) pageTraining(c echo.Context) error {
	t, err := a.co(c).OpenTraining(auth.User(c), c.Param("uuid"))
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "training", t)
}

// trainingPage serves a page of a PDF slide to someone who may open the
// training.
func (a *App) trainingPage(c echo.Context) error {
	n, err := strconv.Atoi(c.Param("n"))
	if err != nil {
		return core.NotFound("Page")
	}
	data, ctype, err := a.co(c).TrainingPage(auth.User(c), c.Param("uuid"), c.Param("slide"), n)
	if err != nil {
		return err
	}
	return servePrivateImage(c, ctype, data)
}

func (a *App) lrMine(c echo.Context) error {
	return reply(c)(a.co(c).MyTrainings(auth.User(c)))
}

func (a *App) lrOpen(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).OpenTraining(auth.User(c), in.str("uuid")))
}

func (a *App) lrRecord(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	var ev core.TrainingEvent
	if err := in.decode("event", &ev); err != nil {
		return err
	}
	ev.IP = c.RealIP()
	return reply(c)(a.co(c).RecordTraining(auth.User(c), in.str("uuid"), ev))
}

func (a *App) trProgress(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).GetTrainingProgress(sc, in.str("name")))
}

// trExportProgress downloads where a training's learners stand as CSV.
func (a *App) trExportProgress(c echo.Context, sc core.Scope, in args) error {
	name := in.str("name")
	rows, err := a.co(c).TrainingProgressRows(sc, name)
	if err != nil {
		return err
	}
	h := c.Response().Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="training-`+unsafeFilename.ReplaceAllString(name, "_")+`.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	c.Response().WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.Response())
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return w.Error()
}
