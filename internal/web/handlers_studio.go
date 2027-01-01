package web

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

const draftStudio = "studio"

// studioHandler is a handler that has the caller's tenant scope and the
// call's arguments in hand.
type studioHandler func(c echo.Context, sc core.Scope, a args) error

// studio wraps a handler: the caller must be staff or a partner member,
// and every data access below it goes through their Scope.
func (a *App) studio(h studioHandler) echo.HandlerFunc {
	return func(c echo.Context) error {
		sc, err := core.ScopeFor(auth.User(c))
		if err != nil {
			return err
		}
		in, err := readArgs(c)
		if err != nil {
			return err
		}
		return h(c, sc, in)
	}
}

func (a *App) studioRoutes(g *echo.Group) {
	login := auth.RequireLogin
	// The studio and calendar pages are for those who run exams; anyone
	// else is sent to their dashboard (a candidate on to My exams).
	runs := auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner)
	// The overview is for everyone who runs, proctors or marks exams; it
	// shows each only what they may see.
	g.GET("/studio", a.pageStudioOverview, auth.RequireRoles(models.RoleAdmin, models.RoleManager, models.RolePartner,
		models.RoleProctor, models.RoleEvaluator))
	g.GET("/studio/:section", a.pageStudio, runs)
	g.GET("/calendar", a.pageCalendar, runs)
	// The calendar was a studio section; old links still find it.
	g.GET("/studio/calendar", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/calendar") }, runs)
	g.GET("/uploads/:name", a.serveUpload)
	g.POST("/api/upload", a.studio(a.apiUpload), login)

	s := g.Group("/api/studio", login)
	post := func(name string, h studioHandler) { s.POST("/"+name, a.studio(h)) }

	a.archiveRoutes(post)
	post("get_cached_state", a.stGetDraft)
	post("set_cached_state", a.stSetDraft)
	post("clear_cached_state", a.stClearDraft)

	post("create_category", a.stCreateCategory)
	post("search_categories", a.stSearchCategories)
	post("get_archived_categories", a.stArchivedCategories)
	post("delete_category", a.stDeleteCategory)
	post("set_category_team", a.stSetCategoryTeam)
	post("get_category_questions", a.stCategoryQuestions)
	post("save_questions", a.stSaveQuestions)
	post("import_questions", a.stImportQuestions)
	post("update_question", a.stUpdateQuestion)
	post("delete_question", a.stDeleteQuestion)
	post("get_question_breakdown", a.stQuestionBreakdown)

	post("get_exams", a.stExams)
	post("search_exams", a.stExams)
	post("get_exam_detail", a.stExamDetail)
	post("save_exam", a.stSaveExam)
	post("duplicate_exam", a.stDuplicateExam)
	post("delete_exam", a.stDeleteExam)
	post("import_exam", a.stImportExam)
	s.GET("/export_exam", a.studio(a.stExportExam))

	// An exam's hand-picked questions, where its partner manages them.
	post("get_exam_questions", a.stExamQuestions)
	post("get_exam_question_options", a.stExamQuestionOptions)
	post("add_exam_question", a.stAddExamQuestion)
	post("remove_exam_question", a.stRemoveExamQuestion)

	post("get_exam_schedules", a.stExamSchedules)
	post("get_all_schedules", a.stAllSchedules)
	post("get_ongoing_schedules", a.stOngoingSchedules)
	post("get_conflicting_schedules", a.stConflictingSchedules)
	post("save_schedule", a.stSaveSchedule)
	post("delete_schedule", a.stDeleteSchedule)
	post("get_schedule_candidates", a.stScheduleCandidates)
	post("add_candidates_to_schedule", a.stAddCandidates)
	post("send_certificates", a.stSendCertificates)
	s.GET("/export_results", a.studio(a.stExportResults))
	post("get_schedule_examiners", a.stScheduleExaminers)
	post("set_schedule_examiners", a.stSetScheduleExaminers)
	post("get_schedule_batches", a.stScheduleBatches)
	post("set_schedule_batches", a.stSetScheduleBatches)
	post("search_users", a.stSearchUsers)
	post("search_examiners", a.stSearchExaminers)

	post("get_batches", a.stBatches)
	post("get_batches_with_counts", a.stBatches)
	post("get_batch_users", a.stBatchUsers)
	post("create_batch", a.stCreateBatch)
	post("delete_batch", a.stDeleteBatch)
	post("add_users_to_batch", a.stAddBatchUsers)
	post("create_users_and_add_to_batch", a.stCreateBatchUsers)
	post("import_batch_users", a.stImportBatchUsers)
	post("get_batch_import", a.stBatchImport)
	post("remove_user_from_batch", a.stRemoveBatchUser)

	post("generate_questions", a.stGenerateQuestions)
	post("generate_help_text", a.stGenerateHelpText)
	post("generate_image", a.stGenerateImage)
}

