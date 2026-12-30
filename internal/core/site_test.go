package core_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestSiteDefaults(t *testing.T) {
	c := setup(t)
	s := c.Site()
	if s.Name != core.DefaultSiteName || s.Location != time.Local || s.DefaultTheme != models.ThemeLight || s.Logo != "" {
		t.Fatalf("defaults: %+v", s)
	}
	c2 := core.New(tdb.DB, tdb.Queries, core.Opt{SiteName: "Acme Exams", Now: clock.Now})
	if got := c2.SiteName(); got != "Acme Exams" {
		t.Fatalf("config name: %q", got)
	}
}

func TestSaveSiteSettings(t *testing.T) {
	c := setup(t)
	logo := "/uploads/" + strings.Repeat("a", 20) + ".png"
	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{
		Name: "  Acme   Exams ", Logo: logo, ContactEmail: " Help@Example.com ", Timezone: "Asia/Kolkata",
		AccentColor: "#AA3300", DefaultTheme: models.ThemeSystem,
	}}))
	s := c.Site()
	if s.Name != "Acme Exams" || s.Logo != logo || s.LogoDark != logo || s.ContactEmail != "help@example.com" ||
		s.Timezone != "Asia/Kolkata" || s.Location.String() != "Asia/Kolkata" || s.AccentColor != "#aa3300" || s.DefaultTheme != models.ThemeSystem {
		t.Fatalf("saved site: %+v", s)
	}
	// Saved as typed, so the form shows what the admin chose.
	st, err := c.GetSettings()
	noErr(t, err)
	if st.Site.LogoDark != "" || st.Site.Name != "Acme Exams" {
		t.Fatalf("stored: %+v", st.Site)
	}

	// A time without a zone is read in the site's zone, and API dates are
	// written in it.
	tm, err := c.ParseTime("2026-03-01 10:00")
	noErr(t, err)
	if want := time.Date(2026, 3, 1, 4, 30, 0, 0, time.UTC); !tm.Equal(want) {
		t.Fatalf("parsed %v, want %v", tm, want)
	}
	b, _ := json.Marshal(models.NewDateTime(tm))
	if string(b) != `"2026-03-01 10:00:00"` {
		t.Fatalf("DateTime written as %s", b)
	}

	// Emails get the name and contact address unless given their own.
	noErr(t, c.InstallDefaultEmailTemplates())
	noErr(t, c.SaveEmailTemplate(models.EmailTemplate{ID: core.TplResetPassword,
		Subject: "Reset your {{ .SiteName }} password", Body: "<p>{{ .Name }}, write to {{ .ContactEmail }}</p>"}))
	subject, body, err := c.RenderEmail(core.TplResetPassword, map[string]any{"Name": "Eve"})
	noErr(t, err)
	if subject != "Reset your Acme Exams password" || !strings.Contains(body, "<p>Eve, write to help@example.com</p>") {
		t.Fatalf("email: %q %q", subject, body)
	}
}

func TestSaveSiteSettingsRefused(t *testing.T) {
	c := setup(t)
	for _, s := range []models.SiteSettings{
		{Name: strings.Repeat("x", 101)},
		{Logo: "https://evil.example.com/logo.png"},
		{Favicon: "javascript:alert(1)"},
		{LogoDark: "/uploads/../../etc/passwd"},
		{ContactEmail: "not an email"},
		{Timezone: "Mars/Olympus"},
		{Timezone: "Local"},
		{AccentColor: "red"},
		{AccentColor: "#fff;}body{display:none"},
		{DefaultTheme: "neon"},
	} {
		wantCode(t, c.SaveSettings(models.Settings{Site: s}), 400)
	}
	if c.SiteName() != core.DefaultSiteName {
		t.Fatal("a refused save changed the site")
	}
}
