package web

import (
	"encoding/csv"
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The partner pages: a partner's view of one of their exams (its hand-picked
// questions) and of one of their schedules (candidates, certificates).
// Staff may open them for any exam or schedule. Every call is scoped: a
// partner only ever reaches what belongs to their own partner.
func (a *App) partnerRoutes(g *echo.Group) {
	who := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	g.GET("/partner", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/studio") }, who)
	g.GET("/partner/exam/:name", a.pagePartnerExam, who)
	g.GET("/partner/schedule/:name", a.pagePartnerSchedule, who)
	g.GET("/partner/export/results", a.ptExportResults, who)

	p := g.Group("/api/partner", who)
	post := func(name string, h studioHandler) { p.POST("/"+name, a.studio(h)) }
	post("get_questions_by_category", a.ptQuestionOptions)
	post("add_question_to_exam", a.ptAddQuestion)
	post("remove_question_from_exam", a.ptRemoveQuestion)
	post("add_candidates", a.ptAddCandidates)
	post("send_certificates", a.ptSendCertificates)
}

type partnerExamPage struct {
	Exam       *models.Exam
	Questions  []models.ExamQuestion
	Categories []models.Category
}

// pagePartnerExam lists an exam's questions and lets them be changed.
func (a *App) pagePartnerExam(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	exam, qs, err := a.co(c).ExamPool(sc, c.Param("name"))
	if err != nil {
		return err
	}
	cats, err := a.co(c).QueryCategories(sc, "", 1000)
	if err != nil {
		return err
	}
	return a.render(c, http.StatusOK, "partner_exam", partnerExamPage{Exam: exam, Questions: qs, Categories: cats})
}

type partnerSchedulePage struct {
	Schedule   *models.Schedule
	Exam       *models.Exam
	Start      string
	Candidates []models.ScheduleCandidate
	Passed     int
	Failed     int
	Pending    int
	// CanAdd is true while the schedule still takes candidates; CanCertify
	// once it is over and the exam gives certificates.
	CanAdd     bool
	CanCertify bool
}

// pagePartnerSchedule shows a schedule's candidates and their results.
func (a *App) pagePartnerSchedule(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	s, err := a.co(c).GetSchedule(sc, c.Param("name"))
	if err != nil {
		return err
	}
	exam, err := a.co(c).GetExam(sc, s.ExamID)
	if err != nil {
		return err
	}
	cands, err := a.co(c).ScheduleCandidates(sc, s.ID)
	if err != nil {
		return err
	}
	p := partnerSchedulePage{Schedule: s, Exam: exam, Candidates: cands,
		Start:      s.StartDateTime.In(a.core.Location()).Format("02 Jan 2006, 15:04"),
		CanAdd:     s.Status != models.StatusCompleted,
		CanCertify: s.Status == models.StatusCompleted && exam.EnableCertification,
	}
	for _, cd := range cands {
		switch cd.ResultStatus {
		case models.ResultPassed:
			p.Passed++
		case models.ResultFailed:
			p.Failed++
		default:
			p.Pending++
		}
	}
	return a.render(c, http.StatusOK, "partner_schedule", p)
}

func (a *App) ptQuestionOptions(c echo.Context, sc core.Scope, in args) error {
	qs, err := a.co(c).ExamPoolOptions(sc, in.str("exam_name"), in.str("category"))
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		out = append(out, map[string]any{"name": q.QuestionID, "question": q.Question, "mark": q.Mark})
	}
	return ok(c, out)
}

func (a *App) ptAddQuestion(c echo.Context, sc core.Scope, in args) error {
	total, err := a.co(c).AddExamQuestion(sc, in.str("exam_name"), in.str("question_name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "total": total})
}

func (a *App) ptRemoveQuestion(c echo.Context, sc core.Scope, in args) error {
	total, err := a.co(c).RemoveExamQuestion(sc, in.str("exam_name"), in.str("question_name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "total": total})
}

// ptAddCandidates registers the listed people on a schedule. The list is
// free text: addresses separated by commas, spaces or new lines.
func (a *App) ptAddCandidates(c echo.Context, sc core.Scope, in args) error {
	emails := core.SplitEmails(in.str("email_list"))
	if len(emails) == 0 {
		return core.Invalid("Enter at least one email address")
	}
	if len(emails) > 2000 {
		return core.Invalid("At most 2000 candidates can be added at once")
	}
	res, err := a.co(c).AddCandidates(sc, in.str("schedule_name"), emails, "")
	if err != nil {
		return err
	}
	return ok(c, res)
}

// ptExportResults downloads a schedule's results as CSV, for the studio's
// schedule menu. Staff get the full export; a partner gets the candidates
// and results of a schedule of their own.
func (a *App) ptExportResults(c echo.Context) error {
	u := auth.User(c)
	schedule := c.QueryParam("schedule")
	var rows [][]string
	if u.IsStaff() {
		var err error
		if rows, err = a.co(c).ExportResults(u, schedule); err != nil {
			return err
		}
	} else {
		sc, err := core.ScopeFor(u)
		if err != nil {
			return err
		}
		if rows, err = a.co(c).ScheduleResultRows(sc, schedule); err != nil {
			return err
		}
	}
	h := c.Response().Header()
	h.Set("Content-Type", "text/csv; charset=utf-8")
	h.Set("Content-Disposition", `attachment; filename="results-`+unsafeFilename.ReplaceAllString(schedule, "_")+`.csv"`)
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	c.Response().WriteHeader(http.StatusOK)
	w := csv.NewWriter(c.Response())
	if err := w.WriteAll(rows); err != nil {
		return err
	}
	return w.Error()
}

func (a *App) ptSendCertificates(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).IssueCertificates(sc, in.str("schedule_name")))
}
