package web

import (
	"context"
	"encoding/csv"
	"io"
	"net/http"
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
	a.adminOpsRoutes(o, g, admin)

	o.POST("/get_users", a.adUsers)
	o.POST("/create_user", a.adCreateUser)
	o.POST("/update_user", a.adUpdateUser)
	o.POST("/set_user_enabled", a.adSetUserEnabled)
	o.POST("/set_user_roles", a.adSetUserRoles)
	o.POST("/send_password_link", a.adSendPasswordLink)
	o.POST("/import_users", a.adImportUsers)
	o.POST("/get_settings", a.adSettings)
	o.POST("/test_storage", a.adTestStorage)
	o.POST("/save_settings", a.adSaveSettings)
	o.POST("/get_email_templates", a.adEmailTemplates)
	o.POST("/save_email_template", a.adSaveEmailTemplate)
}

// adminSections are the page's sections, as listed in the sidebar
// (templates/console.html). Schedules and submissions can be opened on one
// item: /admin/schedules/<schedule>, /admin/submissions/<submission>.
var adminSections = map[string]bool{
	"schedules": true, "submissions": true, "certificates": true, "payments": true,
	"partners": true, "teams": true, "users": true, "settings": true, "email": true,
}

type adminPage struct {
	Tab   string
	Item  string
	Roles []string
}

func (a *App) pageAdmin(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	tab, item := c.Param("tab"), c.Param("item")
	if tab == "" {
		tab = "schedules"
	}
	// The overview moved to the dashboard.
	if tab == "overview" {
		return c.Redirect(http.StatusFound, "/dashboard")
	}
	if !adminSections[tab] || (item != "" && tab != "schedules" && tab != "submissions") {
		return c.Redirect(http.StatusFound, "/admin")
	}
	return a.render(c, http.StatusOK, "admin", adminPage{Tab: tab, Item: item, Roles: models.AllRoles})
}

const adminPageSize = 50

// --- users -----------------------------------------------------------------

