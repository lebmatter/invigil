package core

import (
	"html/template"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lebmatter/invigil/models"
)

// DefaultSiteName is the name of a site that has none in its settings or
// config file.
const DefaultSiteName = "Invigil"

const (
	siteCacheKey = "settings:site"
	// siteCacheTTL bounds how long another server of the same site shows
	// the old branding after an admin saves it; the server that saved it
	// shows the new one at once.
	siteCacheTTL = 30 * time.Second

	maxSiteNameLen = 100
)

var accentColorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// Site is the branding in effect: the saved App settings with every empty
// field filled from the config file or the built-in default.
type Site struct {
	models.SiteSettings
	// Location is Timezone loaded; the server's own zone when none is set.
	Location *time.Location `json:"-"`
	// footer is FooterHTML parsed; nil draws the default footer.
	footer *template.Template
}

// Site returns the branding in effect. It is read on every page, so it is
// cached for a short while; SaveSettings replaces the cached copy.
func (c *Core) Site() Site {
	if v, ok := c.cache.Get(siteCacheKey); ok {
		if s, ok := v.(Site); ok {
			return s
		}
	}
	st, err := c.GetSettings()
	if err != nil {
		// Defaults, not cached, so the saved values show once the
		// database answers again.
		return c.siteFrom(models.SiteSettings{})
	}
	s := c.siteFrom(st.Site)
	c.cache.Set(siteCacheKey, s, siteCacheTTL)
	return s
}

// SiteName is the name of the site, as shown in titles and emails.
func (c *Core) SiteName() string { return c.Site().Name }

// Location is the site's time zone (Admin > Settings > App).
func (c *Core) Location() *time.Location { return c.Site().Location }

func (c *Core) siteName() string { return c.SiteName() }

func (c *Core) siteFrom(s models.SiteSettings) Site {
	if s.Name == "" {
		s.Name = c.opt.SiteName
	}
	if s.Name == "" {
		s.Name = DefaultSiteName
	}
	if s.LogoDark == "" {
		s.LogoDark = s.Logo
	}
	if s.DefaultTheme == "" {
		s.DefaultTheme = models.ThemeLight
	}
	loc := time.Local
	if s.Timezone != "" {
		if l, err := time.LoadLocation(s.Timezone); err == nil {
			loc = l
		} else {
			s.Timezone = ""
		}
	}
	if s.Timezone == "" {
		s.Timezone = serverZoneName()
	}
	site := Site{SiteSettings: s, Location: loc}
	if strings.TrimSpace(s.FooterHTML) != "" {
		if t, err := parseFooter(s.FooterHTML); err == nil {
			site.footer = t
		}
	}
	return site
}

// serverZoneName names the server's own zone for the browser: the TZ
// variable when it names a zone, else UTC when that is what the server
// runs in, else "" (the browser then uses the visitor's zone).
func serverZoneName() string {
	if tz := strings.TrimPrefix(os.Getenv("TZ"), ":"); tz != "" && !strings.HasPrefix(tz, "/") {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	if name, off := time.Now().Zone(); off == 0 && (name == "UTC" || name == "GMT") {
		return "UTC"
	}
	return ""
}

// cleanSite trims and checks the App settings before they are saved.
func cleanSite(s models.SiteSettings) (models.SiteSettings, error) {
	s.Name = strings.Join(strings.Fields(s.Name), " ")
	s.Logo = strings.TrimSpace(s.Logo)
	s.LogoDark = strings.TrimSpace(s.LogoDark)
	s.Favicon = strings.TrimSpace(s.Favicon)
	s.ContactEmail = strings.TrimSpace(s.ContactEmail)
	s.Timezone = strings.TrimSpace(s.Timezone)
	s.AccentColor = strings.ToLower(strings.TrimSpace(s.AccentColor))
	s.DefaultTheme = strings.TrimSpace(s.DefaultTheme)
	if strings.TrimSpace(s.FooterHTML) == "" {
		s.FooterHTML = ""
	}

	if utf8.RuneCountInString(s.Name) > maxSiteNameLen {
		return s, Invalid("The site name can be at most %d characters", maxSiteNameLen)
	}
	for _, img := range []string{s.Logo, s.LogoDark, s.Favicon} {
		if !ValidImageRef(img) {
			return s, Invalid("Upload the logo and favicon as images")
		}
	}
	if s.ContactEmail != "" {
		e, err := NormalizeEmail(s.ContactEmail)
		if err != nil {
			return s, Invalid("Invalid contact email: %s", s.ContactEmail)
		}
		s.ContactEmail = e
	}
	if s.Timezone != "" {
		// Local names whatever zone the server happens to be in; a saved
		// zone must name the same place on every server.
		if s.Timezone == "Local" {
			return s, Invalid("Unknown time zone: %s", s.Timezone)
		}
		if _, err := time.LoadLocation(s.Timezone); err != nil {
			return s, Invalid("Unknown time zone: %s", s.Timezone)
		}
	}
	if s.AccentColor != "" && !accentColorRe.MatchString(s.AccentColor) {
		return s, Invalid("The accent colour must be written as #rrggbb")
	}
	switch s.DefaultTheme {
	case "", models.ThemeLight, models.ThemeDark, models.ThemeSystem:
	default:
		return s, Invalid("Unknown theme: %s", s.DefaultTheme)
	}
	if s.FooterHTML != "" {
		if err := checkFooter(s.FooterHTML); err != nil {
			return s, err
		}
	}
	return s, nil
}

// withSiteDefaults adds the site's name and contact email to an email's
// values, unless the caller already gave them.
func (c *Core) withSiteDefaults(data map[string]any) map[string]any {
	out := make(map[string]any, len(data)+2)
	for k, v := range data {
		out[k] = v
	}
	site := c.Site()
	if _, ok := out["SiteName"]; !ok {
		out["SiteName"] = site.Name
	}
	if _, ok := out["ContactEmail"]; !ok {
		out["ContactEmail"] = site.ContactEmail
	}
	return out
}

// ParseTime reads a date and time the frontend sent; one without a zone
// is read in the site's time zone (ParseTimeIn).
func (c *Core) ParseTime(s string) (time.Time, error) {
	return ParseTimeIn(s, c.Location())
}

// SiteDefaults is the branding of a site with no App settings saved.
func (c *Core) SiteDefaults() Site { return c.siteFrom(models.SiteSettings{}) }
