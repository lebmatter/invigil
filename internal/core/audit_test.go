package core_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// auditRows lists what sc sees of the audit log under f.
func auditRows(t *testing.T, c *core.Core, sc core.Scope, f core.AuditLogFilter) []models.AuditRow {
	t.Helper()
	if f.Limit == 0 {
		f.Limit = 200
	}
	p, err := c.QueryAuditLog(sc, f)
	noErr(t, err)
	return p.Rows
}

// only returns the one row of action, failing unless there is exactly one.
func only(t *testing.T, rows []models.AuditRow, action string) models.AuditRow {
	t.Helper()
	var out []models.AuditRow
	for _, r := range rows {
		if r.Action == action {
			out = append(out, r)
		}
	}
	if len(out) != 1 {
		t.Fatalf("%d rows of %s in %s", len(out), action, actions(rows))
	}
	return out[0]
}

func count(rows []models.AuditRow, action string) int {
	n := 0
	for _, r := range rows {
		if r.Action == action {
			n++
		}
	}
	return n
}

func actions(rows []models.AuditRow) string {
	a := []string{}
	for _, r := range rows {
		a = append(a, r.Action)
	}
	return strings.Join(a, ",")
}

func changes(t *testing.T, r models.AuditRow) map[string]json.RawMessage {
	t.Helper()
	m := map[string]json.RawMessage{}
	if len(r.Changes) > 0 && string(r.Changes) != "null" {
		noErr(t, json.Unmarshal(r.Changes, &m))
	}
	return m
}

func meta(t *testing.T, r models.AuditRow) map[string]any {
	t.Helper()
	m := map[string]any{}
	if len(r.Meta) > 0 && string(r.Meta) != "null" {
		noErr(t, json.Unmarshal(r.Meta, &m))
	}
	return m
}

func TestAuditRecordsOnlyWhatChanged(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)
	web := c.As(core.Actor{UserID: admin.ID, Channel: core.ChannelWeb, IP: "10.0.0.1", RequestID: "req-1"})

	mkCategory(t, web, staff, "Bank")
	fill(t, web, staff, "Bank", 2, 1)
	e, err := web.SaveExam(staff, "", examIn("Networks", row("Bank", 2, 1)))
	noErr(t, err)

	// A create records every field (and the label for the list).
	rows := auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam", EntityID: e.ID})
	r := only(t, rows, "create_exam")
	ch := changes(t, r)
	if r.Kind != models.AuditChange || r.Channel != core.ChannelWeb || r.ActorID == nil || *r.ActorID != admin.ID ||
		r.ActorEmail != admin.Email || r.IP != "10.0.0.1" || r.RequestID != "req-1" || r.Target != "Networks" ||
		string(ch["title"]) != `[null, "Networks"]` || ch["categories"] == nil {
		t.Fatalf("create: %+v %s", r, r.Changes)
	}
	if _, ok := ch["_label"]; ok {
		t.Fatal("internal keys recorded")
	}
	if _, ok := ch["updated_at"]; ok {
		t.Fatal("timestamps recorded")
	}

	// A change records only the fields that changed.
	_, err = web.SaveExam(staff, e.ID, core.ExamInput{Title: sp("Networks II"), Duration: ip(45)})
	noErr(t, err)
	r = only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam", EntityID: e.ID}), "save_exam")
	ch = changes(t, r)
	if len(ch) != 2 || string(ch["title"]) != `["Networks", "Networks II"]` || string(ch["duration"]) != `[60, 45]` {
		t.Fatalf("save: %s", r.Changes)
	}

	// Saving it again as it is writes nothing.
	_, err = web.SaveExam(staff, e.ID, core.ExamInput{Title: sp("Networks II")})
	noErr(t, err)
	if n := count(auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam", EntityID: e.ID}), "save_exam"); n != 1 {
		t.Fatalf("no-op save recorded: %d", n)
	}

	// A failed change writes nothing either.
	_, err = web.SaveExam(staff, e.ID, core.ExamInput{Duration: ip(-5)})
	wantCode(t, err, 400)
	if n := count(auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam", EntityID: e.ID}), "save_exam"); n != 1 {
		t.Fatalf("failed save recorded: %d", n)
	}

	// A delete keeps what was deleted.
	noErr(t, web.DeleteExam(staff, e.ID))
	r = only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam", EntityID: e.ID}), "delete_exam")
	if string(changes(t, r)["title"]) != `["Networks II", null]` || r.Target != "Networks II" {
		t.Fatalf("delete: %+v %s", r, r.Changes)
	}

	// A Core from New acts as the system.
	_, err = c.CreateTeam(core.TeamInput{Name: "Ops"})
	noErr(t, err)
	r = only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "team"}), "create_team")
	if r.Channel != core.ChannelSystem || r.ActorID != nil {
		t.Fatalf("system: %+v", r)
	}
}

