package web

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The admin page replaces the old desk: schedules, submissions, accounts,
// site settings and email wording. The page and every call behind it are
// for admins only; managers and partners work in the studio.
func (a *App) adminRoutes(g *echo.Group) {
	admin := auth.RequireRoles(models.RoleAdmin)

	g.GET("/admin", a.pageAdmin, admin)
	g.GET("/admin/:tab", a.pageAdmin, admin)
	g.GET("/admin/:tab/:item", a.pageAdmin, admin)
	g.GET("/admin/:tab/:item/:view", a.pageAdmin, admin)

	o := g.Group("/api/admin", admin)
	o.POST("/get_partners", a.adPartners)
	o.POST("/save_partner", a.adSavePartner)
	o.POST("/delete_partner", a.adDeletePartner)
	o.POST("/get_partner_users", a.adPartnerUsers)
	o.POST("/add_partner_user", a.adAddPartnerUser)
	o.POST("/remove_partner_user", a.adRemovePartnerUser)
	o.POST("/get_teams", a.adTeams)
	o.POST("/save_team", a.adSaveTeam)
	o.POST("/delete_team", a.adDeleteTeam)
	o.POST("/get_team_managers", a.adTeamManagers)
	o.POST("/add_team_manager", a.adAddTeamManager)
	o.POST("/remove_team_manager", a.adRemoveTeamManager)
	a.adminTokenRoutes(o)
	a.adminOpsRoutes(o, g, admin)

	o.POST("/get_exams", a.adExams)
	a.archiveRoutes(func(name string, h studioHandler) { o.POST("/"+name, a.studio(h)) })
	o.POST("/get_exam_options", a.adExamOptions)
	o.POST("/get_categories", a.adCategories)
	o.POST("/get_category", a.adCategory)
	o.POST("/save_category", a.adSaveCategory)
	o.POST("/get_questions", a.adQuestions)
	o.POST("/get_question", a.adQuestion)
	o.POST("/move_question", a.adMoveQuestion)
	o.POST("/create_question", a.adCreateQuestion)
	o.POST("/get_trainings", a.adTrainings)
	o.POST("/get_quizzes", a.adQuizzes)
	// A download, so a GET; under /api so that a refusal is a message.
	o.GET("/export_questions", a.adExportQuestions)
	o.POST("/get_users", a.adUsers)
	o.POST("/get_user", a.adUser)
	o.POST("/create_user", a.adCreateUser)
	o.POST("/update_user", a.adUpdateUser)
	o.POST("/set_user_enabled", a.adSetUserEnabled)
	o.POST("/set_user_roles", a.adSetUserRoles)
	o.POST("/send_password_link", a.adSendPasswordLink)
	o.POST("/import_users", a.adImportUsers)
	o.POST("/get_user_import", a.adUserImport)
	o.POST("/get_settings", a.adSettings)
	o.POST("/test_storage", a.adTestStorage)
	o.POST("/get_storage_report", a.adStorageReport)
	o.POST("/save_settings", a.adSaveSettings)
	o.POST("/get_demo_exams", a.adDemoExams)
	o.POST("/import_demo_exam", a.adImportDemoExam)
	o.POST("/get_demo_quizzes", a.adDemoQuizzes)
	o.POST("/import_demo_quiz", a.adImportDemoQuiz)
	o.POST("/get_demo_trainings", a.adDemoTrainings)
	o.POST("/import_demo_training", a.adImportDemoTraining)
	o.POST("/get_email_templates", a.adEmailTemplates)
	o.POST("/save_email_template", a.adSaveEmailTemplate)
	a.adminOutboxRoutes(o)
}

// adminSections are the page's sections, as listed in the header's Admin menu
// (templates/console.html).
var adminSections = map[string]bool{
	"exams": true, "categories": true, "questions": true, "trainings": true, "quizzes": true, "schedules": true, "submissions": true, "certificates": true, "payments": true,
	"partners": true, "teams": true, "users": true, "settings": true, "email": true,
	"certificate-templates": true, "outbox": true,
}