// --- page ------------------------------------------------------------------

// studioSections are the studio's sections, its tabs
// (templates/pages/exam_studio.html).
var studioSections = map[string]bool{"exams": true, "questions": true, "quiz": true, "trainings": true, "batches": true, "certificates": true}

// pageCalendar shows every schedule the caller can see by date. It is for
// the studio's users; the schedules are loaded by studio.get_all_schedules.
func (a *App) pageCalendar(c echo.Context) error {
	if _, err := core.ScopeFor(auth.User(c)); err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "calendar", nil)
}

func (a *App) pageStudio(c echo.Context) error {
	u := auth.User(c)
	sc, err := core.ScopeFor(u)
	if err != nil {
		return err
	}
	section := c.Param("section")
	// Certificate templates are the site's and trainings are for staff, so
	// partners see neither.
	if !studioSections[section] || ((section == "certificates" || section == "trainings") && !sc.Staff()) {
		return c.Redirect(http.StatusFound, "/studio")
	}
	limit := 10
	if !sc.Staff() {
		limit = 20
	}
	cats, err := a.co(c).QueryCategories(sc, "", limit, core.Live)
	if err != nil {
		return err
	}
	// The exam dialog's picker has no search, so it gets every category.
	examCats, err := a.co(c).QueryCategories(sc, "", 0, core.Live)
	if err != nil {
		return err
	}
	exams, err := a.co(c).QueryExams(sc, "", limit, core.Live)
	if err != nil {
		return err
	}
	batches, err := a.co(c).QueryBatches(sc)
	if err != nil {
		return err
	}
	data := map[string]any{
		"categories":           categoryViews(cats),
		"examCategories":       categoryViews(examCats),
		"exams":                exams,
		"batches":              batchViews(batches),
		"aiConfigured":         false,
		"certificateTemplates": []any{},
		"partners":             []any{},
		"currentPartner":       sc.Partner,
		"partnerName":          sc.Partner,
		"section":              section,
	}
	// The teams the caller can put an exam or a category in.
	teams := []string{}
	if sc.All {
		all, err := a.co(c).QueryTeams()
		if err != nil {
			return err
		}
		for _, t := range all {
			teams = append(teams, t.ID)
		}
	} else {
		teams = append(teams, sc.Teams...)
	}
	data["teams"] = teams
	data["isAdmin"] = sc.All
	if sc.Staff() {
		if st, err := a.effectiveSettings(); err == nil {
			data["aiConfigured"] = st.AI != nil && st.AI.APIKey != ""
		}
		tpls, err := a.co(c).CertificateTemplateIDs()
		if err != nil {
			return err
		}
		tv := make([]map[string]string, len(tpls))
		for i, t := range tpls {
			tv[i] = map[string]string{"name": t, "title": t}
		}
		data["certificateTemplates"] = tv
		partners, err := a.co(c).QueryPartners(true)
		if err != nil {
			return err
		}
		pv := make([]map[string]string, len(partners))
		for i, p := range partners {
			pv[i] = map[string]string{"name": p.ID, "partner_name": p.ID}
		}
		data["partners"] = pv
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return a.render(c, http.StatusOK, "exam_studio", data)
}

// --- views -----------------------------------------------------------------

func categoryViews(cats []models.Category) []map[string]any {
	out := make([]map[string]any, len(cats))
	for i, c := range cats {
		out[i] = map[string]any{"name": c.ID, "title": c.ID, "question_count": c.QuestionCount, "team": c.TeamID, "access": c.Access,
			"archived": c.Archived}
	}
	return out
}

func batchViews(batches []models.Batch) []map[string]any {
	out := make([]map[string]any, len(batches))
	for i, b := range batches {
		out[i] = map[string]any{"name": b.ID, "batch_name": b.ID, "description": b.Description, "user_count": b.UserCount}
	}
	return out
}

// questionView is a question in the shape the studio's editor works with:
// options as a list instead of the bank's flat option_1..4 columns.
func questionView(q *models.Question) map[string]any {
	v := map[string]any{
		"name": q.ID, "question": q.Question, "type": q.Type, "category": q.CategoryID,
		"mark": q.Mark, "difficulty": q.Difficulty, "_existing": true,
		"archived": q.Archived, "archived_via": q.ArchivedVia,
		"help_show": q.HelpShow, "help_type": q.HelpType, "help_text": q.HelpText, "help_link": q.HelpLink,
		"help_quiz": q.HelpQuiz, "description_image": q.DescriptionImage, "helper_text_image": q.HelperTextImage,
	}
	if q.Type == models.TypeChoices {
		opts := []map[string]any{}
		text, correct, expl, img := q.Options(), q.Correct(), q.Explanations(), q.OptionImages()
		for i := range text {
			if text[i] == "" {
				continue
			}
			opts = append(opts, map[string]any{"text": text[i], "is_correct": correct[i], "explanation": expl[i], "image": img[i]})
		}
		v["options"] = opts
	} else {
		answers := []string{}
		for _, p := range q.Possibilities() {
			if p != "" {
				answers = append(answers, p)
			}
		}
		v["possible_answers"] = answers
	}
	return v
}

// --- drafts ----------------------------------------------------------------

func (a *App) stGetDraft(c echo.Context, sc core.Scope, _ args) error {
	state, err := a.co(c).GetDraft(sc.UserID, draftStudio)
	if err != nil {
		return err
	}
	if state == nil {
		state = json.RawMessage(`{}`)
	}
	return ok(c, state)
}

func (a *App) stSetDraft(c echo.Context, sc core.Scope, in args) error {
	var state json.RawMessage
	if err := in.decode("state", &state); err != nil {
		return err
	}
	if err := a.co(c).SetDraft(sc.UserID, draftStudio, state); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stClearDraft(c echo.Context, sc core.Scope, _ args) error {
	if err := a.co(c).ClearDraft(sc.UserID, draftStudio); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

// --- categories and questions ----------------------------------------------

func (a *App) stCreateCategory(c echo.Context, sc core.Scope, in args) error {
	var team *string
	if in.has("team") {
		t := in.str("team")
		team = &t
	}
	cat, err := a.co(c).CreateCategory(sc, in.str("title"), team)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": cat.ID, "title": cat.ID, "team": cat.TeamID, "access": models.AccessManage})
}

func (a *App) stSetCategoryTeam(c echo.Context, sc core.Scope, in args) error {
	cat, err := a.co(c).SetCategoryTeam(sc, in.str("name"), in.str("team"))
	if err != nil {
		return err
	}
	return ok(c, categoryViews([]models.Category{*cat})[0])
}

func (a *App) stSearchCategories(c echo.Context, sc core.Scope, in args) error {
	q := in.str("query")
	if len(q) < 2 {
		return ok(c, []any{})
	}
	cats, err := a.co(c).QueryCategories(sc, q, 20, core.Live)
	if err != nil {
		return err
	}
	return ok(c, categoryViews(cats))
}

// stArchivedCategories lists the caller's archived categories, for the
// Questions section's Archived view.
func (a *App) stArchivedCategories(c echo.Context, sc core.Scope, _ args) error {
	cats, err := a.co(c).QueryCategories(sc, "", 0, core.OnlyArchived)
	if err != nil {
		return err
	}
	return ok(c, categoryViews(cats))
}

func (a *App) stDeleteCategory(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).DeleteCategory(sc, in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stCategoryQuestions(c echo.Context, sc core.Scope, in args) error {
	qs, err := a.co(c).CategoryQuestions(sc, in.str("category"))
	if err != nil {
		return err
	}
	out := make([]map[string]any, len(qs))
	for i := range qs {
		out[i] = questionView(&qs[i])
	}
	return ok(c, map[string]any{"questions": out})
}

func (a *App) stSaveQuestions(c echo.Context, sc core.Scope, in args) error {
	var qs []core.QuestionInput
	if err := in.decode("questions", &qs); err != nil {
		return err
	}
	if len(qs) > 200 {
		return core.Invalid("At most 200 questions can be saved at once")
	}
	return ok(c, a.co(c).CreateQuestions(sc, qs))
}

// stImportQuestions adds the questions of a CSV file to a category. The
// columns are those of /static/templates/questions.csv. If any row is wrong
// nothing is saved and the answer lists the rows to fix.
func (a *App) stImportQuestions(c echo.Context, sc core.Scope, in args) error {
	res, err := a.co(c).ImportQuestionsCSV(sc, in.str("category"), in.str("csv"), in.str("filename"))
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) stUpdateQuestion(c echo.Context, sc core.Scope, in args) error {
	var q core.QuestionInput
	if err := in.decode("data", &q); err != nil {
		return err
	}
	if _, err := a.co(c).UpdateQuestion(sc, in.str("name"), q); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stDeleteQuestion(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).DeleteQuestion(sc, in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stQuestionBreakdown(c echo.Context, sc core.Scope, _ args) error {
	out, err := a.co(c).QuestionBreakdown(sc)
	if err != nil {
		return err
	}
	return ok(c, out)
}

// --- exams -----------------------------------------------------------------

func (a *App) stExams(c echo.Context, sc core.Scope, in args) error {
	exams, err := a.co(c).QueryExams(sc, in.str("query"), 20, core.Live)
	if err != nil {
		return err
	}
	return ok(c, exams)
}

func (a *App) stExamDetail(c echo.Context, sc core.Scope, in args) error {
	e, err := a.co(c).GetExam(sc, in.str("name"))
	if err != nil {
		return err
	}
	return ok(c, e)
}

func (a *App) stSaveExam(c echo.Context, sc core.Scope, in args) error {
	var data struct {
		Name string `json:"name"`
		core.ExamInput
	}
	if err := in.decode("data", &data); err != nil {
		return err
	}
	e, err := a.co(c).SaveExam(sc, strings.TrimSpace(data.Name), data.ExamInput)
	if err != nil {
		return err
	}
	return ok(c, e)
}

func (a *App) stDuplicateExam(c echo.Context, sc core.Scope, in args) error {
	e, err := a.co(c).DuplicateExam(sc, in.str("name"))
	if err != nil {
		return err
	}
	return ok(c, e)
}

func (a *App) stDeleteExam(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).DeleteExam(sc, in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stExportExam(c echo.Context, sc core.Scope, in args) error {
	exp, err := a.co(c).ExportExam(sc, in.str("name"))
	if err != nil {
		return err
	}
	c.Response().Header().Set(echo.HeaderContentDisposition,
		fmt.Sprintf(`attachment; filename="%s.json"`, core.Slug(in.str("name"))))
	return c.JSON(http.StatusOK, exp)
}

func (a *App) stImportExam(c echo.Context, sc core.Scope, in args) error {
	// The file's text, as the page reads it with FileReader.
	var text string
	if err := json.Unmarshal(in["json_text"], &text); err != nil || text == "" {
		return core.Invalid("Choose an exam export file to import")
	}
	e, err := a.co(c).ImportExam(sc, []byte(text), in.str("filename"))
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"name": e.ID, "title": e.Title})
}

// --- hand-picked questions ------------------------------------------------

// The studio's Questions dialog of an exam whose partner manages its
// questions. Staff may open it for any exam; a partner only for their own
// exams that say so (core.poolExam).

func (a *App) stExamQuestions(c echo.Context, sc core.Scope, in args) error {
	_, qs, err := a.co(c).ExamPool(sc, in.str("exam"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"questions": qs, "total": len(qs)})
}

func (a *App) stExamQuestionOptions(c echo.Context, sc core.Scope, in args) error {
	qs, err := a.co(c).ExamPoolOptions(sc, in.str("exam"), in.str("category"))
	if err != nil {
		return err
	}
	out := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		out = append(out, map[string]any{"name": q.QuestionID, "question": q.Question, "mark": q.Mark})
	}
	return ok(c, out)
}

func (a *App) stAddExamQuestion(c echo.Context, sc core.Scope, in args) error {
	total, err := a.co(c).AddExamQuestion(sc, in.str("exam"), in.str("question"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"total": total})
}

func (a *App) stRemoveExamQuestion(c echo.Context, sc core.Scope, in args) error {
	total, err := a.co(c).RemoveExamQuestion(sc, in.str("exam"), in.str("question"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"total": total})
}

// --- schedules -------------------------------------------------------------

func (a *App) stExamSchedules(c echo.Context, sc core.Scope, in args) error {
	if _, err := a.co(c).ViewExam(sc, in.str("exam")); err != nil {
		return err
	}
	list, err := a.co(c).ViewSchedules(sc, in.str("exam"))
	if err != nil {
		return err
	}
	// Newest first in the exam's own list.
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return ok(c, list)
}

func (a *App) stAllSchedules(c echo.Context, sc core.Scope, _ args) error {
	list, err := a.co(c).QuerySchedules(sc, "")
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stOngoingSchedules(c echo.Context, sc core.Scope, _ args) error {
	list, err := a.co(c).OngoingSchedules(sc)
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stConflictingSchedules(c echo.Context, sc core.Scope, in args) error {
	start, err := a.core.ParseTime(in.str("start_date_time"))
	if err != nil {
		return err
	}
	mins, err := in.int("duration_minutes", 0)
	if err != nil {
		return err
	}
	list, err := a.co(c).ConflictingSchedules(sc, start, mins, in.str("exclude_schedule"))
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stSaveSchedule(c echo.Context, sc core.Scope, in args) error {
	var data core.ScheduleInput
	if err := in.decode("data", &data); err != nil {
		return err
	}
	s, err := a.co(c).SaveSchedule(sc, data)
	if err != nil {
		return err
	}
	return ok(c, s)
}

func (a *App) stDeleteSchedule(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).DeleteSchedule(sc, in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stScheduleCandidates(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).ScheduleCandidates(sc, in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stAddCandidates(c echo.Context, sc core.Scope, in args) error {
	emails := in.list("emails")
	if len(emails) > 2000 {
		return core.Invalid("At most 2000 candidates can be added at once")
	}
	res, err := a.co(c).AddCandidates(sc, in.str("schedule_name"), emails, in.str("batch_name"))
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) stSendCertificates(c echo.Context, sc core.Scope, in args) error {
	return reply(c)(a.co(c).IssueCertificates(sc, in.str("schedule")))
}

// stExportResults downloads a schedule's results as CSV. Staff get the full
// export; a partner gets the candidates and results of a schedule of their
// own, nothing about proctoring.
func (a *App) stExportResults(c echo.Context, sc core.Scope, in args) error {
	schedule := in.str("schedule")
	var rows [][]string
	var err error
	if sc.Staff() {
		rows, err = a.co(c).ExportResults(auth.User(c), schedule)
	} else {
		rows, err = a.co(c).ScheduleResultRows(sc, schedule)
	}
	if err != nil {
		return err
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

func (a *App) stScheduleExaminers(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).ScheduleExaminers(sc, in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stSetScheduleExaminers(c echo.Context, sc core.Scope, in args) error {
	var examiners []core.ExaminerInput
	if err := in.decode("examiners", &examiners); err != nil {
		return err
	}
	list, err := a.co(c).SetScheduleExaminers(sc, in.str("schedule"), examiners)
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stScheduleBatches(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).ScheduleBatches(sc, in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) stSetScheduleBatches(c echo.Context, sc core.Scope, in args) error {
	var batches []string
	if err := in.decode("batches", &batches); err != nil {
		return err
	}
	res, err := a.co(c).SetScheduleBatches(sc, in.str("schedule"), batches)
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) stSearchUsers(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).SearchCandidates(sc, in.str("query"), 20)
	if err != nil {
		return err
	}
	return ok(c, list)
}

// stSearchExaminers finds any enabled user to make an examiner. Staff
// only: it searches the whole user list.
func (a *App) stSearchExaminers(c echo.Context, sc core.Scope, in args) error {
	if !sc.Staff() {
		return core.Forbidden("")
	}
	q := in.str("query")
	out := []models.UserRef{}
	if len(q) < 2 {
		return ok(c, out)
	}
	users, _, err := a.co(c).QueryUsers(q, "", 0, 20)
	if err != nil {
		return err
	}
	for _, u := range users {
		if u.Enabled {
			out = append(out, models.UserRef{ID: u.ID, Name: u.Email, FullName: u.FullName})
		}
	}
	return ok(c, out)
}

// --- batches ---------------------------------------------------------------

func (a *App) stBatches(c echo.Context, sc core.Scope, _ args) error {
	list, err := a.co(c).QueryBatches(sc)
	if err != nil {
		return err
	}
	return ok(c, batchViews(list))
}

func (a *App) stBatchUsers(c echo.Context, sc core.Scope, in args) error {
	list, err := a.co(c).BatchUsers(sc, in.str("batch_name"))
	if err != nil {
		return err
	}
	out := make([]map[string]any, len(list))
	for i, u := range list {
		out[i] = map[string]any{"batch_user_name": u.Email, "candidate": u.Email, "full_name": u.FullName, "enabled": u.Enabled}
	}
	return ok(c, out)
}

func (a *App) stCreateBatch(c echo.Context, sc core.Scope, in args) error {
	b, err := a.co(c).CreateBatch(sc, in.str("batch_name"), in.str("description"))
	if err != nil {
		return err
	}
	return ok(c, batchViews([]models.Batch{*b})[0])
}

func (a *App) stDeleteBatch(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).DeleteBatch(sc, in.str("batch_name")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

func (a *App) stAddBatchUsers(c echo.Context, sc core.Scope, in args) error {
	emails := in.list("emails")
	if len(emails) > 2000 {
		return core.Invalid("At most 2000 users can be added at once")
	}
	res, err := a.co(c).AddBatchUsers(sc, in.str("batch_name"), emails)
	if err != nil {
		return err
	}
	return ok(c, res)
}

func (a *App) stCreateBatchUsers(c echo.Context, sc core.Scope, in args) error {
	var rows []core.NewBatchUser
	if err := in.decode("users_data", &rows); err != nil {
		return err
	}
	res, err := a.co(c).CreateBatchUsers(sc, in.str("batch_name"), rows)
	if err != nil {
		return err
	}
	return ok(c, res)
}

// stImportBatchUsers queues a CSV of users for a batch and answers with the
// import, which the page then follows with get_batch_import. The first row
// names the columns: email and first_name are required, last_name is
// optional. The accounts are created in the background.
func (a *App) stImportBatchUsers(c echo.Context, sc core.Scope, in args) error {
	imp, err := a.co(c).StartBatchImport(sc, in.str("batch_name"), in.str("csv"), in.str("filename"))
	if err != nil {
		return err
	}
	a.lo.Printf("studio: user %d queued import %d of %d users into a batch", sc.UserID, imp.ID, imp.Total)
	return ok(c, imp)
}

// stBatchImport reports on an import into a batch: the one named by "id", or
// the batch's latest. With no import yet it answers null.
func (a *App) stBatchImport(c echo.Context, sc core.Scope, in args) error {
	id, err := in.int("id", 0)
	if err != nil {
		return err
	}
	imp, err := a.co(c).GetBatchImport(sc, in.str("batch_name"), int64(id))
	if err != nil {
		if id == 0 && core.ErrCode(err) == http.StatusNotFound && a.batchExists(sc, in.str("batch_name")) {
			return ok(c, nil)
		}
		return err
	}
	return ok(c, imp)
}

// batchExists reports whether the caller may access the batch.
func (a *App) batchExists(sc core.Scope, batch string) bool {
	_, err := a.core.GetBatch(sc, batch)
	return err == nil
}

func (a *App) stRemoveBatchUser(c echo.Context, sc core.Scope, in args) error {
	if err := a.co(c).RemoveBatchUser(sc, in.str("batch_name"), in.str("email")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"success": true})
}

// --- uploads ---------------------------------------------------------------

// apiUpload stores an image sent as the multipart field "file".
func (a *App) apiUpload(c echo.Context, sc core.Scope, _ args) error {
	if !a.co(c).Limiter().Allow(fmt.Sprintf("upload:%d", sc.UserID), 300, time.Hour) {
		return core.TooMany()
	}
	fh, err := c.FormFile("file")
	if err != nil {
		return core.Invalid("Choose an image to upload")
	}
	f, err := fh.Open()
	if err != nil {
		return core.Invalid("Could not read the uploaded file")
	}
	defer f.Close()
	data, err := core.ReadUpload(f)
	if err != nil {
		return core.Invalid("Could not read the uploaded file")
	}
	url, err := a.co(c).SaveUpload(sc.UserID, data)
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"file_url": url, "file_name": strings.TrimPrefix(url, core.UploadPrefix)})
}

// serveUpload serves an uploaded image. Names are unguessable and images
// appear on public pages, so no login is needed. Only image types are ever
// stored; the headers stop a browser from treating one as a document.
func (a *App) serveUpload(c echo.Context) error {
	data, ctype, err := a.co(c).GetUpload(c.Param("name"))
	if err != nil {
		return err
	}
	h := c.Response().Header()
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set(echo.HeaderContentDisposition, "inline")
	return c.Blob(http.StatusOK, ctype, data)
}

// --- AI --------------------------------------------------------------------

// aiGate allows AI calls for staff only, and limits how many a user can
// make, since each one costs money at the provider.
func (a *App) aiGate(sc core.Scope) (client *ai.Client, text, image string, err error) {
	if !sc.Staff() {
		return nil, "", "", core.Forbidden("")
	}
	if !a.core.Limiter().Allow(fmt.Sprintf("ai:%d", sc.UserID), 60, time.Hour) {
		return nil, "", "", core.TooMany()
	}
	st, err := a.effectiveSettings()
	if err != nil {
		return nil, "", "", err
	}
	client, err = ai.New(a.aiConfigFromSettings(st))
	if err != nil {
		return nil, "", "", err
	}
	return client, st.DefaultTextModel, st.DefaultImageModel, nil
}

func (a *App) stGenerateQuestions(c echo.Context, sc core.Scope, in args) error {
	client, model, _, err := a.aiGate(sc)
	if err != nil {
		return err
	}
	count, err := in.int("count", 0)
	if err != nil {
		return err
	}
	mark, err := in.int("mark", 1)
	if err != nil {
		return err
	}
	if _, err := a.co(c).GetCategory(sc, in.str("category")); err != nil {
		return err
	}
	qs, err := client.GenerateQuestions(c.Request().Context(), model, ai.QuestionsRequest{
		Category: in.str("category"), Count: count, Difficulty: in.str("difficulty"),
		QuestionType: in.str("question_type"), Prompt: in.str("prompt"), FileContent: in.str("file_content"), Mark: mark,
	})
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"questions": qs})
}

func (a *App) stGenerateHelpText(c echo.Context, sc core.Scope, in args) error {
	client, model, _, err := a.aiGate(sc)
	if err != nil {
		return err
	}
	req := ai.HelpTextRequest{
		Question: in.str("question"), QuestionType: in.str("question_type"),
		Category: in.str("category"), TextSize: in.str("text_size"),
	}
	if in.has("options") {
		if err := in.decode("options", &req.Options); err != nil {
			return err
		}
	}
	if in.has("possible_answers") {
		if err := in.decode("possible_answers", &req.PossibleAnswers); err != nil {
			return err
		}
	}
	text, err := client.GenerateHelpText(c.Request().Context(), model, req)
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"help_text": text})
}

func (a *App) stGenerateImage(c echo.Context, sc core.Scope, in args) error {
	client, _, model, err := a.aiGate(sc)
	if err != nil {
		return err
	}
	img, err := client.GenerateImage(c.Request().Context(), model, in.str("prompt"), in.str("style"))
	if err != nil {
		return err
	}
	url, err := a.co(c).SaveUpload(sc.UserID, img)
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"file_url": url})
}