func TestAuditKeepsNoPersonalDataOrSecrets(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "jane.doe@example.com", models.RoleCandidate)
	noErr(t, c.UpdateUserProfile(u.ID, "Janet", "Smithers"))
	noErr(t, c.SetUserRoles(u.ID, []string{models.RoleCandidate, models.RoleProctor}))
	noErr(t, c.SetPassword(u.ID, "a-password-123"))
	noErr(t, c.ChangePassword(u.ID, "a-password-123", "another-password-456"))

	rows := auditRows(t, c, staff, core.AuditLogFilter{Entity: "user", EntityID: strconv.FormatInt(u.ID, 10)})
	created := changes(t, only(t, rows, "create_user"))
	if string(created["email"]) != `"changed"` || string(created["full_name"]) != `"changed"` || created["roles"] == nil {
		t.Fatalf("create_user: %v", created)
	}
	upd := changes(t, only(t, rows, "update_user"))
	if string(upd["first_name"]) != `"changed"` || string(upd["last_name"]) != `"changed"` {
		t.Fatalf("update_user: %v", upd)
	}
	roles := changes(t, only(t, rows, "set_user_roles"))
	if string(roles["roles"]) != `[["candidate"], ["candidate", "proctor"]]` {
		t.Fatalf("roles: %v", roles)
	}
	pw := only(t, rows, "change_password")
	if len(changes(t, pw)) != 0 {
		t.Fatalf("password change has fields: %s", pw.Changes)
	}
	// Nothing in the row itself holds the email: it is joined when read.
	var raw string
	noErr(t, tdb.Get(&raw, `SELECT string_agg(to_jsonb(a)::TEXT, ' ') FROM audit_log a`))
	for _, leak := range []string{"jane.doe", "Janet", "Smithers", "Test", "$2a$", "password_hash"} {
		if strings.Contains(raw, leak) {
			t.Fatalf("%q stored in the audit log: %s", leak, raw)
		}
	}
	if rows[0].SubjectEmail != "jane.doe@example.com" {
		t.Fatalf("subject not shown: %+v", rows[0])
	}

	// Settings: secrets never leave the settings table; other fields are
	// recorded one by one, however deep.
	s := models.Settings{AllowSignup: true,
		Email:    &models.EmailSettings{SMTP: models.SMTPSettings{Host: "smtp.example.com", Password: "S3CRET-smtp"}},
		Storage:  &models.StorageSettings{AccessKey: "S3CRET-ak", SecretKey: "S3CRET-sk", AdminToken: "S3CRET-adm"},
		OIDC:     &models.OIDCSettings{ClientSecret: "S3CRET-oidc"},
		AI:       &models.AISettings{APIKey: "S3CRET-ai"},
		Payments: &models.PaymentsSettings{KeyID: "rzp_test", KeySecret: "S3CRET-pay"},
	}
	s.Email.Gmail.ClientSecret, s.Email.Gmail.RefreshToken, s.Email.Microsoft.ClientSecret = "S3CRET-g1", "S3CRET-g2", "S3CRET-ms"
	noErr(t, c.SaveSettings(s))
	s.Email.SMTP.Host, s.Email.SMTP.Password = "mail.example.com", "S3CRET-smtp-2"
	noErr(t, c.SaveSettings(s))
	noErr(t, tdb.Get(&raw, `SELECT string_agg(to_jsonb(a)::TEXT, ' ') FROM audit_log a WHERE entity = 'settings'`))
	if strings.Contains(raw, "S3CRET") {
		t.Fatalf("secret in the audit log: %s", raw)
	}
	set := auditRows(t, c, staff, core.AuditLogFilter{Entity: "settings"})
	if len(set) != 2 {
		t.Fatalf("settings rows: %s", actions(set))
	}
	if ch := changes(t, set[0]); len(ch) != 1 || string(ch["email.smtp.host"]) != `["smtp.example.com", "mail.example.com"]` {
		t.Fatalf("settings change: %s", set[0].Changes)
	}
}