// adminRecords are the sections whose rows open as a page of their own,
// /admin/<section>/<item>, and the tabs of that page: the first is the one
// the bare address shows, the others are /admin/<section>/<item>/<tab>.
// static/js/admin.js (RECORDS) lists the same tabs.
// An exam's page at /admin/exams/new is a new exam (exam ids are made by
// the server, so none is "new"); a new team, partner or user is made in a
// dialog. A user's address is their id, not their email. Certificates,
// payments and the outbox are only read; a message's address is its id.
var adminRecords = map[string][]string{
	"schedules":             {"candidates", "actions"},
	"submissions":           {"overview", "messages", "gaze", "recordings"},
	"exams":                 {"details", "questions"},
	"categories":            {"details", "questions"},
	"questions":             {"question", "help", "images"},
	"teams":                 {"details", "managers", "access", "tokens"},
	"users":                 {"details", "submissions"},
	"partners":              {"details", "members"},
	"certificates":          {"certificate", "verifications"},
	"payments":              {"details", "orders"},
	"email":                 {"wording"},
	"certificate-templates": {"template", "exams"},
	"outbox":                {"message"},
}

type adminPage struct {
	Tab   string
	Item  string
	View  string
	Roles []string
	// EmailLayout is the frame emails are sent in, with EmailMarker where
	// the body goes; the email template preview draws the body in it.
	EmailLayout string
	EmailMarker string
}

func (a *App) pageAdmin(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	tab := c.Param("tab")
	item, err := pathParam(c, "item")
	if err != nil {
		return c.Redirect(http.StatusFound, "/admin")
	}
	if tab == "" {
		tab = "schedules"
	}
	// The overview moved to the dashboard.
	if tab == "overview" {
		return c.Redirect(http.StatusFound, "/studio")
	}
	// The API tokens moved to each team's dialog.
	if tab == "tokens" {
		return c.Redirect(http.StatusFound, "/admin/teams")
	}
	view := c.Param("view")
	views, isRecord := adminRecords[tab]
	if !adminSections[tab] || (item != "" && !isRecord) {
		return c.Redirect(http.StatusFound, "/admin")
	}
	// An unknown tab of a record is its first one.
	if view != "" && !slices.Contains(views, view) {
		return c.Redirect(http.StatusFound, "/admin/"+tab+"/"+url.PathEscape(item))
	}
	pg := adminPage{Tab: tab, Item: item, View: view, Roles: models.AllRoles}
	if tab == "email" {
		if pg.EmailLayout, pg.EmailMarker, err = a.core.EmailLayoutPreview(); err != nil {
			return err
		}
	}
	return a.render(c, http.StatusOK, "admin", pg)
}

// pathParam is a path parameter, decoded. Echo matches on the escaped path
// when the address escapes more than it must (a comma as %2C), and then
// hands the parameter over still escaped; otherwise it is decoded already.
func pathParam(c echo.Context, name string) (string, error) {
	v := c.Param(name)
	if c.Request().URL.RawPath == "" {
		return v, nil
	}
	return url.PathUnescape(v)
}

const adminPageSize = 50

// listPage is the part of a list call every table of the admin page sends
// alike: which page, how many rows a page, and the order.
type listPage struct {
	Page, Size int
	Sort       core.Sort
}

// offset is the number of rows before the page.
func (p listPage) offset() int { return (p.Page - 1) * p.Size }

// reply answers a list call: the rows under their name, with the total and
// the page they are.
func (p listPage) reply(c echo.Context, name string, rows any, total int) error {
	return ok(c, map[string]any{name: rows, "total": total, "page": p.Page, "page_size": p.Size})
}

