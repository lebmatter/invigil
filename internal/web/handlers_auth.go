package web

import (
	"net/http"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// --- pages -----------------------------------------------------------------

func (a *App) pageLogin(c echo.Context) error {
	next := auth.SafeNext(c.QueryParam("redirect-to"))
	// On a demo site this is also where a visitor changes role.
	if auth.User(c) != nil && !a.cfg.Demo.Enabled {
		return c.Redirect(http.StatusFound, next)
	}
	return a.render(c, http.StatusOK, "login", map[string]any{
		"Next":     next,
		"OIDCName": a.auth.OIDCName(),
		"Signup":   a.signupOpen(),
	})
}

// signupOpen reports whether an admin has opened sign-up in the settings.
func (a *App) signupOpen() bool {
	s, err := a.core.GetSettings()
	return err == nil && s.AllowSignup
}

// pageSignup is where someone makes their own candidate account. It exists
// only while sign-up is open.
func (a *App) pageSignup(c echo.Context) error {
	if auth.User(c) != nil {
		return c.Redirect(http.StatusFound, "/dashboard")
	}
	if !a.signupOpen() {
		return c.Redirect(http.StatusFound, "/login")
	}
	return a.render(c, http.StatusOK, "signup", nil)
}

func (a *App) pageForgotPassword(c echo.Context) error {
	return a.render(c, http.StatusOK, "forgot_password", nil)
}

func (a *App) pageSetPassword(c echo.Context) error {
	token := c.QueryParam("token")
	data := map[string]any{"Valid": false, "Token": token, "Email": ""}
	if u, err := a.co(c).PasswordTokenUser(token); err == nil {
		data["Valid"] = true
		data["Email"] = u.Email
	}
	// The token is in the URL; keep it out of the Referer header.
	c.Response().Header().Set("Referrer-Policy", "no-referrer")
	return a.render(c, http.StatusOK, "set_password", data)
}

func (a *App) pageProfile(c echo.Context) error {
	u := auth.User(c)
	return a.render(c, http.StatusOK, "profile", map[string]any{
		"HasPassword": u.PasswordHash != "",
		"ShowTokens":  a.showTokens(u),
	})
}

func (a *App) oidcCallback(c echo.Context) error {
	next, err := a.auth.OIDCCallback(c)
	if err != nil {
		return err
	}
	return c.Redirect(http.StatusFound, next)
}

// --- API -------------------------------------------------------------------

func (a *App) apiLogin(c echo.Context) error {
	var in struct {
		Email    string `json:"email" form:"email"`
		Password string `json:"password" form:"password"`
		Next     string `json:"next" form:"next"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))

	// Throttle guessing per account and per address. Only failed attempts
	// are counted, so an exam hall signing in from one address is not
	// locked out, but once either limit is reached every attempt waits.
	lim := a.co(c).Limiter()
	ipKey, acctKey := "login:ip:"+clientIP(c), "login:acct:"+email
	const window = 5 * time.Minute
	if lim.Full(ipKey, 50, window) || lim.Full(acctKey, 10, window) {
		return core.TooMany()
	}

	u, err := a.co(c).Authenticate(email, in.Password)
	if core.IsPasswordBusy(err) {
		// Turned away for load: not a guess, so not counted.
		return err
	}
	if err != nil {
		lim.Allow(ipKey, 50, window)
		lim.Allow(acctKey, 10, window)
		return err
	}
	lim.Reset(acctKey)
	if err := a.auth.Login(c, u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"redirect": auth.SafeNext(in.Next)})
}

func (a *App) apiLogout(c echo.Context) error {
	a.auth.Logout(c)
	return ok(c, "ok")
}

func (a *App) apiForgotPassword(c echo.Context) error {
	var in struct {
		Email string `json:"email" form:"email"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	email := strings.ToLower(strings.TrimSpace(in.Email))

	lim := a.co(c).Limiter()
	if !lim.Allow("forgot:ip:"+clientIP(c), 20, time.Hour) ||
		!lim.Allow("forgot:acct:"+email, 3, time.Hour) {
		return core.TooMany()
	}

	// The answer, and how long it takes, is the same whether or not the
	// account exists: the lookup and the mail happen after the response, so
	// this endpoint cannot be used to find out which emails are registered.
	// The request's context is reused once it is answered: take its view
	// of the Core now.
	co := a.co(c)
	a.background("sending reset link", func() error {
		u, err := co.GetUserByEmail(email)
		if err != nil {
			if core.ErrCode(err) == http.StatusNotFound {
				return nil
			}
			return err
		}
		if !u.Enabled {
			return nil
		}
		return co.SendPasswordLink(u, false)
	})
	return ok(c, "ok")
}

// apiSignup makes a candidate account with no password and mails a link to
// choose one, so an account is usable only by someone who reads mail at its
// address.
func (a *App) apiSignup(c echo.Context) error {
	var in struct {
		FirstName string `json:"first_name" form:"first_name"`
		LastName  string `json:"last_name" form:"last_name"`
		Email     string `json:"email" form:"email"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	if !a.signupOpen() {
		return core.Forbidden("Sign-up is not open")
	}
	first, last := strings.TrimSpace(in.FirstName), strings.TrimSpace(in.LastName)
	if first == "" {
		return core.Invalid("Enter your first name")
	}
	if len(first) > 100 || len(last) > 100 {
		return core.Invalid("That name is too long")
	}
	email, err := core.NormalizeEmail(in.Email)
	if err != nil {
		return err
	}
	// Checked for every address, before anything looks the account up, so
	// a refusal never depends on whether an account exists.
	if err := a.co(c).CheckEmailDomain(email); err != nil {
		return err
	}

	lim := a.co(c).Limiter()
	if !lim.Allow("signup:ip:"+clientIP(c), 20, time.Hour) ||
		!lim.Allow("signup:acct:"+email, 3, time.Hour) {
		return core.TooMany()
	}

	// The answer, and how long it takes, is the same whether or not the
	// address has an account: the lookup, the new account and the mail
	// happen after the response. Someone who already has an account gets
	// a reset link instead.
	// The request's context is reused once it is answered: take its view
	// of the Core now.
	co := a.co(c)
	a.background("signing up", func() error {
		u, err := co.GetUserByEmail(email)
		switch {
		case err == nil && !u.Enabled:
			return nil
		case err == nil:
			return co.SendPasswordLink(u, false)
		case core.ErrCode(err) != http.StatusNotFound:
			return err
		}
		u, err = co.CreateUser(core.NewUser{Email: email, FirstName: first, LastName: last, Roles: []string{models.RoleCandidate}})
		if err != nil {
			// Made by another request a moment ago: nothing more to do.
			if core.ErrCode(err) == http.StatusConflict {
				return nil
			}
			return err
		}
		return co.SendPasswordLink(u, true)
	})
	return ok(c, "ok")
}

func (a *App) apiSetPassword(c echo.Context) error {
	var in struct {
		Token    string `json:"token" form:"token"`
		Password string `json:"password" form:"password"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	if !a.co(c).Limiter().Allow("setpw:ip:"+clientIP(c), 30, time.Hour) {
		return core.TooMany()
	}
	u, err := a.co(c).ResetPasswordWithToken(in.Token, in.Password)
	if err != nil {
		return err
	}
	// Whoever was signed in with the old password is signed out.
	if err := a.auth.EndSessions(u.ID); err != nil {
		return err
	}
	if !u.Enabled {
		return ok(c, map[string]any{"redirect": "/login"})
	}
	// Possessing the emailed token proves ownership, so sign the user in.
	if err := a.auth.Login(c, u.ID); err != nil {
		return err
	}
	if err := a.co(c).RecordLogin(u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"redirect": "/dashboard"})
}

func (a *App) apiUpdateProfile(c echo.Context) error {
	var in struct {
		FirstName string `json:"first_name" form:"first_name"`
		LastName  string `json:"last_name" form:"last_name"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	if err := a.co(c).UpdateUserProfile(auth.User(c).ID, in.FirstName, in.LastName); err != nil {
		return err
	}
	return ok(c, "ok")
}

func (a *App) apiChangePassword(c echo.Context) error {
	var in struct {
		Current string `json:"current_password" form:"current_password"`
		New     string `json:"new_password" form:"new_password"`
	}
	if err := c.Bind(&in); err != nil {
		return core.Invalid("Invalid request")
	}
	u := auth.User(c)
	if !a.co(c).Limiter().Allow("chgpw:"+u.Email, 10, 15*time.Minute) {
		return core.TooMany()
	}
	if err := a.co(c).ChangePassword(u.ID, in.Current, in.New); err != nil {
		return err
	}
	// Sign out every other device, then give this browser a fresh session.
	if err := a.auth.EndSessions(u.ID); err != nil {
		return err
	}
	if err := a.auth.Login(c, u.ID); err != nil {
		return err
	}
	return ok(c, "ok")
}
