package auth

import (
	"context"
	"crypto/subtle"
	"fmt"
	"net/http"
	"strings"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/labstack/echo/v4"
	"golang.org/x/oauth2"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// OIDCConfig configures single sign-on.
type OIDCConfig struct {
	Enabled      bool   `koanf:"enabled"`
	ProviderURL  string `koanf:"provider_url"`
	ClientID     string `koanf:"client_id"`
	ClientSecret string `koanf:"client_secret"`
	// ProviderName is the label on the login button.
	ProviderName string `koanf:"provider_name"`
	// AutoCreate creates a candidate account on first login. When false,
	// only users that already exist (matched by email) can sign in.
	AutoCreate bool `koanf:"auto_create"`
}

// OIDC is a configured identity provider.
type OIDC struct {
	cfg      OIDCConfig
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

// NewOIDC discovers the provider and prepares the OAuth2 client.
func NewOIDC(ctx context.Context, cfg OIDCConfig, rootURL string) (*OIDC, error) {
	if cfg.ProviderURL == "" || cfg.ClientID == "" || cfg.ClientSecret == "" {
		return nil, fmt.Errorf("oidc provider_url, client_id and client_secret are required")
	}
	p, err := oidc.NewProvider(ctx, cfg.ProviderURL)
	if err != nil {
		return nil, fmt.Errorf("discovering oidc provider: %w", err)
	}
	return &OIDC{
		cfg: cfg,
		oauth: oauth2.Config{
			ClientID:     cfg.ClientID,
			ClientSecret: cfg.ClientSecret,
			Endpoint:     p.Endpoint(),
			RedirectURL:  strings.TrimRight(rootURL, "/") + "/auth/oidc/callback",
			Scopes:       []string{oidc.ScopeOpenID, "profile", "email"},
		},
		verifier: p.Verifier(&oidc.Config{ClientID: cfg.ClientID}),
	}, nil
}

// OIDCName returns the provider label for the login page.
func (a *Auth) OIDCName() string {
	o := a.oidcProvider()
	if o == nil {
		return ""
	}
	if o.cfg.ProviderName != "" {
		return o.cfg.ProviderName
	}
	return "SSO"
}

// OIDCStart redirects the browser to the identity provider. The state and
// nonce are kept in a short pre-login session.
func (a *Auth) OIDCStart(c echo.Context) error {
	o := a.oidcProvider()
	if o == nil {
		return echo.NewHTTPError(http.StatusNotFound, "Single sign-on is not enabled")
	}
	a.destroy(c)
	sess, err := a.mgr.NewSession(c, c)
	if err != nil {
		return err
	}
	state, nonce := core.NewToken(), core.NewToken()
	if err := sess.SetMulti(map[string]interface{}{
		sessState: state,
		sessNonce: nonce,
		sessNext:  SafeNext(c.QueryParam("redirect-to")),
	}); err != nil {
		return err
	}
	return c.Redirect(http.StatusFound, o.oauth.AuthCodeURL(state, oidc.Nonce(nonce)))
}

// OIDCCallback completes the login. It returns the local path to send the
// user to. Errors are safe to show.
func (a *Auth) OIDCCallback(c echo.Context) (string, error) {
	o := a.oidcProvider()
	if o == nil {
		return "", echo.NewHTTPError(http.StatusNotFound, "Single sign-on is not enabled")
	}
	bad := func(msg string) (string, error) {
		a.destroy(c)
		return "", echo.NewHTTPError(http.StatusBadRequest, msg)
	}

	sess, err := a.mgr.Acquire(nil, c, c)
	if err != nil {
		return bad("Your sign-in session expired. Please try again")
	}
	vals, err := sess.GetMulti(sessState, sessNonce, sessNext)
	if err != nil {
		return bad("Your sign-in session expired. Please try again")
	}
	state, _ := vals[sessState].(string)
	nonce, _ := vals[sessNonce].(string)
	next, _ := vals[sessNext].(string)
	if state == "" || subtle.ConstantTimeCompare([]byte(state), []byte(c.QueryParam("state"))) != 1 {
		return bad("Invalid sign-in state. Please try again")
	}
	if e := c.QueryParam("error"); e != "" {
		return bad("The identity provider rejected the sign-in")
	}

	ctx := c.Request().Context()
	tok, err := o.oauth.Exchange(ctx, c.QueryParam("code"))
	if err != nil {
		return bad("Could not complete sign-in with the identity provider")
	}
	raw, ok := tok.Extra("id_token").(string)
	if !ok {
		return bad("The identity provider did not return an ID token")
	}
	idTok, err := o.verifier.Verify(ctx, raw)
	if err != nil {
		return bad("The identity provider returned an invalid ID token")
	}
	if subtle.ConstantTimeCompare([]byte(idTok.Nonce), []byte(nonce)) != 1 {
		return bad("Invalid sign-in nonce. Please try again")
	}

	var claims struct {
		Email         string `json:"email"`
		EmailVerified *bool  `json:"email_verified"`
		GivenName     string `json:"given_name"`
		FamilyName    string `json:"family_name"`
		Name          string `json:"name"`
	}
	if err := idTok.Claims(&claims); err != nil {
		return bad("The identity provider returned unreadable claims")
	}

	u, err := a.resolveOIDCUser(o, idTok.Subject, claims.Email, claims.EmailVerified, claims.GivenName, claims.FamilyName, claims.Name)
	if err != nil {
		a.destroy(c)
		return "", err
	}
	if err := a.Login(c, u.ID); err != nil {
		return "", err
	}
	if err := a.users.RecordLogin(u.ID); err != nil {
		return "", err
	}
	return SafeNext(next), nil
}

// resolveOIDCUser maps provider claims to a local account: first by the
// stable subject, then by verified email (linking the subject), and finally
// by creating a candidate account when that is allowed.
func (a *Auth) resolveOIDCUser(o *OIDC, sub, email string, verified *bool, given, family, name string) (*models.User, error) {
	denied := echo.NewHTTPError(http.StatusForbidden, "This account is not allowed to sign in")

	if u, err := a.users.GetUserByOIDCSubject(sub); err == nil {
		if !u.Enabled {
			return nil, denied
		}
		return u, nil
	} else if core.ErrCode(err) != http.StatusNotFound {
		return nil, err
	}

	// Matching an existing account by email is only safe when the provider
	// vouches for the address. An explicit email_verified=false is refused.
	if email == "" || (verified != nil && !*verified) {
		return nil, echo.NewHTTPError(http.StatusForbidden, "Your identity provider did not supply a verified email address")
	}

	u, err := a.users.GetUserByEmail(email)
	if err != nil {
		if core.ErrCode(err) != http.StatusNotFound {
			return nil, err
		}
		if !o.cfg.AutoCreate {
			return nil, denied
		}
		if given == "" {
			given = name
		}
		u, err = a.users.CreateUser(core.NewUser{Email: email, FirstName: given, LastName: family, Roles: []string{models.RoleCandidate}})
		if err != nil {
			if core.ErrCode(err) == http.StatusBadRequest {
				return nil, denied
			}
			return nil, err
		}
	}
	if !u.Enabled {
		return nil, denied
	}
	if u.OIDCSubject != "" && u.OIDCSubject != sub {
		// The email is already tied to a different provider identity.
		return nil, denied
	}
	if err := a.users.LinkOIDCSubject(u.ID, sub); err != nil {
		return nil, err
	}
	return u, nil
}