// readListPage reads "page", "page_size" (1 to 100; 50 when absent), "sort"
// and "dir" ("desc" for descending). A sort column the list does not know
// leaves it in its own order.
func readListPage(in args) (listPage, error) {
	page, err := in.int("page", 1)
	if err != nil {
		return listPage{}, err
	}
	size, err := in.int("page_size", adminPageSize)
	if err != nil {
		return listPage{}, err
	}
	if size < 1 || size > 100 {
		size = adminPageSize
	}
	return listPage{
		Page: max(page, 1), Size: size,
		Sort: core.Sort{By: in.str("sort"), Desc: in.str("dir") == "desc"},
	}, nil
}

// --- exams -------------------------------------------------------------------

// adExams lists every exam of the site. One exam is read, saved and deleted
// through the studio's calls.
func (a *App) adExams(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	f := core.ExamFilter{
		Search: in.str("search"), QuestionType: in.str("question_type"), Team: in.str("team"),
		Partner: in.str("partner"), Visibility: in.str("visibility"), Browser: in.str("browser"),
		CertificateTemplate: in.str("certificate_template"), Archived: core.ArchiveFilterOf(in.str("archived")),
		Sort: p.Sort, Offset: p.offset(), Limit: p.Size,
	}
	list, total, err := a.co(c).ListExams(sc, f)
	if err != nil {
		return err
	}
	// How many are archived, of every exam (the filters aside).
	_, archived, err := a.co(c).ListExams(sc, core.ExamFilter{Archived: core.OnlyArchived, Limit: 1})
	if err != nil {
		return err
	}
	return p.replyArchived(c, "exams", list, total, archived)
}

// --- trainings and quick quizzes ---------------------------------------------

// adTrainings lists every training of the site, the archived ones with the
// others: the studio shows only the live ones, so a training is brought
// back, or deleted once archived, here.
func (a *App) adTrainings(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).Trainings(sc, core.WithArchived))
}

// adQuizzes lists every quick quiz of the site, archived or not, as
// adTrainings does trainings.
func (a *App) adQuizzes(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).Quizzes(sc, core.WithArchived))
}

// --- question categories and questions --------------------------------------

// adCategories lists every question category of the site. A category's team
// is changed, and it is archived and deleted, through the studio's calls.
func (a *App) adCategories(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	list, total, err := a.co(c).ListCategories(sc, core.CategoryFilter{
		Search: in.str("search"), Team: in.str("team"), Partner: in.str("partner"),
		Archived: core.ArchiveFilterOf(in.str("archived")), Sort: p.Sort, Offset: p.offset(), Limit: p.Size,
	})
	if err != nil {
		return err
	}
	_, archived, err := a.co(c).ListCategories(sc, core.CategoryFilter{Archived: core.OnlyArchived, Limit: 1})
	if err != nil {
		return err
	}
	return p.replyArchived(c, "categories", list, total, archived)
}

// adCategory is one category, for its page.
func (a *App) adCategory(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).ViewCategory(sc, in.str("name")))
}

// adSaveCategory changes a category: its name ("title"), its team ("" for
// none) and its help reading time in seconds, each only when sent. The name
// is changed first, so a name already taken changes nothing.
func (a *App) adSaveCategory(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	co := a.co(c)
	id := in.str("name")
	cat, err := co.ViewCategory(sc, id)
	if err != nil {
		return err
	}
	if in.has("title") {
		if cat, err = co.RenameCategory(sc, id, in.str("title")); err != nil {
			return err
		}
		id = cat.ID
	}
	if in.has("team") && in.str("team") != deref(cat.TeamID) {
		if _, err := co.SetCategoryTeam(sc, id, in.str("team")); err != nil {
			return err
		}
	}
	if in.has("help_minimum_reading_time") {
		secs, err := in.int("help_minimum_reading_time", 0)
		if err != nil {
			return err
		}
		if secs != cat.HelpMinimumReadingTime {
			if err := co.SetCategoryReadingTime(sc, id, secs); err != nil {
				return err
			}
		}
	}
	return reply(c)(co.ViewCategory(sc, id))
}

