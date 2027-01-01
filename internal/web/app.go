// Package web is Invigil's HTTP layer: routing, rendering and the JSON API.
package web

import (
	"errors"
	"html/template"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/knadh/stuffbin"
	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/mailer"
	"github.com/lebmatter/invigil/internal/mcp"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/internal/payments"
	"github.com/lebmatter/invigil/internal/realtime"
	"github.com/lebmatter/invigil/internal/rest"
	"github.com/lebmatter/invigil/models"
)

const csrfKey = "csrf"

// Config holds the HTTP layer's settings.
type Config struct {
	RootURL string
	// SecureCookies marks cookies HTTPS-only.
	SecureCookies bool
	// TrustedProxies are the reverse proxies, besides ones on this machine,
	// whose X-Forwarded-For header is believed.
	TrustedProxies []*net.IPNet
	// AI generates content in the studio. Nil or keyless disables it.
	AI *ai.Client
	// Hub carries realtime events to open pages. Nil turns /api/events off;
	// pages then rely on polling alone.
	Hub *realtime.Hub
	// EventPing is how often an idle event stream is pinged (default 25s).
	EventPing time.Duration
	// Configured is kept for callers that only report status; the settings
	// page itself computes status from the effective settings.
	Configured map[string]bool
	// Baseline integration settings from the config file and environment.
	// Admin settings saved in the database override them section by section.
	SMTP            mailer.Config
	Storage         media.StorageConfig
	OIDC            auth.OIDCConfig
	Payments        payments.Config
	UploadsProvider string
	// TransferTimeout is how long one recording upload or playback may
	// take (default a minute).
	TransferTimeout time.Duration
	// SMTPSender is the reloadable transport used by the mailer worker.
	SMTPSender *mailer.Switch
	// MCP configures the /mcp endpoint.
	MCP MCPConfig
	// API configures the REST API at /api/v1.
	API APIConfig
	// Demo is set on a public demo site.
	Demo DemoConfig
}

// APIConfig configures the REST API for integrations.
type APIConfig struct {
	Enabled       bool
	MaxBodySize   int64
	RatePerMinute int
	// Version is shown in the OpenAPI document.
	Version string
}

// MCPConfig configures the /mcp endpoint for AI agents.
type MCPConfig struct {
	Enabled       bool
	MaxBodySize   int64
	RatePerMinute int
	// Version is reported to MCP clients.
	Version string
}

// App wires the HTTP handlers to the domain layer.
type App struct {
	core *core.Core
	auth *auth.Auth
	fs   stuffbin.FileSystem
	tpl  *renderer
	cfg  Config
	lo   *log.Logger
	// assetVer is the release's asset version (assetVersion).
	assetVer string

	// bg tracks work done after the response (background), so shutdown
	// can wait for it. bgGate, set by tests only, holds that work back.
	bg     sync.WaitGroup
	bgMu   sync.Mutex
	bgGate chan struct{}
}

// background runs f after the handler has answered, so how long it takes
// cannot be read from the response time. Errors and panics are logged.
func (a *App) background(what string, f func() error) {
	a.bgMu.Lock()
	gate := a.bgGate
	a.bgMu.Unlock()
	a.bg.Add(1)
	go func() {
		defer a.bg.Done()
		defer func() {
			if r := recover(); r != nil {
				a.lo.Printf("error: %s: panic: %v", what, r)
			}
		}()
		if gate != nil {
			<-gate
		}
		if err := f(); err != nil {
			a.lo.Printf("error: %s: %v", what, err)
		}
	}()
}

// Wait blocks until the work handlers left running in the background is
// done. Call it after the server has stopped taking requests.
func (a *App) Wait() { a.bg.Wait() }

// New builds the App and parses its templates.
func New(co *core.Core, au *auth.Auth, fs stuffbin.FileSystem, cfg Config, lo *log.Logger) (*App, error) {
	ver, err := assetVersion(fs)
	if err != nil {
		return nil, err
	}
	tpl, err := newRenderer(fs, ver, co.Location)
	if err != nil {
		return nil, err
	}
	app := &App{core: co, auth: au, fs: fs, tpl: tpl, cfg: cfg, lo: lo, assetVer: ver}
	app.applyStoredIntegrations()
	return app, nil
}