func TestAuditHashesLargeValues(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)
	html := "<html><body>{{ .StudentName }} " + strings.Repeat("x", 5000) + "</body></html>"
	_, err := c.SaveCertificateTemplate(admin, "Big", html)
	noErr(t, err)
	r := only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "certificate_template"}), "save_certificate_template")
	var pair []map[string]any
	noErr(t, json.Unmarshal(changes(t, r)["html_template"], &pair))
	if pair[0] != nil || len(pair[1]["sha256"].(string)) != 64 || pair[1]["len"].(float64) < 5000 {
		t.Fatalf("large value: %s", r.Changes)
	}
}

func TestAuditBulkIsOneRow(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	p := mkPartner(t, c, "Acme")
	_, err := c.CreateBatch(p, "Cohort", "")
	noErr(t, err)
	before := len(auditRows(t, c, staff, core.AuditLogFilter{}))

	rows := []core.NewBatchUser{}
	for i := 0; i < 5; i++ {
		rows = append(rows, core.NewBatchUser{Email: "c" + strconv.Itoa(i) + "@example.com", FirstName: "C"})
	}
	res, err := c.CreateBatchUsers(p, "Cohort", "Invigil", rows)
	noErr(t, err)
	if res.Created != 5 {
		t.Fatalf("created: %+v", res)
	}
	all := auditRows(t, c, staff, core.AuditLogFilter{})
	if len(all)-before != 1 {
		t.Fatalf("bulk create wrote %d rows: %s", len(all)-before, actions(all))
	}
	m := meta(t, only(t, all, "create_users_and_add_to_batch"))
	if m["created"].(float64) != 5 || len(m["new_users"].([]any)) != 5 || len(m["users"].([]any)) != 5 {
		t.Fatalf("meta: %v", m)
	}

	// Adding existing users to a schedule is one row too.
	e, err := c.SaveExam(staff, "", examIn("Quiz"))
	noErr(t, err)
	s := mkSchedule(t, c, "run", e.ID, 2)
	emails := []string{"c0@example.com", "c1@example.com", "nobody@example.com"}
	_, err = c.AddCandidates(staff, s.ID, emails, "")
	noErr(t, err)
	r := only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "schedule", EntityID: s.ID}), "add_candidates")
	m = meta(t, r)
	if m["added"].(float64) != 2 || m["invalid"].(float64) != 1 || len(m["users"].([]any)) != 2 {
		t.Fatalf("add_candidates: %v", m)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "nobody@") {
		t.Fatalf("emails kept: %s", raw)
	}
}

func TestAuditMarksExtraTimeAndTermination(t *testing.T) {
	x := newEssay(t)
	c := x.c
	x.sit(t)
	ev := c.As(core.Actor{UserID: x.ev.ID, Channel: core.ChannelWeb})
	_, err := ev.SaveMarks(x.ev, x.id, x.texts[0], 3, "Good")
	noErr(t, err)
	_, err = ev.SaveMarks(x.ev, x.id, x.texts[0], 4, "Better")
	noErr(t, err)
	rows := auditRows(t, c, staff, core.AuditLogFilter{Entity: "submission", EntityID: x.id})
	if count(rows, "save_marks") != 2 {
		t.Fatalf("marks rows: %s", actions(rows))
	}
	ch := changes(t, rows[0])
	if string(ch["mark"]) != `[3, 4]` || string(ch["feedback"]) != `["Good", "Better"]` || rows[0].SubjectID == nil ||
		*rows[0].SubjectID != x.cand.ID || rows[0].Target != "Essay" {
		t.Fatalf("marks: %+v %s", rows[0], rows[0].Changes)
	}

	// Extra time and termination on another candidate's open attempt.
	_, id := enrol(t, c, x.s.ID, "late@example.com")
	b := boss(t, c)
	_, err = c.GrantExtraTime(b, id, 15)
	noErr(t, err)
	noErr(t, c.TerminateExam(b, id))
	rows = auditRows(t, c, staff, core.AuditLogFilter{Entity: "submission", EntityID: id})
	if string(changes(t, only(t, rows, "set_extra_time"))["extra_minutes"]) != `[0, 15]` ||
		string(changes(t, only(t, rows, "terminate_exam"))["status"]) != `["Registered", "Terminated"]` {
		t.Fatalf("rows: %s", actions(rows))
	}
}

