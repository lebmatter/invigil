package web

import (
	"fmt"
	"net/http"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Proctor pages are for proctors and staff. What each sees is decided per
// submission in core: a proctor only ever gets their own candidates.
var proctorRoles = []string{models.RoleProctor, models.RoleManager, models.RoleAdmin}

func (a *App) proctorRoutes(g *echo.Group) {
	proctor := auth.RequireRoles(proctorRoles...)
	g.GET("/proctor", a.pageProctor, proctor)
	g.GET("/proctor-archive", a.pageProctorArchive, proctor)

	p := g.Group("/api/proctor", proctor)
	p.POST("/get_proctor_candidates", a.prCandidates)
	p.POST("/get_latest_messages", a.prLatestMessages)
	p.POST("/proctor_video_list_batch", a.prVideosBatch)
	p.POST("/get_submission_gaze_data", a.onSubmission(a.prGazeData))
}

type proctorPage struct {
	Alert    *pageAlert
	Board    *core.ProctorBoard
	Messages []core.ProctorMessage
}

// pageProctor is the live board: a tile per candidate under way, with
// their chat and warnings.
func (a *App) pageProctor(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	u := auth.User(c)
	board, err := a.co(c).ProctorBoard(u)
	if err != nil {
		return err
	}
	p := proctorPage{Board: board, Messages: board.LatestMessages()}
	if board.Empty() {
		// Nothing to watch now: say what is coming in the next day.
		events, err := a.co(c).ProctorUpcoming(u, 24*time.Hour)
		if err != nil {
			return err
		}
		if n := len(events); n > 0 {
			total := 0
			for _, e := range events {
				total += e.CandidateCount
			}
			s, cs := "s", "s"
			if n == 1 {
				s = ""
			}
			if total == 1 {
				cs = ""
			}
			p.Alert = &pageAlert{
				Title: "Upcoming Proctoring Session" + s,
				Text: fmt.Sprintf("You have %d proctoring session%s scheduled in the next 24 hours with %d assigned candidate%s. "+
					"Please ensure you're prepared and available at the scheduled time.", n, s, total, cs),
			}
		}
	}
	return a.render(c, http.StatusOK, "proctor", p)
}

// pageProctorArchive replays a completed schedule: recordings, chat and
// attention charts of each finished submission.
func (a *App) pageProctorArchive(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	id := c.QueryParam("exam_schedule")
	if id == "" {
		return core.Invalid("Exam schedule is required.")
	}
	archive, err := a.co(c).ProctorArchive(auth.User(c), id)
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "proctor_archive", archive)
}

func (a *App) prCandidates(c echo.Context) error {
	board, err := a.co(c).ProctorBoard(auth.User(c))
	if err != nil {
		return err
	}
	return ok(c, board)
}

func (a *App) prLatestMessages(c echo.Context) error {
	board, err := a.co(c).ProctorBoard(auth.User(c))
	if err != nil {
		return err
	}
	return ok(c, board.LatestMessages())
}

func (a *App) prVideosBatch(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	ids := []string{}
	if in.has("exam_submissions") {
		if err := in.decode("exam_submissions", &ids); err != nil {
			return err
		}
	}
	// since: per submission, the newest chunk the page already has.
	var since map[string]string
	if in.has("since") {
		if err := in.decode("since", &since); err != nil {
			return err
		}
	}
	// now: the server's clock, which names the chunks, for the page's
	// offline check.
	return ok(c, map[string]any{"results": a.co(c).VideosBatch(c.Request().Context(), auth.User(c), ids, since),
		"now": a.co(c).Now().UnixMilli()})
}

func (a *App) prGazeData(c echo.Context, u *models.User, _ args, id string) error {
	g, err := a.co(c).GazeData(u, id)
	if err != nil {
		return err
	}
	return ok(c, g)
}
