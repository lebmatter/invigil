package web

import (
	"fmt"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/demo"
)

// DemoConfig is set on a public demo site (config [demo]).
type DemoConfig struct {
	Enabled bool
	// Until is when the site starts over.
	Until time.Time
}

// demoInfo is what the pages of a demo site show about it.
type demoInfo struct {
	Accounts []demo.Account
	// Left is the time until the site starts over, in words.
	Left string
}

func (a *App) demoInfo() *demoInfo {
	if !a.cfg.Demo.Enabled {
		return nil
	}
	return &demoInfo{Accounts: demo.Accounts, Left: timeLeft(a.cfg.Demo.Until.Sub(a.core.Now()))}
}

func timeLeft(d time.Duration) string {
	if h := int(d.Hours()); h >= 1 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dm", max(1, int(d.Minutes())))
}

// demoLocked are the calls a demo site refuses, whoever asks: visitors
// share its accounts, so none may lock the others out, change how the site
// runs, make API tokens, or store files for others to be shown.
var demoLocked = map[string]bool{
	"/api/upload": true,

	"/api/auth/signup":          true,
	"/api/auth/forgot_password": true,
	"/api/auth/set_password":    true,
	"/api/auth/change_password": true,
	"/api/auth/update_profile":  true,
	"/api/auth/create_token":    true,

	"/api/admin/save_settings":       true,
	"/api/admin/test_storage":        true,
	"/api/admin/update_user":         true,
	"/api/admin/set_user_enabled":    true,
	"/api/admin/set_user_roles":      true,
	"/api/admin/send_password_link":  true,
	"/api/admin/import_users":        true,
	"/api/admin/delete_team":         true,
	"/api/admin/remove_team_manager": true,
	"/api/admin/set_team_grant":      true,
	"/api/admin/create_team_token":   true,

	"/api/studio/import_batch_users": true,
}

// demoGuard refuses the calls of demoLocked and keeps the site out of
// search engines.
func demoGuard(next echo.HandlerFunc) echo.HandlerFunc {
	return func(c echo.Context) error {
		c.Response().Header().Set("X-Robots-Tag", "noindex, nofollow")
		if demoLocked[strings.TrimRight(c.Path(), "/")] {
			return core.Forbidden("This is turned off on the demo site")
		}
		return next(c)
	}
}

// apiDemoLogin signs a visitor in as one of the demo accounts.
func (a *App) apiDemoLogin(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	// Each candidate is a new account.
	if !a.co(c).Limiter().Allow("demo:ip:"+clientIP(c), 60, time.Hour) {
		return core.TooMany()
	}
	u, err := demo.User(a.co(c), in.str("as"))
	if err != nil {
		return err
	}
	if err := a.auth.Login(c, u.ID); err != nil {
		return err
	}
	if err := a.co(c).RecordLogin(u.ID); err != nil {
		return err
	}
	return ok(c, map[string]any{"redirect": auth.SafeNext(in.str("next"))})
}
