package web

import (
	"net/http"
	"net/url"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/realtime"
)

// Quick quizzes. The player's side is open to guests: a quiz is entered
// with its PIN (or a login, for "Auth" quizzes) and played with the token
// handed out on joining. Hosting and authoring need an account.
func (a *App) quizRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.GET("/quiz/:uuid", a.pageQuiz)
	g.GET("/quiz/:uuid/leaderboard", a.pageQuiz)
	g.GET("/quiz/:uuid/host", a.pageQuizHost, login)
	g.GET("/api/events/quiz/:uuid", a.apiQuizEvents)

	// Guests and members alike.
	q := g.Group("/api/quiz")
	q.POST("/get_quiz_info", a.qzInfo)
	q.POST("/join_quiz", a.qzJoin)
	q.POST("/submit_answer", a.qzAnswer)
	q.POST("/finish_quiz", a.qzFinish)
	q.POST("/get_quiz_results", a.qzResults)
	q.POST("/get_leaderboard", a.qzLeaderboard)
	q.POST("/get_live_state", a.qzLiveState)

	// The host. Who may host which quiz is decided per quiz.
	q.POST("/host_start_quiz", a.qzHostStart, login)
	q.POST("/host_next_question", a.qzHostNext, login)
	q.POST("/host_show_leaderboard", a.qzHostBoard, login)
	q.POST("/host_end_quiz", a.qzHostEnd, login)
	q.POST("/host_restart_quiz", a.qzHostRestart, login)
	q.POST("/get_live_participants", a.qzParticipants, login)

	// Authoring: the studio's Quick Quiz tab.
	s := g.Group("/api/quizstudio", login)
	post := func(name string, h studioHandler) { s.POST("/"+name, a.studio(h)) }
	post("get_quiz_list", a.qsList)
	post("get_quiz_detail", a.qsDetail)
	post("save_quiz", a.qsSave)
	post("delete_quiz", a.qsArchive)
	post("duplicate_quiz", a.qsDuplicate)
	post("generate_quiz_questions", a.qsGenerate)
	post("get_question_categories", a.qsCategories)
	post("import_from_question_bank", a.qsImport)
	post("get_quiz_submissions", a.qsSubmissions)
	post("get_quiz_analytics", a.qsAnalytics)
}

type quizPage struct {
	ShortUUID     string `json:"shortUuid"`
	IsHost        bool   `json:"isHost"`
	IsLeaderboard bool   `json:"isLeaderboard"`
}

// pageQuiz is where a quiz link lands: the join screen, or the public
// leaderboard. A quiz for members sends a guest to log in first.
func (a *App) pageQuiz(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	uuid := c.Param("uuid")
	board := c.Path() == "/quiz/:uuid/leaderboard"
	access, err := a.co(c).QuizAccess(uuid)
	if err != nil {
		return err
	}
	if !board && access == core.QuizAccessAuth && auth.User(c) == nil {
		return c.Redirect(http.StatusFound, "/login?redirect-to="+url.QueryEscape(c.Request().URL.RequestURI()))
	}
	return a.render(c, http.StatusOK, "quiz", quizPage{ShortUUID: uuid, IsLeaderboard: board})
}

// pageQuizHost is the host's screen.
func (a *App) pageQuizHost(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	uuid := c.Param("uuid")
	can, err := a.co(c).CanHostQuiz(auth.User(c), uuid)
	if err != nil {
		return err
	}
	if !can {
		return core.Forbidden("You are not authorized to host this quiz")
	}
	return a.render(c, http.StatusOK, "quiz", quizPage{ShortUUID: uuid, IsHost: true})
}

// apiQuizEvents is a quiz's event stream: questions, standings, the end.
// Anyone with the link may listen; nothing secret is sent on it.
func (a *App) apiQuizEvents(c echo.Context) error {
	if a.cfg.Hub == nil {
		return echo.NewHTTPError(http.StatusServiceUnavailable, "Realtime updates are not available")
	}
	uuid := c.Param("uuid")
	if _, err := a.co(c).QuizAccess(uuid); err != nil {
		return err
	}
	// Room for a full quiz and its hosts. Anyone beyond that falls back
	// to polling.
	sub := a.cfg.Hub.Subscribe(realtime.QuizTopic(uuid), core.MaxQuizParticipants+20)
	if sub == nil {
		return core.TooMany()
	}
	defer a.cfg.Hub.Unsubscribe(sub)
	return a.stream(c, sub)
}

// --- playing ---------------------------------------------------------------

func (a *App) qzInfo(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QuizInfo(auth.User(c), in.str("short_uuid")))
}