// adQuestions lists every question of the site, its text without markup.
func (a *App) adQuestions(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	list, total, err := a.co(c).ListQuestions(sc, core.QuestionFilter{
		Search: in.str("search"), Category: in.str("category"), Type: in.str("type"),
		Difficulty: in.str("difficulty"), Team: in.str("team"), Partner: in.str("partner"), Exam: in.str("exam"),
		Archived: core.ArchiveFilterOf(in.str("archived")), Sort: p.Sort, Offset: p.offset(), Limit: p.Size,
	})
	if err != nil {
		return err
	}
	_, archived, err := a.co(c).ListQuestions(sc, core.QuestionFilter{Archived: core.OnlyArchived, Limit: 1})
	if err != nil {
		return err
	}
	return p.replyArchived(c, "questions", list, total, archived)
}

// adCreateQuestion adds a question (in "data", as the studio sends one) and
// answers with it as get_question does, so its page can open.
func (a *App) adCreateQuestion(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	var qin core.QuestionInput
	if err := in.decode("data", &qin); err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	q, err := a.co(c).CreateQuestion(sc, qin)
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"name": q.ID})
}

// adExportQuestions downloads the questions the list's search and filters
// match (its query string: search, category, type, difficulty, team,
// partner, archived, sort, dir) as a CSV in the import template's columns.
func (a *App) adExportQuestions(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	q := c.QueryParam
	rows, err := a.co(c).ExportQuestionsCSV(sc, core.QuestionFilter{
		Search: q("search"), Category: q("category"), Type: q("type"), Difficulty: q("difficulty"),
		Team: q("team"), Partner: q("partner"), Archived: core.ArchiveFilterOf(q("archived")),
		Sort: core.Sort{By: q("sort"), Desc: q("dir") == "desc"},
	})
	if err != nil {
		return err
	}
	name := "questions"
	if cat := q("category"); cat != "" {
		name = "questions-" + cat
	}
	return sendCSV(c, name, rows)
}

// adMoveQuestion files a question under another category.
func (a *App) adMoveQuestion(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	if _, err := a.co(c).MoveQuestion(sc, in.str("name"), in.str("category")); err != nil {
		return err
	}
	return ok(c, map[string]bool{"ok": true})
}

// adQuestion is one question as the studio has it, with when it was made
// and changed and its category's team and partner, for its page.
func (a *App) adQuestion(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	q, err := a.co(c).ViewQuestion(sc, in.str("name"))
	if err != nil {
		return err
	}
	cat, err := a.co(c).ViewCategory(sc, q.CategoryID)
	if err != nil {
		return err
	}
	v := questionView(q)
	v["archived_on"] = q.ArchivedOn
	v["created_at"] = q.CreatedAt
	v["updated_at"] = q.UpdatedAt
	v["team"] = cat.TeamID
	v["partner"] = cat.PartnerID
	return ok(c, v)
}

// adExamOptions is what the exam form chooses from: question categories,
// teams, partners and certificate templates, by name.
func (a *App) adExamOptions(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	cats, err := a.co(c).QueryCategories(sc, "", 0, core.Live)
	if err != nil {
		return err
	}
	teams, err := a.co(c).QueryTeams()
	if err != nil {
		return err
	}
	partners, err := a.co(c).QueryPartners(false)
	if err != nil {
		return err
	}
	templates, err := a.co(c).CertificateTemplateIDs()
	if err != nil {
		return err
	}
	out := map[string][]string{"categories": {}, "teams": {}, "partners": {}, "certificate_templates": templates}
	for _, v := range cats {
		out["categories"] = append(out["categories"], v.ID)
	}
	for _, v := range teams {
		out["teams"] = append(out["teams"], v.ID)
	}
	for _, v := range partners {
		out["partners"] = append(out["partners"], v.ID)
	}
	return ok(c, out)
}

// --- demo exams --------------------------------------------------------------

// adDemoExams lists the built-in demo exams for the Demo part of the
// settings, each with the exam it was imported as, if it was.
func (a *App) adDemoExams(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	list, err := a.co(c).DemoExams(sc)
	if err != nil {
		return err
	}
	return ok(c, list)
}