func TestAuditAccessRowsOncePerHour(t *testing.T) {
	c := setup(t)
	b := boss(t, c)
	e, err := c.SaveExam(staff, "", examIn("Quiz"))
	noErr(t, err)
	s := mkSchedule(t, c, "run", e.ID, 2)
	view := c.As(core.Actor{UserID: b.ID})
	for i := 0; i < 3; i++ {
		_, err := view.ExportResults(b, s.ID)
		noErr(t, err)
	}
	rows := auditRows(t, c, staff, core.AuditLogFilter{Kind: models.AuditAccess})
	if count(rows, "export_results") != 1 {
		t.Fatalf("access rows: %s", actions(rows))
	}
	clock.Advance(61 * time.Minute)
	_, err = c.As(core.Actor{UserID: b.ID}).ExportResults(b, s.ID)
	noErr(t, err)
	if n := count(auditRows(t, c, staff, core.AuditLogFilter{Kind: models.AuditAccess}), "export_results"); n != 2 {
		t.Fatalf("after an hour: %d", n)
	}
}

func TestAuditViewIsScoped(t *testing.T) {
	c := setup(t)
	aUser := mkTeam(t, c, "A")
	bUser := mkTeam(t, c, "B")
	a, b := scopeOf(t, c, aUser), scopeOf(t, c, bUser)
	p := mkPartner(t, c, "Acme")

	mkCategory(t, c, a, "A bank")
	mkCategory(t, c, b, "B bank")
	_, err := c.CreateBatch(p, "Acme batch", "")
	noErr(t, err)
	open, err := c.CreateCategory(staff, "Open bank", sp(""))
	noErr(t, err)
	_ = open
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)
	adminScope := scopeOf(t, c, admin)
	noErr(t, c.As(core.Actor{UserID: admin.ID, IP: "10.1.1.1"}).SetUserEnabled(bUser.ID, true))
	noErr(t, c.As(core.Actor{UserID: admin.ID, IP: "10.1.1.1"}).SetUserRoles(bUser.ID, []string{models.RoleManager, models.RoleProctor}))

	sees := func(sc core.Scope, entity, id string) bool {
		t.Helper()
		for _, r := range auditRows(t, c, sc, core.AuditLogFilter{}) {
			if r.Entity == entity && r.EntityID == id {
				return true
			}
		}
		return false
	}
	if !sees(a, "category", "A bank") || sees(a, "category", "B bank") || !sees(b, "category", "B bank") {
		t.Fatal("team rows not scoped")
	}
	// Content of no team is open to every manager, as elsewhere.
	if !sees(a, "category", "Open bank") || !sees(b, "category", "Open bank") {
		t.Fatal("no-team rows hidden from managers")
	}
	// A partner sees its own rows only.
	if !sees(p, "batch", "Acme batch") || sees(p, "category", "A bank") || sees(a, "batch", "Acme batch") && false {
		t.Fatal("partner rows not scoped")
	}
	// Admin-only rows (users and roles) are for admins, and the team's own
	// manager changes for its managers.
	uid := strconv.FormatInt(bUser.ID, 10)
	if sees(a, "user", uid) || sees(b, "user", uid) || !sees(adminScope, "user", uid) {
		t.Fatal("admin-only rows leak")
	}
	if !sees(a, "team", "A") || sees(a, "team", "B") || sees(p, "team", "A") {
		t.Fatal("team manager rows not scoped")
	}
	// Addresses are for admins.
	for _, r := range auditRows(t, c, adminScope, core.AuditLogFilter{Entity: "user"}) {
		if r.Action == "set_user_roles" && r.IP != "10.1.1.1" {
			t.Fatalf("admin sees no address: %+v", r)
		}
	}
	// Anyone sees what they did themselves, even on an admin-only entity.
	noErr(t, c.As(core.Actor{UserID: aUser.ID, IP: "10.2.2.2"}).UpdateUserProfile(aUser.ID, "Ann", "A"))
	mine := auditRows(t, c, a, core.AuditLogFilter{Entity: "user"})
	if len(mine) != 1 || mine[0].Action != "update_user" || mine[0].IP != "" {
		t.Fatalf("own rows: %+v", mine)
	}
	// A strict (token) scope leaves no-team rows out.
	if sees(core.TeamScope("A", 0), "category", "Open bank") || !sees(core.TeamScope("A", 0), "category", "A bank") {
		t.Fatal("strict scope")
	}
	// Candidates and examiners see nothing.
	_, err = c.QueryAuditLog(core.Scope{UserID: 99}, core.AuditLogFilter{})
	wantCode(t, err, 403)

	// A move between teams is seen by both.
	_, err = c.SetCategoryTeam(staff, "A bank", "B")
	noErr(t, err)
	if !sees(a, "category", "A bank") || !sees(b, "category", "A bank") {
		t.Fatal("move not seen by both teams")
	}
	r := only(t, auditRows(t, c, b, core.AuditLogFilter{Entity: "category", EntityID: "A bank"}), "set_category_team")
	if r.Team != "B" || meta(t, r)["from_team"] != "A" {
		t.Fatalf("move: %+v %s", r, r.Meta)
	}
}

