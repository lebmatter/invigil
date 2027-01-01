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

func TestSiteFooter(t *testing.T) {
	c := setup(t)
	// No footer saved: the default, with the site's values.
	f := string(c.Site().Footer(false))
	if !strings.Contains(f, `<a href="/open-exams">Open exams</a>`) || strings.Contains(f, "/my-exams") || !strings.Contains(f, core.DefaultSiteName) {
		t.Fatalf("default footer: %s", f)
	}
	if !strings.Contains(string(c.Site().Footer(true)), `href="/my-exams"`) {
		t.Fatal("default footer misses My exams for a logged-in visitor")
	}

	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{
		Name: "Acme", ContactEmail: "help@example.com",
		FooterHTML: `<span>{{ .SiteName }} {{ .Year }}</span>{{ if .LoggedIn }}<b>in</b>{{ end }} <a href="mailto:{{ .ContactEmail }}">{{ .ContactEmail }}</a>`,
	}}))
	f = string(c.Site().Footer(true))
	want := "<span>Acme " + strconv.Itoa(time.Now().Year()) + `</span><b>in</b> <a href="mailto:help@example.com">help@example.com</a>`
	if f != want {
		t.Fatalf("saved footer:\n got %s\nwant %s", f, want)
	}

	// Values are escaped; a footer that does not parse or names an unknown
	// field is refused.
	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{Name: "<b>A</b>", FooterHTML: "{{ .SiteName }}"}}))
	if got := string(c.Site().Footer(false)); got != "&lt;b&gt;A&lt;/b&gt;" {
		t.Fatalf("escaping: %s", got)
	}
	for _, bad := range []string{"{{ .SiteName ", "{{ .User.Email }}", "{{ template \"x\" }}"} {
		if err := c.SaveSettings(models.Settings{Site: models.SiteSettings{FooterHTML: bad}}); err == nil || !strings.Contains(err.Error(), "footer") {
			t.Errorf("%q: %v", bad, err)
		}
	}

	// Blank is the default again.
	noErr(t, c.SaveSettings(models.Settings{Site: models.SiteSettings{FooterHTML: "  \n "}}))
	if !strings.Contains(string(c.Site().Footer(false)), "Verify a certificate") {
		t.Fatal("blank footer is not the default")
	}
}
