// Package auth handles browser sessions, login state and access control for
// the HTTP layer. Passwords and tokens themselves live in internal/core.
package auth

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/labstack/echo/v4"
	"github.com/zerodha/simplesessions/stores/postgres/v3"
	"github.com/zerodha/simplesessions/v3"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

const (
	userKey     = "user"
	sessUserID  = "user_id"
	sessState   = "oidc_state"
	sessNonce   = "oidc_nonce"
	sessNext    = "next"
	defaultNext = "/dashboard"
)

// Users is the part of core the auth layer needs.
type Users interface {
	GetUser(id int64) (*models.User, error)
	GetUserByEmail(email string) (*models.User, error)
	GetUserByOIDCSubject(sub string) (*models.User, error)
	CreateUser(in core.NewUser) (*models.User, error)
	LinkOIDCSubject(id int64, sub string) error
	RecordLogin(id int64) error
}

// Opt configures session cookies.
type Opt struct {
	CookieName string
	// Secure marks cookies HTTPS-only. Enable whenever the site is served over TLS.
	Secure bool
	TTL    time.Duration
}

// Auth manages sessions.
type Auth struct {
	users Users
	db    *sql.DB
	mgr   *simplesessions.Manager
	store *postgres.Store
	oidc  *OIDC
	mu    sync.RWMutex
	opt   Opt
}

// New builds the session manager over the sessions table.
func New(db *sql.DB, users Users, opt Opt) (*Auth, error) {
	if opt.CookieName == "" {
		opt.CookieName = "invigil_session"
	}
	if opt.TTL <= 0 {
		opt.TTL = 24 * time.Hour
	}
	st, err := postgres.New(postgres.Opt{Table: "sessions", TTL: opt.TTL}, db)
	if err != nil {
		return nil, err
	}
	mgr := simplesessions.New(simplesessions.Options{
		EnableAutoCreate: false,
		Cookie: simplesessions.CookieOptions{
			Name:       opt.CookieName,
			Path:       "/",
			IsHTTPOnly: true,
			IsSecure:   opt.Secure,
			SameSite:   http.SameSiteLaxMode,
			MaxAge:     opt.TTL,
		},
	})
	mgr.UseStore(st)
	mgr.SetCookieHooks(
		func(name string, r interface{}) (*http.Cookie, error) {
			return r.(echo.Context).Cookie(name)
		},
		func(ck *http.Cookie, w interface{}) error {
			w.(echo.Context).SetCookie(ck)
			return nil
		},
	)
	return &Auth{users: users, db: db, mgr: mgr, store: st, opt: opt}, nil
}

// SetOIDC attaches a configured OIDC provider. Nil disables it.
func (a *Auth) SetOIDC(o *OIDC) {
	a.mu.Lock()
	a.oidc = o
	a.mu.Unlock()
}

func (a *Auth) oidcProvider() *OIDC {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.oidc
}

// OIDCEnabled reports whether single sign-on is available.
func (a *Auth) OIDCEnabled() bool { return a.oidcProvider() != nil }

// Prune deletes expired sessions. Call it periodically.
func (a *Auth) Prune() error { return a.store.Prune() }

// Login starts a fresh session for the user. Any existing session is
// destroyed first, so a session id issued before login is never reused.
func (a *Auth) Login(c echo.Context, userID int64) error {
	return a.LoginWith(c, userID, nil)
}

// LoginWith is Login with more values stored in the new session.
func (a *Auth) LoginWith(c echo.Context, userID int64, vals map[string]any) error {
	a.destroy(c)
	sess, err := a.mgr.NewSession(c, c)
	if err != nil {
		return err
	}
	all := map[string]any{sessUserID: userID}
	for k, v := range vals {
		all[k] = v
	}
	return sess.SetMulti(all)
}

// SessionString returns a string value of the current session, or "".
func (a *Auth) SessionString(c echo.Context, key string) string {
	sess, err := a.mgr.Acquire(nil, c, c)
	if err != nil {
		return ""
	}
	v, err := sess.String(sess.Get(key))
	if err != nil {
		return ""
	}
	return v
}

// SetSession stores a value in the current session.
func (a *Auth) SetSession(c echo.Context, key string, v any) error {
	sess, err := a.mgr.Acquire(nil, c, c)
	if err != nil {
		return err
	}
	return sess.Set(key, v)
}

// EndSessions signs the user out everywhere by deleting every session that
// belongs to them, on any device. Call it when their password changes, then
// Login again to keep the current browser signed in.
func (a *Auth) EndSessions(userID int64) error {
	// The session store keeps user_id as a JSON number; ->> reads it as text.
	_, err := a.db.Exec(`DELETE FROM sessions WHERE data->>'user_id' = $1`, strconv.FormatInt(userID, 10))
	return err
}

// Logout destroys the current session and clears its cookie.
func (a *Auth) Logout(c echo.Context) {
	a.destroy(c)
	c.Set(userKey, nil)
}

func (a *Auth) destroy(c echo.Context) {
	if sess, err := a.mgr.Acquire(nil, c, c); err == nil {
		sess.Destroy()
		sess.ClearCookie()
	}
}

// Load is middleware that resolves the session cookie to a user and stores
// it in the context. It never rejects a request; RequireLogin and
// RequireRoles do that.
func (a *Auth) Load(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if u := a.sessionUser(c); u != nil {
			c.Set(userKey, u)
		}
		return next(c)
	}
}

func (a *Auth) sessionUser(c echo.Context) *models.User {
	sess, err := a.mgr.Acquire(nil, c, c)
	if err != nil {
		return nil
	}
	id, err := sess.Int64(sess.Get(sessUserID))
	if err != nil || id == 0 {
		return nil
	}
	u, err := a.users.GetUser(id)
	if err != nil || !u.Enabled {
		// The account was removed or disabled after login.
		sess.Destroy()
		sess.ClearCookie()
		return nil
	}
	return u
}

// User returns the logged-in user, or nil for a guest.
func User(c echo.Context) *models.User {
	u, _ := c.Get(userKey).(*models.User)
	return u
}

// IsAPI reports whether the request is an API call (JSON errors) rather than
// a page (redirects).
func IsAPI(c echo.Context) bool {
	return strings.HasPrefix(c.Request().URL.Path, "/api/")
}

// RequireLogin rejects guests: 401 for API calls, a redirect to the login
// page (remembering the destination) for pages.
func RequireLogin(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		if User(c) != nil {
			return next(c)
		}
		if IsAPI(c) {
			return echo.NewHTTPError(http.StatusUnauthorized, "You must be logged in")
		}
		return c.Redirect(http.StatusFound, "/login?redirect-to="+url.QueryEscape(c.Request().URL.RequestURI()))
	}
}

// RequireRoles allows only users holding at least one of the roles. Other
// logged-in users get 403 on the API and are sent to their dashboard on pages.
func RequireRoles(roles ...string) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return RequireLogin(func(c echo.Context) error {
			if User(c).HasRole(roles...) {
				return next(c)
			}
			if IsAPI(c) {
				return echo.NewHTTPError(http.StatusForbidden, "You do not have permission to do this")
			}
			return c.Redirect(http.StatusFound, defaultNext)
		})
	}
}

// SafeNext returns next if it is a local path, otherwise the default
// landing page. It blocks open redirects such as //evil.example or
// /\evil.example.
func SafeNext(next string) string {
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") ||
		strings.HasPrefix(next, "/\\") || strings.ContainsAny(next, "\r\n") {
		return defaultNext
	}
	u, err := url.Parse(next)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return defaultNext
	}
	return next
}