// Echo returns the configured server.
func (a *App) Echo() *echo.Echo {
	e := echo.New()
	e.HideBanner = true
	e.HidePort = true
	e.HTTPErrorHandler = a.handleError
	e.IPExtractor = IPExtractor(a.cfg.TrustedProxies)

	e.Use(middleware.Recover())
	e.Use(middleware.BodyLimit("25M"))
	e.Use(middleware.SecureWithConfig(middleware.SecureConfig{
		XSSProtection:      "0",
		ContentTypeNosniff: "nosniff",
		XFrameOptions:      "SAMEORIGIN",
		ReferrerPolicy:     "strict-origin-when-cross-origin",
	}))

	// Static assets come straight from the embedded filesystem and need
	// neither a session nor a CSRF token.
	// The embedded filesystem also holds schema.sql, queries.sql and the
	// templates, so the cleaned path must stay under /static/.
	static := a.fs.FileServer()
	e.GET("/static/*", func(c echo.Context) error {
		p := path.Clean("/" + c.Request().URL.Path)
		if !strings.HasPrefix(p, "/static/") {
			return echo.NewHTTPError(http.StatusNotFound, "Not found")
		}
		r := c.Request().Clone(c.Request().Context())
		r.URL.Path = p
		cache := cacheUnversioned
		if r.URL.Query().Get("v") == a.assetVer {
			cache = cacheVersioned
		}
		c.Response().Header().Set("Cache-Control", cache)
		static.ServeHTTP(c.Response(), r)
		return nil
	})

	// The MCP endpoint takes API tokens, never the session cookie, so it
	// sits outside the session and CSRF group.
	if a.cfg.MCP.Enabled {
		srv := mcp.New(a.core, mcp.Options{
			RootURL: a.cfg.RootURL, MaxBodySize: a.cfg.MCP.MaxBodySize, RatePerMinute: a.cfg.MCP.RatePerMinute,
			Version: a.cfg.MCP.Version, Log: a.lo,
		})
		e.Any("/mcp", func(c echo.Context) error {
			srv.Serve(c.Response(), c.Request(), c.RealIP())
			return nil
		})
	} else {
		e.Any("/mcp", func(c echo.Context) error {
			return c.JSON(http.StatusNotFound, map[string]any{"error": "MCP is turned off on this site"})
		})
	}

	// The REST API, like MCP, takes team tokens only.
	if a.cfg.API.Enabled {
		srv := rest.New(a.core, rest.Options{
			RootURL: a.cfg.RootURL, MaxBodySize: a.cfg.API.MaxBodySize, RatePerMinute: a.cfg.API.RatePerMinute,
			Version: a.cfg.API.Version, Log: a.lo,
		})
		serve := func(c echo.Context) error {
			srv.Serve(c.Response(), c.Request(), c.RealIP())
			return nil
		}
		e.Any(rest.Prefix, serve)
		e.Any(rest.Prefix+"/*", serve)
	} else {
		off := func(c echo.Context) error {
			return c.JSON(http.StatusNotFound, map[string]any{"error": map[string]any{"code": "not_found", "message": "The REST API is turned off on this site"}})
		}
		e.Any(rest.Prefix, off)
		e.Any(rest.Prefix+"/*", off)
	}

	g := e.Group("")
	g.Use(middleware.CSRFWithConfig(middleware.CSRFConfig{
		TokenLookup:    "header:X-CSRF-Token",
		ContextKey:     csrfKey,
		CookieName:     "invigil_csrf",
		CookiePath:     "/",
		CookieHTTPOnly: true,
		CookieSecure:   a.cfg.SecureCookies,
		CookieSameSite: http.SameSiteLaxMode,
	}))
	g.Use(a.auth.Load)
	if a.cfg.Demo.Enabled {
		g.Use(demoGuard)
		g.POST("/api/auth/demo_login", a.apiDemoLogin)
	}

	a.routes(g)
	return e
}