func (a *App) qzJoin(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).JoinQuiz(auth.User(c), in.str("short_uuid"), in.str("participant_name"), in.str("pin"), clientIP(c)))
}

func (a *App) qzAnswer(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	idx, err := in.int("question_idx", -1)
	if err != nil {
		return err
	}
	selected, err := in.int("selected_option", 0)
	if err != nil {
		return err
	}
	ms, err := in.int("time_taken_ms", 0)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).SubmitQuizAnswer(in.str("submission_id"), idx, selected, ms))
}

func (a *App) qzFinish(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).FinishQuiz(in.str("submission_id")); err != nil {
		return err
	}
	return ok(c, map[string]any{"status": core.QuizSubCompleted})
}

func (a *App) qzResults(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QuizResults(in.str("submission_id")))
}

func (a *App) qzLeaderboard(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	board, err := a.co(c).QuizLeaderboard(in.str("short_uuid"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"leaderboard": board})
}

func (a *App) qzLiveState(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QuizLiveState(in.str("submission_id")))
}

// --- hosting ---------------------------------------------------------------

func (a *App) qzHostStart(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).HostStartQuiz(auth.User(c), in.str("short_uuid")))
}

func (a *App) qzHostNext(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	idx, err := in.int("question_idx", -1)
	if err != nil {
		return err
	}
	if err := a.co(c).HostNextQuestion(auth.User(c), in.str("short_uuid"), idx); err != nil {
		return err
	}
	return ok(c, map[string]any{"question_idx": idx})
}

func (a *App) qzHostBoard(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	board, err := a.co(c).HostShowLeaderboard(auth.User(c), in.str("short_uuid"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"leaderboard": board})
}

func (a *App) qzHostEnd(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	board, err := a.co(c).HostEndQuiz(auth.User(c), in.str("short_uuid"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"leaderboard": board})
}

func (a *App) qzHostRestart(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).HostRestartQuiz(auth.User(c), in.str("short_uuid")); err != nil {
		return err
	}
	return ok(c, map[string]any{"restarted": true})
}

func (a *App) qzParticipants(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).QuizParticipants(auth.User(c), in.str("short_uuid")))
}

// --- authoring -------------------------------------------------------------

// qsList lists the live quizzes: the studio shows no archived records.
func (a *App) qsList(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).Quizzes(sc, core.Live)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"quizzes": list})
}

func (a *App) qsDetail(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).GetQuiz(sc, in.str("name")))
}

func (a *App) qsSave(c echo.Context, sc core.Scope, in args) error {
	var data core.QuizInput
	if err := in.decode("data", &data); err != nil {
		return err
	}
	q, err := a.co(c).SaveQuiz(sc, data)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": q.ID, "short_uuid": q.ShortUUID})
}

func (a *App) qsArchive(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).ArchiveQuiz(sc, in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]any{"ok": true})
}

func (a *App) qsDuplicate(c echo.Context, sc core.Scope, in args) error {
	q, err := a.co(c).DuplicateQuiz(sc, in.str("name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": q.ID})
}

// qsGenerate drafts questions with the AI provider. Staff only, and
// rationed, like the studio's other AI calls.
func (a *App) qsGenerate(c echo.Context, sc core.Scope, in args) error {
	client, model, _, err := a.aiGate(sc)
	if err != nil {
		return err
	}
	count, err := in.int("count", 0)
	if err != nil {
		return err
	}
	tone := in.str("tone")
	if tone == "" {
		tone = "fun"
	}
	qs, err := client.GenerateQuizQuestions(c.Request().Context(), model, in.str("topic"), count, tone)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"questions": qs})
}

func (a *App) qsCategories(c echo.Context, sc core.Scope, in args) error {
	cats, err := a.co(c).QueryCategories(sc, "", 500, core.Live)
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(cats))
	for _, cat := range cats {
		// A category is named by its title.
		out = append(out, map[string]any{"name": cat.ID, "title": cat.ID})
	}
	return ok(c, map[string]any{"categories": out})
}

func (a *App) qsImport(c echo.Context, sc core.Scope, in args) error {
	count, err := in.int("count", 10)
	if err != nil {
		return err
	}
	qs, err := a.co(c).ImportQuizQuestions(sc, in.str("category"), count)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"questions": qs})
}

func (a *App) qsSubmissions(c echo.Context, sc core.Scope, in args) error {
	subs, err := a.co(c).QuizSubmissions(sc, in.str("quiz_name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"submissions": subs})
}

func (a *App) qsAnalytics(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).QuizAnalytics(sc, in.str("quiz_name")))
}