// adImportDemoExam imports one demo exam. Importing it again changes
// nothing: "created" is then false.
func (a *App) adImportDemoExam(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	e, created, err := a.co(c).ImportDemoExam(sc, in.str("key"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": e.ID, "title": e.Title, "created": created})
}

// adDemoQuizzes lists the built-in demo quick quizzes, as adDemoExams does
// the exams.
func (a *App) adDemoQuizzes(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	list, err := a.co(c).DemoQuizzes(sc)
	if err != nil {
		return err
	}
	return ok(c, list)
}

// adImportDemoQuiz imports one demo quick quiz, once.
func (a *App) adImportDemoQuiz(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	id, title, created, err := a.co(c).ImportDemoQuiz(sc, in.str("key"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": id, "title": title, "created": created})
}

// adDemoTrainings lists the built-in demo trainings, as adDemoExams does
// the exams.
func (a *App) adDemoTrainings(c echo.Context) error {
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).DemoTrainings(sc))
}

// adImportDemoTraining imports one demo training, once.
func (a *App) adImportDemoTraining(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	id, title, created, err := a.co(c).ImportDemoTraining(sc, in.str("key"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"name": id, "title": title, "created": created})
}

// --- users -----------------------------------------------------------------

func (a *App) adUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	role := in.str("role")
	if role != "" && !models.ValidRole(role) {
		return core.Invalid("Unknown role: %s", role)
	}
	f := core.UserFilter{Search: in.str("search"), Role: role, Status: in.str("status"), Sort: p.Sort}
	users, total, err := a.co(c).FilterUsers(f, p.offset(), p.Size)
	if err != nil {
		return err
	}
	return p.reply(c, "users", users, total)
}

// adUser is one user, for the user's page: roles, partner and the teams
// they manage included.
func (a *App) adUser(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	return ok(c, u)
}

// targetUser loads the user a call names in its "user" argument (an id).
func (a *App) targetUser(in args) (*models.User, error) {
	id, err := in.int("user", 0)
	if err != nil || id <= 0 {
		return nil, core.Invalid("Missing user")
	}
	return a.core.GetUser(int64(id))
}

func (a *App) adCreateUser(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	roles := []string{}
	if in.has("roles") {
		if err := in.decode("roles", &roles); err != nil {
			return err
		}
	}
	u, err := a.co(c).CreateUser(core.NewUser{
		Email: in.str("email"), FirstName: in.str("first_name"), LastName: in.str("last_name"), Roles: roles,
	})
	if err != nil {
		return err
	}
	// A new account has no password: the invite carries a link to set one.
	if !in.has("send_invite") || in.flag("send_invite") {
		if err := a.co(c).SendPasswordLink(u, true); err != nil {
			return err
		}
	}
	return ok(c, u)
}

func (a *App) adUpdateUser(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	if err := a.co(c).UpdateUserProfile(u.ID, in.str("first_name"), in.str("last_name")); err != nil {
		return err
	}
	u, err = a.co(c).GetUser(u.ID)
	if err != nil {
		return err
	}
	return ok(c, u)
}

func (a *App) adSetUserEnabled(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	enabled := in.flag("enabled")
	if !enabled && u.ID == auth.User(c).ID {
		return core.Invalid("You cannot disable your own account")
	}
	if err := a.co(c).SetUserEnabled(u.ID, enabled); err != nil {
		return err
	}
	return ok(c, map[string]any{"user": u.ID, "enabled": enabled})
}

func (a *App) adSetUserRoles(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	roles := []string{}
	if err := in.decode("roles", &roles); err != nil {
		return err
	}
	// An admin who removes their own admin role would lock themselves out
	// of this page mid-session; someone else has to do it.
	if u.ID == auth.User(c).ID {
		keeps := false
		for _, r := range roles {
			keeps = keeps || r == models.RoleAdmin
		}
		if !keeps {
			return core.Invalid("You cannot remove your own admin role")
		}
	}
	if err := a.co(c).SetUserRoles(u.ID, roles); err != nil {
		return err
	}
	u, err = a.co(c).GetUser(u.ID)
	if err != nil {
		return err
	}
	return ok(c, u)
}

func (a *App) adSendPasswordLink(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	if !u.Enabled {
		return core.Invalid("This account is disabled")
	}
	if err := a.co(c).SendPasswordLink(u, u.PasswordHash == ""); err != nil {
		return err
	}
	return ok(c, map[string]any{"sent": true})
}

// adImportUsers queues a CSV of users for import and answers with the import,
// which the page then follows with get_user_import. The first row names the
// columns: email is required; first_name, last_name and roles (separated by
// spaces, ; or |) are optional. A file that is not a user list is refused
// here; the accounts are created in the background. Existing accounts are
// left as they are, and rows that fail are reported with their line number
// and do not stop the rest.
func (a *App) adImportUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	invite := !in.has("send_invite") || in.flag("send_invite")
	imp, err := a.co(c).StartUserImport(auth.User(c).ID, in.str("csv"), invite, in.str("filename"))
	if err != nil {
		return err
	}
	a.lo.Printf("admin: user %d queued import %d of %d users", auth.User(c).ID, imp.ID, imp.Total)
	return ok(c, imp)
}