func (a *App) routes(g *echo.Group) {
	login := auth.RequireLogin

	g.GET("/", func(c echo.Context) error { return c.Redirect(http.StatusFound, "/dashboard") })
	g.GET("/api/ping", func(c echo.Context) error { return ok(c, "pong") })

	// Auth pages.
	g.GET("/login", a.pageLogin)
	g.GET("/signup", a.pageSignup)
	g.GET("/forgot-password", a.pageForgotPassword)
	g.GET("/set-password", a.pageSetPassword)
	g.GET("/profile", a.pageProfile, login)
	g.GET("/auth/oidc/login", a.auth.OIDCStart)
	g.GET("/auth/oidc/callback", a.oidcCallback)

	// Auth API.
	g.POST("/api/auth/login", a.apiLogin)
	g.POST("/api/auth/logout", a.apiLogout)
	g.POST("/api/auth/signup", a.apiSignup)
	g.POST("/api/auth/forgot_password", a.apiForgotPassword)
	g.POST("/api/auth/set_password", a.apiSetPassword)
	g.POST("/api/auth/update_profile", a.apiUpdateProfile, login)
	g.POST("/api/auth/change_password", a.apiChangePassword, login)
	a.tokenRoutes(g)

	a.studioRoutes(g)
	a.submissionRoutes(g)
	a.examRoutes(g)
	a.sebRoutes(g)
	a.proctorRoutes(g)
	a.evaluateRoutes(g)
	a.adminRoutes(g)
	a.certificateRoutes(g)
	a.analyseRoutes(g)
	a.quizRoutes(g)
	a.trainingRoutes(g)
	a.monitorRoutes(g)
	a.auditRoutes(g)
	a.importRoutes(g)
}

// ok writes a successful API response in the `{message: ...}` envelope the
// frontend expects.
func ok(c echo.Context, data any) error {
	return c.JSON(http.StatusOK, map[string]any{"message": data})
}

// handleError turns any error into a response: JSON for the API, an error
// page otherwise. Internal errors are logged and never shown.
func (a *App) handleError(err error, c echo.Context) {
	if c.Response().Committed {
		return
	}
	code, msg := http.StatusInternalServerError, "Something went wrong. Please try again"

	var ce *core.Error
	var he *echo.HTTPError
	switch {
	case errors.As(err, &ce):
		code, msg = ce.Code, ce.Message
	case errors.As(err, &he):
		code = he.Code
		if s, isStr := he.Message.(string); isStr && code < 500 {
			msg = s
		} else if code < 500 {
			msg = http.StatusText(code)
		}
		// Echo reports a failed CSRF check with its own wording.
		if code == http.StatusForbidden && strings.Contains(strings.ToLower(msg), "csrf") {
			msg = "Your session has expired. Reload the page and try again"
		}
	}
	if code >= 500 {
		a.lo.Printf("error: %s %s: %v", c.Request().Method, c.Request().URL.Path, err)
	}

	if auth.IsAPI(c) || c.Request().Method != http.MethodGet {
		c.JSON(code, map[string]any{"message": msg})
		return
	}
	title := http.StatusText(code)
	if code == http.StatusNotFound {
		msg = "The page you are looking for does not exist"
	}
	if rerr := a.render(c, code, "error", map[string]any{"Title": title, "Message": msg}); rerr != nil {
		a.lo.Printf("error: rendering error page: %v", rerr)
		c.String(code, msg)
	}
}

// pageData is what every template receives.
type pageData struct {
	SiteName string
	// Site is the branding in effect (Admin > Settings > App).
	Site      core.Site
	ThemeCSS  template.CSS
	Path      string
	CSRF      string
	User      *models.User
	IsManager bool
	IsAdmin   bool
	IsPartner bool
	// IsProctor and IsEvaluator hold that role itself: the header links
	// their pages (/proctor, /evaluate) for them.
	IsProctor   bool
	IsEvaluator bool
	// IsCandidate is true for a user who only sits exams (OnlyCandidate).
	IsCandidate bool
	Boot        map[string]any
	Data        any
	// Demo is nil but on a public demo site.
	Demo *demoInfo

	// adminCounts is run only if the page asks for AdminCounts (the
	// header's Admin menu, for an admin).
	adminCounts func() *core.AdminCounts
	// liveExam is run only if the page asks for LiveExam (the public
	// header, for a candidate).
	liveExam func() *core.LiveExam
}

