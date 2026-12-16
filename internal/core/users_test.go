package core_test

import (
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// mkUser creates a user with the given roles and fails the test on error.
func mkUser(t *testing.T, c *core.Core, email string, roles ...string) *models.User {
	t.Helper()
	u, err := c.CreateUser(core.NewUser{Email: email, FirstName: "Test", LastName: "User", Roles: roles})
	noErr(t, err)
	return u
}

func TestNormalizeEmail(t *testing.T) {
	good := map[string]string{
		"  A.B@Example.COM ": "a.b@example.com",
		"x@y.io":             "x@y.io",
	}
	for in, want := range good {
		got, err := core.NormalizeEmail(in)
		if err != nil || got != want {
			t.Errorf("NormalizeEmail(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "nope", "a@b", "Name <a@b.com>", "a@b.com, c@d.com", "a b@c.com"} {
		if _, err := core.NormalizeEmail(in); err == nil {
			t.Errorf("NormalizeEmail(%q) accepted an invalid address", in)
		}
	}
}

func TestCreateAndGetUser(t *testing.T) {
	c := setup(t)

	u, err := c.CreateUser(core.NewUser{Email: " Asha@Example.com ", FirstName: "Asha", LastName: "Rao",
		Roles: []string{models.RoleCandidate, models.RoleProctor}})
	noErr(t, err)
	if u.Email != "asha@example.com" || u.FullName != "Asha Rao" || !u.Enabled {
		t.Fatalf("unexpected user: %+v", u)
	}
	if !u.HasRole(models.RoleCandidate) || !u.HasRole(models.RoleProctor) || u.HasRole(models.RoleAdmin) {
		t.Fatalf("unexpected roles: %v", u.Roles)
	}
	if u.IsStaff() {
		t.Fatal("candidate reported as staff")
	}
	if u.LastLogin != nil || u.PasswordHash != "" {
		t.Fatal("new user should have no login and no password")
	}

	// Lookups are case-insensitive.
	got, err := c.GetUserByEmail("ASHA@example.COM")
	noErr(t, err)
	if got.ID != u.ID {
		t.Fatal("case-insensitive lookup returned a different user")
	}

	// Duplicate email, differing only by case.
	_, err = c.CreateUser(core.NewUser{Email: "ASHA@EXAMPLE.COM"})
	wantCode(t, err, 409)

	_, err = c.CreateUser(core.NewUser{Email: "not-an-email"})
	wantCode(t, err, 400)
	_, err = c.CreateUser(core.NewUser{Email: "b@example.com", Roles: []string{"root"}})
	wantCode(t, err, 400)

	// With no names the full name falls back to the email.
	n, err := c.CreateUser(core.NewUser{Email: "noname@example.com"})
	noErr(t, err)
	if n.FullName != "noname@example.com" {
		t.Fatalf("full name fallback = %q", n.FullName)
	}

	_, err = c.GetUser(999999)
	wantCode(t, err, 404)
	_, err = c.GetUserByEmail("missing@example.com")
	wantCode(t, err, 404)

	var nilUser *models.User
	if nilUser.HasRole(models.RoleAdmin) {
		t.Fatal("nil user has a role")
	}
}

func TestGetOrCreateUser(t *testing.T) {
	c := setup(t)
	u1, created, err := c.GetOrCreateUser(core.NewUser{Email: "new@example.com", FirstName: "New"})
	noErr(t, err)
	if !created {
		t.Fatal("expected the user to be created")
	}
	u2, created, err := c.GetOrCreateUser(core.NewUser{Email: "NEW@example.com"})
	noErr(t, err)
	if created || u2.ID != u1.ID {
		t.Fatal("expected the existing user to be returned")
	}
	_, _, err = c.GetOrCreateUser(core.NewUser{Email: "bad"})
	wantCode(t, err, 400)
}

func TestAllowedEmailDomains(t *testing.T) {
	c := setup(t)
	noErr(t, c.SaveSettings(models.Settings{AllowedEmailDomains: []string{" Example.com ", "", "corp.io"}}))

	s, err := c.GetSettings()
	noErr(t, err)
	if len(s.AllowedEmailDomains) != 2 || s.AllowedEmailDomains[0] != "example.com" {
		t.Fatalf("domains not normalised: %v", s.AllowedEmailDomains)
	}

	mkUser(t, c, "ok@example.com")
	mkUser(t, c, "ok@CORP.io")
	_, err = c.CreateUser(core.NewUser{Email: "nope@other.com"})
	wantCode(t, err, 400)
	// A subdomain or a lookalike suffix is a different domain.
	_, err = c.CreateUser(core.NewUser{Email: "x@evilexample.com"})
	wantCode(t, err, 400)
	_, err = c.CreateUser(core.NewUser{Email: "x@sub.example.com"})
	wantCode(t, err, 400)

	wantCode(t, c.SaveSettings(models.Settings{AllowedEmailDomains: []string{"a@b.com"}}), 400)
	wantCode(t, c.SaveSettings(models.Settings{AllowedEmailDomains: []string{"nodot"}}), 400)

	// Clearing the list allows any domain again.
	noErr(t, c.SaveSettings(models.Settings{}))
	mkUser(t, c, "anyone@other.com")
}

func TestSettingsDefaultsAndRoundTrip(t *testing.T) {
	c := setup(t)
	s, err := c.GetSettings()
	noErr(t, err)
	if s.AllowedEmailDomains == nil || len(s.AllowedEmailDomains) != 0 {
		t.Fatal("default settings should have an empty, non-nil domain list")
	}
	noErr(t, c.SaveSettings(models.Settings{LinkedinShareText: "li", XShareText: "x", DefaultTextModel: "m"}))
	s, err = c.GetSettings()
	noErr(t, err)
	if s.LinkedinShareText != "li" || s.XShareText != "x" || s.DefaultTextModel != "m" {
		t.Fatalf("settings did not round-trip: %+v", s)
	}
}

func TestQueryUsers(t *testing.T) {
	c := setup(t)
	mkUser(t, c, "alice@example.com", models.RoleCandidate)
	mkUser(t, c, "bob@example.com", models.RoleCandidate, models.RoleProctor)
	mkUser(t, c, "carol@example.com", models.RoleManager)

	all, total, err := c.QueryUsers("", "", 0, 0)
	noErr(t, err)
	if total != 3 || len(all) != 3 {
		t.Fatalf("got %d/%d users, want 3", len(all), total)
	}

	res, total, err := c.QueryUsers("ALI", "", 0, 10)
	noErr(t, err)
	if total != 1 || res[0].Email != "alice@example.com" {
		t.Fatalf("search by email fragment failed: %+v", res)
	}

	res, total, err = c.QueryUsers("", models.RoleCandidate, 0, 10)
	noErr(t, err)
	if total != 2 {
		t.Fatalf("role filter returned %d, want 2", total)
	}

	// Pagination keeps the unpaginated total.
	res, total, err = c.QueryUsers("", "", -5, 1)
	noErr(t, err)
	if len(res) != 1 || total != 3 {
		t.Fatalf("pagination: len=%d total=%d", len(res), total)
	}

	res, total, err = c.QueryUsers("nobody-matches", "", 0, 10)
	noErr(t, err)
	if total != 0 || res == nil || len(res) != 0 {
		t.Fatal("an empty result should be an empty, non-nil slice")
	}
}

func TestUpdateProfileAndEnable(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "p@example.com")

	noErr(t, c.UpdateUserProfile(u.ID, " Priya ", " K "))
	got, _ := c.GetUser(u.ID)
	if got.FirstName != "Priya" || got.FullName != "Priya K" {
		t.Fatalf("profile not updated: %+v", got)
	}
	wantCode(t, c.UpdateUserProfile(u.ID, " ", "x"), 400)
	wantCode(t, c.UpdateUserProfile(424242, "A", "B"), 404)

	noErr(t, c.SetUserEnabled(u.ID, false))
	got, _ = c.GetUser(u.ID)
	if got.Enabled {
		t.Fatal("user still enabled")
	}
	noErr(t, c.SetUserEnabled(u.ID, true))
	wantCode(t, c.SetUserEnabled(424242, true), 404)
	wantCode(t, c.SetUserEnabled(424242, false), 404)
}

func TestRoles(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "r@example.com")

	noErr(t, c.AddUserRoles(u.ID, models.RoleCandidate, models.RoleEvaluator))
	// Granting an existing role is a no-op.
	noErr(t, c.AddUserRoles(u.ID, models.RoleCandidate))
	got, _ := c.GetUser(u.ID)
	if len(got.Roles) != 2 {
		t.Fatalf("roles = %v", got.Roles)
	}
	wantCode(t, c.AddUserRoles(u.ID, "superuser"), 400)
	wantCode(t, c.AddUserRoles(424242, models.RoleCandidate), 404)

	noErr(t, c.RemoveUserRole(u.ID, models.RoleEvaluator))
	got, _ = c.GetUser(u.ID)
	if got.HasRole(models.RoleEvaluator) {
		t.Fatal("role not removed")
	}

	noErr(t, c.SetUserRoles(u.ID, []string{models.RoleManager, models.RolePartner}))
	got, _ = c.GetUser(u.ID)
	if len(got.Roles) != 2 || !got.IsStaff() || got.HasRole(models.RoleCandidate) {
		t.Fatalf("roles not replaced: %v", got.Roles)
	}
	wantCode(t, c.SetUserRoles(u.ID, []string{"bogus"}), 400)
	wantCode(t, c.SetUserRoles(424242, []string{models.RoleCandidate}), 404)
}

func TestLastAdminIsProtected(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)

	wantCode(t, c.RemoveUserRole(admin.ID, models.RoleAdmin), 409)
	wantCode(t, c.SetUserRoles(admin.ID, []string{models.RoleManager}), 409)
	wantCode(t, c.SetUserEnabled(admin.ID, false), 409)
	// Keeping admin while changing other roles is fine.
	noErr(t, c.SetUserRoles(admin.ID, []string{models.RoleAdmin, models.RoleManager}))

	// A disabled second admin does not count.
	second := mkUser(t, c, "admin2@example.com", models.RoleAdmin)
	noErr(t, c.SetUserEnabled(second.ID, false))
	wantCode(t, c.RemoveUserRole(admin.ID, models.RoleAdmin), 409)

	noErr(t, c.SetUserEnabled(second.ID, true))
	noErr(t, c.RemoveUserRole(admin.ID, models.RoleAdmin))
	got, _ := c.GetUser(admin.ID)
	if got.HasRole(models.RoleAdmin) {
		t.Fatal("admin role not removed once another admin exists")
	}
}