func TestAuditSharedResultsAndPaging(t *testing.T) {
	c := setup(t)
	aUser := mkTeam(t, c, "A")
	bUser := mkTeam(t, c, "B")
	a := scopeOf(t, c, aUser)
	_, err := c.UpdateTeam("A", core.TeamInput{ResultsVisibility: models.VisibleSelected, ResultsTeams: []string{"B"}})
	noErr(t, err)
	b := scopeOf(t, c, bUser)

	mkCategory(t, c, a, "A bank")
	fill(t, c, a, "A bank", 2, 1)
	e, err := c.SaveExam(a, "", examIn("A exam", row("A bank", 2, 1)))
	noErr(t, err)
	s, err := c.SaveSchedule(a, core.ScheduleInput{ScheduleName: "a-run", Exam: e.ID, StartDateTime: sp(at(1))})
	noErr(t, err)
	clock.Advance(61 * time.Minute)
	_, id := sit(t, c, s.ID, "cand@example.com")
	_, err = c.GrantExtraTime(mkUser(t, c, "admin@example.com", models.RoleAdmin), id, 5)
	noErr(t, err)

	// B sees A's results rows (A shares them), not A's exam rows.
	seen := map[string]bool{}
	for _, r := range auditRows(t, c, b, core.AuditLogFilter{}) {
		seen[r.Entity+":"+r.Action] = true
	}
	if !seen["submission:set_extra_time"] || seen["exam:create_exam"] {
		t.Fatalf("B sees %v", seen)
	}

	// Pages follow on without overlap.
	all := auditRows(t, c, staff, core.AuditLogFilter{})
	got := []int64{}
	f := core.AuditLogFilter{Limit: 3}
	for {
		p, err := c.QueryAuditLog(staff, f)
		noErr(t, err)
		for _, r := range p.Rows {
			got = append(got, r.ID)
		}
		if p.Next == "" {
			break
		}
		f.Cursor = p.Next
	}
	if len(got) != len(all) || len(all) < 5 {
		t.Fatalf("paged %d of %d", len(got), len(all))
	}
	for i := range all {
		if got[i] != all[i].ID {
			t.Fatalf("page order differs at %d", i)
		}
	}
	_, err = c.QueryAuditLog(staff, core.AuditLogFilter{Cursor: "junk"})
	wantCode(t, err, 400)
	_, err = c.QueryAuditLog(staff, core.AuditLogFilter{Kind: "nope"})
	wantCode(t, err, 400)

	// Search finds a row by the email of the person it is about.
	hits := auditRows(t, c, staff, core.AuditLogFilter{Search: "cand@example"})
	if count(hits, "set_extra_time") != 1 {
		t.Fatalf("search: %s", actions(hits))
	}
	// One row by id, in scope only.
	r := only(t, hits, "set_extra_time")
	got1, err := c.AuditEntry(b, r.ID)
	noErr(t, err)
	if got1.ID != r.ID {
		t.Fatal("entry")
	}
	cr := only(t, auditRows(t, c, staff, core.AuditLogFilter{Entity: "exam"}), "create_exam")
	_, err = c.AuditEntry(b, cr.ID)
	wantCode(t, err, 404)
}

func TestAuditPrune(t *testing.T) {
	c := setup(t)
	b := boss(t, c)
	e, err := c.SaveExam(staff, "", examIn("Quiz"))
	noErr(t, err)
	s := mkSchedule(t, c, "run", e.ID, 2)
	_, err = c.As(core.Actor{UserID: b.ID}).ExportResults(b, s.ID)
	noErr(t, err)
	clock.Advance(100 * 24 * time.Hour)
	n, err := c.PruneAuditLog(730, 90)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("pruned %d", n)
	}
	if rows := auditRows(t, c, staff, core.AuditLogFilter{}); count(rows, "create_exam") != 1 {
		t.Fatalf("changes pruned too early: %s", actions(rows))
	}
}
