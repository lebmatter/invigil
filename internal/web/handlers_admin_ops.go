package web

import (
	"encoding/csv"
	"net/http"
	"regexp"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
)

// Schedules, submissions and payments of the admin page.
// Messages, recordings and screenshots of a submission come from the
// submission API.
func (a *App) adminOpsRoutes(staff *echo.Group, pages *echo.Group, guard echo.MiddlewareFunc) {
	staff.POST("/get_payments", a.adPayments)
	staff.POST("/get_payment", a.adPayment)
	staff.POST("/get_submissions", a.adSubmissions)
	staff.POST("/get_submission", a.adSubmission)
	staff.POST("/set_extra_time", a.adExtraTime)
	staff.POST("/reassign_submission", a.adReassign)
	staff.POST("/get_schedules", a.adSchedules)
	staff.POST("/get_schedule_board", a.adScheduleBoard)
	staff.POST("/terminate_schedule", a.adTerminateSchedule)
	staff.POST("/recompute_schedule", a.adRecomputeSchedule)
	staff.POST("/add_candidates", a.adAddCandidates)
	pages.GET("/admin/export/results", a.adExportResults, guard)
	pages.GET("/admin/export/answers", a.adExportAnswers, guard)
}

// adPayments is the read-only ledger of payment orders.
func (a *App) adPayments(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	candidate, err := in.int("candidate", 0)
	if err != nil || candidate < 0 {
		return core.Invalid("Unknown candidate")
	}
	list, total, err := a.co(c).QueryPayments(auth.User(c), core.PaymentFilter{
		Search: in.str("search"), Status: in.str("status"), Schedule: in.str("schedule"), Candidate: int64(candidate), Sort: p.Sort,
	}, p.offset(), p.Size)
	if err != nil {
		return err
	}
	return p.reply(c, "payments", list, total)
}

// adPayment is one payment order, for its page.
func (a *App) adPayment(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	pay, err := a.co(c).GetPayment(auth.User(c), in.str("payment"))
	if err != nil {
		return err
	}
	return ok(c, pay)
}

func (a *App) adSubmissions(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	candidate, err := in.int("candidate", 0)
	if err != nil || candidate < 0 {
		return core.Invalid("Unknown candidate")
	}
	list, total, err := a.co(c).QuerySubmissions(auth.User(c), core.SubmissionFilter{
		Search: in.str("search"), Status: in.str("status"), Schedule: in.str("schedule"), Candidate: int64(candidate),
		Archived: core.ArchiveFilterOf(in.str("archived")), Sort: p.Sort, Offset: p.offset(), Limit: p.Size,
	})
	if err != nil {
		return err
	}
	// How many are archived, of this candidate's (or everyone's).
	_, archived, err := a.co(c).QuerySubmissions(auth.User(c), core.SubmissionFilter{
		Candidate: int64(candidate), Archived: core.OnlyArchived, Limit: 1,
	})
	if err != nil {
		return err
	}
	return p.replyArchived(c, "submissions", list, total, archived)
}

func (a *App) adSubmission(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	d, err := a.co(c).SubmissionDetail(auth.User(c), in.str("submission"))
	if err != nil {
		return err
	}
	return ok(c, d)
}

func (a *App) adExtraTime(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if !in.has("minutes") {
		return core.Invalid("minutes is required")
	}
	minutes, err := in.int("minutes", 0)
	if err != nil {
		return err
	}
	sub, err := a.co(c).GrantExtraTime(auth.User(c), in.str("submission"), minutes)
	if err != nil {
		return err
	}
	return ok(c, sub)
}

func (a *App) adReassign(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	proctor, evaluator := in.str("proctor"), in.str("evaluator")
	if proctor == "" && evaluator == "" {
		return core.Invalid("Choose a proctor or an evaluator")
	}
	sub, err := a.co(c).Reassign(sc, in.str("submission"), proctor, evaluator)
	if err != nil {
		return err
	}
	return ok(c, sub)
}

func (a *App) adSchedules(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	// Every schedule, the archived ones with their flag: the page shows
	// them apart.
	list, err := a.co(c).QuerySchedulesIn(sc, "", core.WithArchived)
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) adScheduleBoard(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	b, err := a.co(c).ScheduleBoard(auth.User(c), in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, b)
}

func (a *App) adTerminateSchedule(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	n, err := a.co(c).TerminateSchedule(auth.User(c), in.str("schedule"), in.str("confirm"))
	if err != nil {
		return err
	}
	a.lo.Printf("admin: user %d terminated %d open submissions of schedule %q", auth.User(c).ID, n, in.str("schedule"))
	return ok(c, map[string]any{"terminated": n})
}

func (a *App) adRecomputeSchedule(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	n, err := a.co(c).RecomputeSchedule(auth.User(c), in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"updated": n})
}

func (a *App) adAddCandidates(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	emails := in.list("emails")
	if len(emails) == 0 {
		return core.Invalid("Enter at least one email address")
	}
	if len(emails) > 1000 {
		return core.Invalid("Add at most 1000 candidates at a time")
	}
	res, err := a.co(c).AddCandidates(sc, in.str("schedule"), emails, "")
	if err != nil {
		return err
	}
	return ok(c, res)
}

var unsafeFilename = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

// adExportResults downloads a schedule's results as CSV.
func (a *App) adExportResults(c echo.Context) error {
	schedule := c.QueryParam("schedule")
	rows, err := a.co(c).ExportResults(auth.User(c), schedule)
	if err != nil {
		return err
	}
	return sendCSV(c, "results-"+schedule, rows)
}

// adExportAnswers downloads every answer given in a schedule as CSV.
func (a *App) adExportAnswers(c echo.Context) error {
	schedule := c.QueryParam("schedule")
	rows, err := a.co(c).ExportAnswers(auth.User(c), schedule)
	if err != nil {
		return err
	}
	a.lo.Printf("admin: user %d exported the answers of schedule %q", auth.User(c).ID, schedule)
	return sendCSV(c, "answers-"+schedule, rows)
}

// sendCSV writes rows as a CSV attachment that is never cached.
func sendCSV(c echo.Context, name string, rows [][]string) error {
	name = unsafeFilename.ReplaceAllString(name, "_")
	h := c.Response().Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	c.Response().WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.Response())
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return w.Error()
}
