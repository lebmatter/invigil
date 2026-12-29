package web

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Safe Exam Browser: see internal/core/seb.go for the whole flow.

const (
	// sessSEBLaunch is the token hash of the launch that signed this
	// session in, inside SEB.
	sessSEBLaunch = "seb_launch"
	// sessSEBOK is the submission this session has proven, by its Config
	// Key, to be sitting in SEB.
	sessSEBOK = "seb_ok"
	// sebHashHeader is the hash SEB for Windows sends with every request.
	sebHashHeader = "X-SafeExamBrowser-ConfigKeyHash"
)

func (a *App) sebRoutes(g *echo.Group) {
	login := auth.RequireLogin
	g.POST("/api/seb/launch", a.apiSEBLaunch, login)
	g.POST("/api/seb/verify", a.apiSEBVerify, login)
	g.GET("/seb/:token/config.seb", a.sebConfig)
	g.GET("/seb/:token/start", a.sebStart)
	g.GET(core.SEBQuitPath, a.sebQuit)
}

// sebLink is the seb:// (or sebs:// on HTTPS) address SEB opens a config
// file from.
func sebLink(root, path string) string {
	if rest, ok := strings.CutPrefix(root, "https://"); ok {
		return "sebs://" + rest + path
	}
	return "seb://" + strings.TrimPrefix(root, "http://") + path
}

// apiSEBLaunch issues the one-time link that opens the candidate's exam in
// Safe Exam Browser.
func (a *App) apiSEBLaunch(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	token, err := a.co(c).NewSEBLaunch(auth.User(c), in.str("exam_submission"))
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"url": sebLink(a.co(c).RootURL(), core.SEBConfigPath(token))})
}

// sebConfig serves the launch's SEB config file. SEB fetches it with no
// session; the token is the key.
func (a *App) sebConfig(c echo.Context) error {
	if !a.co(c).Limiter().Allow("sebcfg:ip:"+clientIP(c), 60, time.Hour) {
		return core.Errorf(http.StatusTooManyRequests, "Too many requests")
	}
	b, err := a.co(c).SEBConfig(c.Param("token"))
	if err != nil {
		return err
	}
	h := c.Response().Header()
	h.Set("Cache-Control", "no-store")
	h.Set("Content-Disposition", `attachment; filename="exam.seb"`)
	return c.Blob(http.StatusOK, "application/seb", b)
}

// sebStart is SEB's start page: it uses the launch up, signs its candidate
// in inside SEB and goes to the exam.
func (a *App) sebStart(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	if !a.co(c).Limiter().Allow("sebstart:ip:"+clientIP(c), 60, time.Hour) {
		return core.Errorf(http.StatusTooManyRequests, "Too many requests")
	}
	// SEB starts with no cookies (examSessionClearCookiesOnStart), so a
	// signed-in browser here is not SEB: most likely someone was sent
	// another person's link. Do not swap their session for that person's,
	// and leave the link unused.
	if auth.User(c) != nil {
		return core.Forbidden("This link opens an exam in Safe Exam Browser. Open the exam from your own account instead.")
	}
	l, err := a.co(c).UseSEBLaunch(c.Param("token"))
	if err != nil {
		return err
	}
	if err := a.auth.LoginWith(c, l.UserID, map[string]any{sessSEBLaunch: l.TokenHash}); err != nil {
		return err
	}
	return c.Redirect(http.StatusFound, "/exam")
}

// sebQuit is the quitURL: SEB quits when a page links here. A browser
// that is not SEB shows this page.
func (a *App) sebQuit(c echo.Context) error {
	return c.HTML(http.StatusOK, `<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><title>Exam finished</title></head>`+
		`<body style="font-family:sans-serif;text-align:center;padding:4rem 1rem"><h1>Exam finished</h1>`+
		`<p>You can close Safe Exam Browser now.</p><p><a href="/my-exams">My exams</a></p></body></html>`)
}

// sebLaunch is the launch that signed this session in, inside SEB, or nil.
func (a *App) sebLaunch(c echo.Context, u *models.User) *core.SEBLaunch {
	hash := a.auth.SessionString(c, sessSEBLaunch)
	if hash == "" {
		return nil
	}
	l, err := a.co(c).SEBLaunchByHash(u, hash)
	if err != nil {
		return nil
	}
	return l
}

// inSEB reports whether this request comes from Safe Exam Browser running
// the settings of the session's launch for the submission.
//
// This is SEB's own Config Key check, and it holds only against SEB being
// left out by accident, not by design: the key is derived from the config
// file, which the candidate can fetch, so a candidate who sets out to can
// compute the hash and send it from an ordinary browser. SEB offers no
// attestation a server could check. Video proctoring is what catches that. A session that
// has proven it once (by the header SEB for Windows sends, or the page's
// own check on macOS and iPad, apiSEBVerify) stays proven.
func (a *App) inSEB(c echo.Context, u *models.User, submission string) bool {
	if a.auth.SessionString(c, sessSEBOK) == submission {
		return true
	}
	hash := c.Request().Header.Get(sebHashHeader)
	if hash == "" {
		return false
	}
	l := a.sebLaunch(c, u)
	if l == nil || l.SubmissionID != submission {
		return false
	}
	// The URL SEB loaded: the site's public address, not the Host header.
	if !l.SEBHashOK(a.co(c).RootURL()+c.Request().RequestURI, hash) {
		return false
	}
	return a.auth.SetSession(c, sessSEBOK, submission) == nil
}

// apiSEBVerify is the page's own proof that it runs in SEB, where SEB does
// not send the header (macOS, iPad): the hash SEB's JavaScript API gives
// for the page, SafeExamBrowser.security.configKey, with the page's URL.
func (a *App) apiSEBVerify(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	u := auth.User(c)
	l := a.sebLaunch(c, u)
	page := in.str("url")
	if l == nil || !isExamPageURL(a.co(c).RootURL(), page) || !l.SEBHashOK(page, in.str("hash")) {
		return core.Forbidden("Safe Exam Browser could not be verified. Open the exam again from your browser.")
	}
	if err := a.auth.SetSession(c, sessSEBOK, l.SubmissionID); err != nil {
		return err
	}
	return ok(c, map[string]any{"verified": true})
}

// isExamPageURL reports whether page is the site's /exam page, the only
// page that verifies itself.
func isExamPageURL(root, page string) bool {
	u, err := url.Parse(page)
	if err != nil {
		return false
	}
	r, err := url.Parse(root)
	if err != nil {
		return false
	}
	return u.Scheme == r.Scheme && u.Host == r.Host && u.Path == "/exam"
}

// requireSEB turns down a candidate's call on a submission that must be
// sat in SEB when this session has not proven it is SEB.
func (a *App) requireSEB(c echo.Context, u *models.User, submission string) error {
	req, err := a.co(c).SubmissionRequiresSEB(u, submission)
	if err != nil {
		return err
	}
	if req && a.auth.SessionString(c, sessSEBOK) != submission {
		return core.Forbidden("This exam must be taken in Safe Exam Browser")
	}
	return nil
}