// adUserImport reports on an import: the one named by "id", or the latest.
// With no import yet it answers null.
func (a *App) adUserImport(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	id, err := in.int("id", 0)
	if err != nil {
		return err
	}
	imp, err := a.co(c).GetUserImport(int64(id))
	if err != nil {
		if !in.has("id") && core.ErrCode(err) == http.StatusNotFound {
			return ok(c, nil)
		}
		return err
	}
	return ok(c, imp)
}

// --- partners --------------------------------------------------------------

// --- exam teams ------------------------------------------------------------

func (a *App) adTeams(c echo.Context) error {
	return reply(c)(a.co(c).QueryTeams())
}

func (a *App) adSaveTeam(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	tin := core.TeamInput{
		Name: in.str("team_name"), Description: in.str("description"),
		QuestionsVisibility: in.str("questions_visibility"), ResultsVisibility: in.str("results_visibility"),
	}
	if in.has("questions_teams") {
		if err := in.decode("questions_teams", &tin.QuestionsTeams); err != nil {
			return err
		}
	}
	if in.has("results_teams") {
		if err := in.decode("results_teams", &tin.ResultsTeams); err != nil {
			return err
		}
	}
	if id := in.str("name"); id != "" {
		return reply(c)(a.co(c).UpdateTeam(id, tin))
	}
	return reply(c)(a.co(c).CreateTeam(tin))
}

func (a *App) adDeleteTeam(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).DeleteTeam(in.str("team")); err != nil {
		return err
	}
	a.lo.Printf("admin: user %d deleted exam team %q", auth.User(c).ID, in.str("team"))
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) adTeamManagers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	return reply(c)(a.co(c).TeamManagers(in.str("team")))
}

func (a *App) adAddTeamManager(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.co(c).GetUserByEmail(in.str("email"))
	if err != nil {
		return err
	}
	if err := a.co(c).AddTeamManager(in.str("team"), u.ID); err != nil {
		return err
	}
	a.lo.Printf("admin: user %d made user %d a manager of exam team %q", auth.User(c).ID, u.ID, in.str("team"))
	return ok(c, models.UserRef{ID: u.ID, Name: u.Email, FullName: u.FullName})
}

func (a *App) adRemoveTeamManager(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	if err := a.co(c).RemoveTeamManager(in.str("team"), u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"removed": true})
}

// --- partners --------------------------------------------------------------