// Footer is the site's footer for this visitor (Admin > Settings > App).
func (p pageData) Footer() template.HTML { return p.Site.Footer(p.User != nil) }

// LiveExam is the candidate's exam that is open now, or nil.
func (p pageData) LiveExam() *core.LiveExam {
	if p.liveExam == nil {
		return nil
	}
	return p.liveExam()
}

// AdminCounts are the counters in the header's Admin menu: zeros
// (shown as none) for anyone but an admin, or if they cannot be read.
func (p pageData) AdminCounts() *core.AdminCounts {
	if p.adminCounts == nil {
		return &core.AdminCounts{}
	}
	return p.adminCounts()
}

// render executes a page template inside the base layout.
func (a *App) render(c echo.Context, code int, page string, data any) error {
	u := auth.User(c)
	csrf, _ := c.Get(csrfKey).(string)
	site := a.core.Site()
	pd := pageData{
		SiteName:    site.Name,
		Site:        site,
		ThemeCSS:    themeCSS(site.AccentColor),
		Path:        c.Request().URL.Path,
		CSRF:        csrf,
		User:        u,
		IsManager:   u.IsStaff(),
		IsAdmin:     u.HasRole(models.RoleAdmin),
		IsPartner:   u.HasRole(models.RolePartner),
		IsProctor:   u.HasRole(models.RoleProctor),
		IsEvaluator: u.HasRole(models.RoleEvaluator),
		IsCandidate: u.OnlyCandidate(),
		Boot: map[string]any{
			"csrf": csrf, "user": "Guest", "fullName": "", "assetVersion": a.assetVer,
			"siteName": site.Name, "timezone": site.Timezone, "theme": site.DefaultTheme,
		},
		Data: data,
		Demo: a.demoInfo(),
	}
	if u != nil {
		pd.Boot["user"] = u.Email
		pd.Boot["fullName"] = u.FullName
	}
	if pd.IsCandidate {
		pd.liveExam = func() *core.LiveExam {
			l, err := a.core.LiveExam(u)
			if err != nil {
				c.Logger().Errorf("live exam: %v", err)
				return nil
			}
			if l == nil || !l.IsLive {
				return nil
			}
			return l
		}
	}
	if pd.IsAdmin {
		pd.adminCounts = func() *core.AdminCounts {
			n, err := a.core.AdminCounts(u)
			if err != nil {
				c.Logger().Errorf("admin counts: %v", err)
				return &core.AdminCounts{}
			}
			return n
		}
	}
	return a.tpl.render(c, code, page, pd)
}

// clientIP is the address used for rate limiting.
func clientIP(c echo.Context) string { return c.RealIP() }

// IPExtractor works out a visitor's address. X-Forwarded-For is believed
// only when the request comes from a proxy on this machine or in one of
// the trusted networks; otherwise anyone could fake their address and slip
// past the per-address rate limits.
func IPExtractor(trusted []*net.IPNet) echo.IPExtractor {
	opts := []echo.TrustOption{echo.TrustLoopback(true), echo.TrustLinkLocal(false), echo.TrustPrivateNet(false)}
	for _, n := range trusted {
		opts = append(opts, echo.TrustIPRange(n))
	}
	return echo.ExtractIPFromXFFHeader(opts...)
}

// coreKey holds the request's view of the Core (co).
const coreKey = "invigil.core"

// co returns the Core acting as the request's user, so that what the
// request changes is recorded in the audit log as theirs, with its address
// and an id shared by everything it records.
func (a *App) co(c echo.Context) *core.Core {
	if v, ok := c.Get(coreKey).(*core.Core); ok {
		return v
	}
	act := core.Actor{Channel: core.ChannelWeb, IP: c.RealIP(), RequestID: core.NewRequestID()}
	if u := auth.User(c); u != nil {
		act.UserID = u.ID
	}
	v := a.core.As(act)
	c.Set(coreKey, v)
	return v
}
