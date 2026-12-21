package web_test

import (
	"strings"
	"testing"
)

func TestAppSettingsBrandEveryPage(t *testing.T) {
	e := newAdminEnv(t)
	logo := "/uploads/" + strings.Repeat("a", 20) + ".png"
	dark := "/uploads/" + strings.Repeat("b", 20) + ".png"
	icon := "/uploads/" + strings.Repeat("c", 20) + ".png"

	// Before anything is saved: Invigil's own branding.
	page := e.browser().get("/login").body
	if !strings.Contains(page, "<title>Log in - Invigil</title>") || !strings.Contains(page, "/static/img/favicon.svg") || strings.Contains(page, "--primary") {
		t.Fatalf("default login page:\n%s", page)
	}

	resp := obj(t, must(t, e.admin.ad("save_settings", map[string]any{
		"site": map[string]any{"name": "Acme Exams", "logo": logo, "logo_dark": dark, "favicon": icon,
			"contact_email": "help@example.com", "timezone": "Asia/Kolkata", "accent_color": "#aa3300", "default_theme": "dark"},
	})))
	site := obj(t, obj(t, resp["settings"])["site"])
	if site["name"] != "Acme Exams" || site["timezone"] != "Asia/Kolkata" || obj(t, resp["site_defaults"])["name"] != "Invigil" {
		t.Fatalf("saved: %v", resp)
	}

	// The console layout (login) and the older base layout (verify).
	for _, path := range []string{"/login", "/verify-certificate"} {
		page := e.browser().get(path).body
		for _, want := range []string{
			"- Acme Exams</title>", `src="` + logo + `"`, `href="` + icon + `"`, "mailto:help@example.com",
			`"timezone":"Asia/Kolkata"`, "--primary: light-dark(#aa3300",
		} {
			if !strings.Contains(page, want) {
				t.Errorf("%s lacks %s", path, want)
			}
		}
		if strings.Contains(page, "invigil-logo.svg") {
			t.Errorf("%s still shows the Invigil logo", path)
		}
	}
	if page := e.browser().get("/login").body; !strings.Contains(page, `src="`+dark+`"`) || !strings.Contains(page, `t = "dark"`) {
		t.Errorf("login page lacks the dark logo or default theme:\n%s", page)
	}

	// Refused: nothing written into a style element or image source that
	// was not checked.
	for _, bad := range []map[string]any{
		{"accent_color": "#fff;}body{display:none"},
		{"logo": "https://evil.example.com/x.png"},
		{"timezone": "Nowhere/Land"},
	} {
		if r := e.admin.ad("save_settings", map[string]any{"site": bad}); r.code != 400 {
			t.Errorf("saved %v: %d %s", bad, r.code, r.body)
		}
	}
	if page := e.browser().get("/login").body; !strings.Contains(page, "Acme Exams") {
		t.Fatal("a refused save changed the site")
	}

	// Saving other settings without the site section keeps it.
	must(t, e.admin.ad("save_settings", map[string]any{"x_share_text": "hi"}))
	if page := e.browser().get("/login").body; !strings.Contains(page, "Acme Exams") {
		t.Fatal("saving other settings dropped the site settings")
	}
}
