package web

import (
	"net/http"
	"regexp"
	"strings"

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
	g.GET("/partner", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/exam-studio") }, who)
	g.GET("/partner/exam/:name", a.pagePartnerExam, who)
	g.GET("/partner/schedule/:name", a.pagePartnerSchedule, who)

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
	exam, qs, err := a.core.ExamPool(sc, c.Param("name"))
	if err != nil {
		return err
	}
	cats, err := a.core.QueryCategories(sc, "", 1000)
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
	s, err := a.core.GetSchedule(sc, c.Param("name"))
	if err != nil {
		return err
	}
	exam, err := a.core.GetExam(sc, s.ExamID)
	if err != nil {
		return err
	}
	cands, err := a.core.ScheduleCandidates(sc, s.ID)
	if err != nil {
		return err
	}
	p := partnerSchedulePage{Schedule: s, Exam: exam, Candidates: cands,
		Start:      s.StartDateTime.Local().Format("02 Jan 2006, 15:04"),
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
	qs, err := a.core.ExamPoolOptions(sc, in.str("exam_name"), in.str("category"))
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
	total, err := a.core.AddExamQuestion(sc, in.str("exam_name"), in.str("question_name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "total": total})
}

func (a *App) ptRemoveQuestion(c echo.Context, sc core.Scope, in args) error {
	total, err := a.core.RemoveExamQuestion(sc, in.str("exam_name"), in.str("question_name"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"success": true, "total": total})
}

var emailSplitRe = regexp.MustCompile(`[\s,;]+`)

// ptAddCandidates registers the listed people on a schedule. The list is
// free text: addresses separated by commas, spaces or new lines.
func (a *App) ptAddCandidates(c echo.Context, sc core.Scope, in args) error {
	var emails []string
	for _, e := range emailSplitRe.Split(in.str("email_list"), -1) {
		if e = strings.TrimSpace(e); e != "" {
			emails = append(emails, e)
		}
	}
	if len(emails) == 0 {
		return core.Invalid("Enter at least one email address")
	}
	if len(emails) > 2000 {
		return core.Invalid("At most 2000 candidates can be added at once")
	}
	res, err := a.core.AddCandidates(sc, in.str("schedule_name"), emails, "")
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) ptSendCertificates(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.core.IssueCertificates(sc, in.str("schedule_name")))
}