func (a *App) adPartners(c echo.Context) error {
	list, err := a.co(c).QueryPartners(false)
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) adSavePartner(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	pin := core.PartnerInput{Name: in.str("partner_name"), Logo: in.str("logo"), Description: in.str("description")}
	if in.has("is_active") {
		on := in.flag("is_active")
		pin.IsActive = &on
	}
	if !core.ValidImageRef(pin.Logo) {
		return core.Invalid("The logo must be an uploaded file")
	}
	var p *models.Partner
	if id := in.str("name"); id != "" {
		p, err = a.co(c).UpdatePartner(id, pin)
	} else {
		p, err = a.co(c).CreatePartner(pin)
	}
	if err != nil {
		return err
	}
	return ok(c, p)
}

func (a *App) adDeletePartner(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).DeletePartner(in.str("partner")); err != nil {
		return err
	}
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) adPartnerUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := a.co(c).GetPartner(in.str("partner"))
	if err != nil {
		return err
	}
	ids, err := a.co(c).PartnerUserIDs(p.ID)
	if err != nil {
		return err
	}
	users := []models.UserRef{}
	for _, id := range ids {
		u, err := a.co(c).GetUser(id)
		if err != nil {
			return err
		}
		users = append(users, models.UserRef{ID: u.ID, Name: u.Email, FullName: u.FullName})
	}
	return ok(c, users)
}

func (a *App) adAddPartnerUser(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := a.co(c).GetPartner(in.str("partner"))
	if err != nil {
		return err
	}
	u, err := a.co(c).GetUserByEmail(in.str("email"))
	if err != nil {
		return err
	}
	if err := a.co(c).AddPartnerUser(p.ID, u.ID); err != nil {
		return err
	}
	return ok(c, models.UserRef{ID: u.ID, Name: u.Email, FullName: u.FullName})
}

func (a *App) adRemovePartnerUser(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.targetUser(in)
	if err != nil {
		return err
	}
	if err := a.co(c).RemovePartnerUser(in.str("partner"), u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"removed": true})
}

// --- settings --------------------------------------------------------------

// adTestStorage makes one call to the recordings store and reports
// whether it worked. The cause of a failure goes to the server log only.
func (a *App) adTestStorage(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 10*time.Second)
	defer cancel()
	err := a.co(c).CheckStorage(ctx, auth.User(c))
	if code := core.ErrCode(err); err != nil && code >= 400 && code < 500 {
		return err
	}
	if err != nil {
		a.lo.Printf("error: storage check: %v", err)
		return ok(c, map[string]any{"ok": false, "message": "Recording storage could not be reached or written. The server log has the reason."})
	}
	return ok(c, map[string]any{"ok": true, "message": "Recording storage is reachable."})
}

// adStorageReport shows what recordings take, the room left and whether
// the coming week's exams fit. When measuring fails (Garage's admin API,
// the directory), the rest of the report still comes back; the cause goes
// to the log.
func (a *App) adStorageReport(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
	defer cancel()
	rep, err := a.co(c).StorageReport(ctx, auth.User(c))
	if core.IsUsageError(err) {
		a.lo.Printf("error: storage usage: %v", err)
		err = nil
	}
	if err != nil {
		return err
	}
	return ok(c, rep)
}

// --- email templates -------------------------------------------------------

func (a *App) adEmailTemplates(c echo.Context) error {
	list, err := a.co(c).GetEmailTemplates()
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) adSaveEmailTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	// Only the emails the app sends can be edited; this is not a way to
	// add new ones.
	list, err := a.co(c).GetEmailTemplates()
	if err != nil {
		return err
	}
	id, known := in.str("id"), false
	for _, t := range list {
		known = known || t.ID == id
	}
	if !known {
		return core.NotFound("Email template")
	}
	t := models.EmailTemplate{ID: id, Subject: strings.TrimSpace(in.str("subject")), Body: in.str("body")}
	if len(t.Subject) > 300 || len(t.Body) > 100_000 {
		return core.Invalid("The template is too long")
	}
	if err := a.co(c).SaveEmailTemplate(t); err != nil {
		return err
	}
	return ok(c, t)
}

// deref is the string a pointer holds, or "".
func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