func TestPasswordAndAuthenticate(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "login@example.com")

	// No password set yet: login must fail, including with an empty password.
	_, err := c.Authenticate("login@example.com", "")
	wantCode(t, err, 401)

	wantCode(t, c.SetPassword(u.ID, "short"), 400)
	long := make([]byte, 73)
	for i := range long {
		long[i] = 'a'
	}
	wantCode(t, c.SetPassword(u.ID, string(long)), 400)
	wantCode(t, c.SetPassword(424242, "long-enough-pw"), 404)

	noErr(t, c.SetPassword(u.ID, "correct horse battery"))
	got, _ := c.GetUser(u.ID)
	if got.PasswordHash == "" || got.PasswordHash == "correct horse battery" {
		t.Fatal("password was not hashed")
	}

	au, err := c.Authenticate("LOGIN@example.com", "correct horse battery")
	noErr(t, err)
	if au.ID != u.ID {
		t.Fatal("authenticated as a different user")
	}
	got, _ = c.GetUser(u.ID)
	if got.LastLogin == nil {
		t.Fatal("last login not recorded")
	}

	_, err = c.Authenticate("login@example.com", "wrong password")
	wantCode(t, err, 401)
	_, err = c.Authenticate("login@example.com", string(long))
	wantCode(t, err, 401)
	_, err = c.Authenticate("ghost@example.com", "whatever12")
	wantCode(t, err, 401)

	// A disabled account cannot log in, and the error does not say why.
	noErr(t, c.SetUserEnabled(u.ID, false))
	_, err = c.Authenticate("login@example.com", "correct horse battery")
	wantCode(t, err, 401)
	if err.Error() != "Invalid email or password" {
		t.Fatalf("login error leaks the reason: %q", err.Error())
	}
}

