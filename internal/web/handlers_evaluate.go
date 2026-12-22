package web

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The evaluation pages are for evaluators and staff. Which papers each may
// mark is decided per submission in core.
var evaluatorRoles = []string{models.RoleEvaluator, models.RoleManager, models.RoleAdmin}

func (a *App) evaluateRoutes(g *echo.Group) {
	evaluator := auth.RequireRoles(evaluatorRoles...)
	g.GET("/evaluate", a.pageEvaluate, evaluator)

	e := g.Group("/api/evaluate", evaluator)
	e.POST("/get_submission_details", a.evAnswers)
	e.POST("/save_marks", a.evSaveMarks)
	e.POST("/finish_evaluation", a.evFinish)
}

type evaluatePage struct {
	Alert   *pageAlert
	Pending []core.EvalItem
}

// pageEvaluate lists the papers waiting for this evaluator and lets them
// mark each written answer.
func (a *App) pageEvaluate(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	pending, err := a.co(c).EvaluatorPending(auth.User(c))
	if err != nil {
		return err
	}
	p := evaluatePage{Pending: pending}
	if len(pending) == 0 {
		p.Alert = &pageAlert{
			Title: "No evaluations pending",
			Text:  "There are currently no exam submissions assigned to you for evaluation.",
		}
	}
	return a.render(c, http.StatusOK, "evaluate", p)
}

// evArgs reads a call's arguments and its submission_id.
func evArgs(c echo.Context) (args, string, error) {
	in, err := readArgs(c)
	if err != nil {
		return nil, "", err
	}
	id := in.str("submission_id")
	if id == "" {
		return nil, "", core.Invalid("Missing submission_id")
	}
	return in, id, nil
}

func (a *App) evAnswers(c echo.Context) error {
	_, id, err := evArgs(c)
	if err != nil {
		return err
	}
	answers, err := a.co(c).EvaluationAnswers(auth.User(c), id)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "answers": answers})
}

func (a *App) evSaveMarks(c echo.Context) error {
	in, id, err := evArgs(c)
	if err != nil {
		return err
	}
	if !in.has("marks") || in.str("marks") == "" {
		return core.Invalid("Marks are required")
	}
	var marks core.FlexFloat
	if err := in.decode("marks", &marks); err != nil {
		return core.Invalid("Marks must be a valid number")
	}
	score, err := a.co(c).SaveMarks(auth.User(c), id, in.str("question_id"), float64(marks), in.str("feedback"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{
		"success": true, "message": "Marks saved successfully",
		"total_marks": score.TotalMarks, "evaluation_status": score.EvaluationStatus,
	})
}

func (a *App) evFinish(c echo.Context) error {
	_, id, err := evArgs(c)
	if err != nil {
		return err
	}
	if _, err := a.co(c).FinishEvaluation(auth.User(c), id); err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "message": "Evaluation marked as finished successfully"})
}