func (a *App) adUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	page, err := in.int("page", 1)
	if err != nil {
		return err
	}
	page = max(page, 1)
	role := in.str("role")
	if role != "" && !models.ValidRole(role) {
		return core.Invalid("Unknown role: %s", role)
	}
	users, total, err := a.core.QueryUsers(in.str("search"), role, (page-1)*adminPageSize, adminPageSize)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"users": users, "total": total, "page": page, "page_size": adminPageSize})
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
	u, err := a.core.CreateUser(core.NewUser{
		Email: in.str("email"), FirstName: in.str("first_name"), LastName: in.str("last_name"), Roles: roles,
	})
	if err != nil {
		return err
	}
	// A new account has no password: the invite carries a link to set one.
	if !in.has("send_invite") || in.flag("send_invite") {
		if err := a.core.SendPasswordLink(u, a.cfg.SiteName, true); err != nil {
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
	if err := a.core.UpdateUserProfile(u.ID, in.str("first_name"), in.str("last_name")); err != nil {
		return err
	}
	u, err = a.core.GetUser(u.ID)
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
	if err := a.core.SetUserEnabled(u.ID, enabled); err != nil {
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
	if err := a.core.SetUserRoles(u.ID, roles); err != nil {
		return err
	}
	u, err = a.core.GetUser(u.ID)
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
	if err := a.core.SendPasswordLink(u, a.cfg.SiteName, u.PasswordHash == ""); err != nil {
		return err
	}
	return ok(c, map[string]any{"sent": true})
}

// maxImportUsers bounds one CSV import.
const maxImportUsers = 1000

// adImportUsers creates accounts from CSV text. The first row names the
// columns: email is required; first_name, last_name and roles (separated by
// spaces, ; or |) are optional. Existing accounts are left as they are. Rows
// that fail are reported with their line number and do not stop the rest.
func (a *App) adImportUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	rd := csv.NewReader(strings.NewReader(strings.TrimPrefix(in.str("csv"), "\ufeff")))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	// Read row by row to keep each one's line in the file: blank lines are
	// skipped by the reader, and a quoted cell can span several.
	var rows [][]string
	var lines []int
	for {
		row, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return core.Invalid("The file is not valid CSV: %v", err)
		}
		line, _ := rd.FieldPos(0)
		rows, lines = append(rows, row), append(lines, line)
	}
	if len(rows) < 2 {
		return core.Invalid("The file needs a header row and at least one user")
	}
	if len(rows)-1 > maxImportUsers {
		return core.Invalid("Import at most %d users at a time", maxImportUsers)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	if _, ok := col["email"]; !ok {
		return core.Invalid("The first row must name the columns, and one must be \"email\"")
	}
	cell := func(row []string, name string) string {
		if i, ok := col[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	invite := !in.has("send_invite") || in.flag("send_invite")

	type failure struct {
		Line  int    `json:"line"`
		Email string `json:"email"`
		Error string `json:"error"`
	}
	created, existing, failed := 0, 0, []failure{}
	for i, row := range rows[1:] {
		email := cell(row, "email")
		line := lines[i+1]
		roles := strings.FieldsFunc(strings.ToLower(cell(row, "roles")), func(r rune) bool {
			return r == ' ' || r == ';' || r == '|' || r == ','
		})
		if len(roles) == 0 {
			roles = []string{models.RoleCandidate}
		}
		u, isNew, err := a.core.GetOrCreateUser(core.NewUser{
			Email: email, FirstName: cell(row, "first_name"), LastName: cell(row, "last_name"), Roles: roles,
		})
		if err == nil && isNew && invite {
			err = a.core.SendPasswordLink(u, a.cfg.SiteName, true)
		}
		switch {
		case err != nil:
			msg := "Could not be created"
			if code := core.ErrCode(err); code >= 400 && code < 500 {
				msg = err.Error()
			} else {
				a.lo.Printf("error: importing user on line %d: %v", line, err)
			}
			failed = append(failed, failure{Line: line, Email: email, Error: msg})
		case isNew:
			created++
		default:
			existing++
		}
	}
	a.lo.Printf("admin: user %d imported users: %d created, %d existing, %d failed", auth.User(c).ID, created, existing, len(failed))
	return ok(c, map[string]any{"created": created, "existing": existing, "failed": failed})
}

// --- partners --------------------------------------------------------------

// --- exam teams ------------------------------------------------------------

func (a *App) adTeams(c echo.Context) error {
	return reply(c)(a.core.QueryTeams())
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
		return reply(c)(a.core.UpdateTeam(id, tin))
	}
	return reply(c)(a.core.CreateTeam(tin))
}

func (a *App) adDeleteTeam(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.core.DeleteTeam(in.str("team")); err != nil {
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
	return reply(c)(a.core.TeamManagers(in.str("team")))
}

func (a *App) adAddTeamManager(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u, err := a.core.GetUserByEmail(in.str("email"))
	if err != nil {
		return err
	}
	if err := a.core.AddTeamManager(in.str("team"), u.ID); err != nil {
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
	if err := a.core.RemoveTeamManager(in.str("team"), u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"removed": true})
}

// --- partners --------------------------------------------------------------

func (a *App) adPartners(c echo.Context) error {
	list, err := a.core.QueryPartners(false)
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
		p, err = a.core.UpdatePartner(id, pin)
	} else {
		p, err = a.core.CreatePartner(pin)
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
	if err := a.core.DeletePartner(in.str("partner")); err != nil {
		return err
	}
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) adPartnerUsers(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := a.core.GetPartner(in.str("partner"))
	if err != nil {
		return err
	}
	ids, err := a.core.PartnerUserIDs(p.ID)
	if err != nil {
		return err
	}
	users := []models.UserRef{}
	for _, id := range ids {
		u, err := a.core.GetUser(id)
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
	p, err := a.core.GetPartner(in.str("partner"))
	if err != nil {
		return err
	}
	u, err := a.core.GetUserByEmail(in.str("email"))
	if err != nil {
		return err
	}
	if err := a.core.AddPartnerUser(p.ID, u.ID); err != nil {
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
	if err := a.core.RemovePartnerUser(in.str("partner"), u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"removed": true})
}

// --- settings --------------------------------------------------------------

func (a *App) adSettings(c echo.Context) error {
	s, err := a.core.GetSettings()
	if err != nil {
		return err
	}
	// Secrets live in the config file. The page shows only whether each
	// integration is set up, never a value.
	return ok(c, map[string]any{"settings": s, "configured": a.cfg.Configured})
}

// adTestStorage makes one call to the recordings bucket and reports
// whether it worked. The cause of a failure goes to the server log only.
func (a *App) adTestStorage(c echo.Context) error {
	ctx, cancel := context.WithTimeout(c.Request().Context(), 10*time.Second)
	defer cancel()
	err := a.core.CheckStorage(ctx, auth.User(c))
	if code := core.ErrCode(err); err != nil && code >= 400 && code < 500 {
		return err
	}
	if err != nil {
		a.lo.Printf("error: storage check: %v", err)
		return ok(c, map[string]any{"ok": false, "message": "The bucket could not be reached. The server log has the reason."})
	}
	return ok(c, map[string]any{"ok": true, "message": "The bucket is reachable."})
}

func (a *App) adSaveSettings(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	s := models.Settings{
		AllowedEmailDomains: in.list("allowed_email_domains"),
		LinkedinShareText:   strings.TrimSpace(in.str("linkedin_share_text")),
		XShareText:          strings.TrimSpace(in.str("x_share_text")),
		DefaultTextModel:    strings.TrimSpace(in.str("default_text_model")),
		DefaultImageModel:   strings.TrimSpace(in.str("default_image_model")),
	}
	for _, v := range []string{s.LinkedinShareText, s.XShareText, s.DefaultTextModel, s.DefaultImageModel} {
		if len(v) > 1000 {
			return core.Invalid("A setting is too long")
		}
	}
	if err := a.core.SaveSettings(s); err != nil {
		return err
	}
	s, err = a.core.GetSettings()
	if err != nil {
		return err
	}
	return ok(c, s)
}

// --- email templates -------------------------------------------------------

func (a *App) adEmailTemplates(c echo.Context) error {
	list, err := a.core.GetEmailTemplates()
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
	list, err := a.core.GetEmailTemplates()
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
	if err := a.core.SaveEmailTemplate(t); err != nil {
		return err
	}
	return ok(c, t)
}