func TestChangePassword(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "chg@example.com")

	// No password yet: the current password is not required.
	noErr(t, c.ChangePassword(u.ID, "", "first password 1"))
	wantCode(t, c.ChangePassword(u.ID, "", "second password 2"), 400)
	wantCode(t, c.ChangePassword(u.ID, "wrong", "second password 2"), 400)
	wantCode(t, c.ChangePassword(u.ID, string(make([]byte, 100)), "second password 2"), 400)
	wantCode(t, c.ChangePassword(u.ID, "first password 1", "short"), 400)
	noErr(t, c.ChangePassword(u.ID, "first password 1", "second password 2"))

	_, err := c.Authenticate("chg@example.com", "first password 1")
	wantCode(t, err, 401)
	_, err = c.Authenticate("chg@example.com", "second password 2")
	noErr(t, err)
	wantCode(t, c.ChangePassword(424242, "x", "whatever pass"), 404)
}

func TestPasswordTokens(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "tok@example.com")

	tok, err := c.CreatePasswordToken(u.ID, time.Hour)
	noErr(t, err)

	// The raw token is never stored.
	var stored string
	noErr(t, tdb.Get(&stored, `SELECT token_hash FROM password_tokens`))
	if stored == tok || stored != core.HashToken(tok) {
		t.Fatal("token must be stored only as its hash")
	}

	pu, err := c.PasswordTokenUser(tok)
	noErr(t, err)
	if pu.ID != u.ID {
		t.Fatal("token resolved to a different user")
	}
	_, err = c.PasswordTokenUser("garbage")
	wantCode(t, err, 400)

	_, err = c.ResetPasswordWithToken(tok, "short")
	wantCode(t, err, 400)
	_, err = c.ResetPasswordWithToken(tok, string(make([]byte, 80)))
	wantCode(t, err, 400)
	// A rejected password must not burn the token.
	_, err = c.PasswordTokenUser(tok)
	noErr(t, err)

	other, err := c.CreatePasswordToken(u.ID, time.Hour)
	noErr(t, err)

	ru, err := c.ResetPasswordWithToken(tok, "a brand new password")
	noErr(t, err)
	if ru.ID != u.ID {
		t.Fatal("reset returned a different user")
	}
	_, err = c.Authenticate("tok@example.com", "a brand new password")
	noErr(t, err)

	// Single use, and every other outstanding token is revoked.
	_, err = c.ResetPasswordWithToken(tok, "another password 1")
	wantCode(t, err, 400)
	_, err = c.ResetPasswordWithToken(other, "another password 2")
	wantCode(t, err, 400)

	// Expiry.
	exp, err := c.CreatePasswordToken(u.ID, time.Hour)
	noErr(t, err)
	clock.Advance(time.Hour + time.Second)
	_, err = c.PasswordTokenUser(exp)
	wantCode(t, err, 400)
	_, err = c.ResetPasswordWithToken(exp, "expired password 1")
	wantCode(t, err, 400)

	_, err = c.CreatePasswordToken(424242, time.Hour)
	wantCode(t, err, 404)
}

func TestOIDCSubject(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "sso@example.com")
	mkUser(t, c, "other@example.com")

	// Users without a subject must never match an empty subject.
	_, err := c.GetUserByOIDCSubject("")
	wantCode(t, err, 404)

	noErr(t, c.LinkOIDCSubject(u.ID, "sub-123"))
	got, err := c.GetUserByOIDCSubject("sub-123")
	noErr(t, err)
	if got.ID != u.ID {
		t.Fatal("subject resolved to a different user")
	}
	_, err = c.GetUserByOIDCSubject("sub-unknown")
	wantCode(t, err, 404)
	wantCode(t, c.LinkOIDCSubject(424242, "x"), 404)
	noErr(t, c.RecordLogin(u.ID))
}
