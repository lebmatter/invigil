package web

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/mailer"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/internal/payments"
	"github.com/lebmatter/invigil/models"
)

// Baseline integration settings come from the config file and environment.
// Values saved in Admin > Settings override them section by section.
func (a *App) baselineSettings() models.Settings {
	var s models.Settings

	s.Email = &models.EmailSettings{
		Adapter: mailer.AdapterSMTP,
		SMTP: models.SMTPSettings{
			Host:     a.cfg.SMTP.Host,
			Port:     a.cfg.SMTP.Port,
			Username: a.cfg.SMTP.Username,
			Password: a.cfg.SMTP.Password,
			From:     a.cfg.SMTP.From,
			TLS:      a.cfg.SMTP.TLS,
		},
	}
	st := a.cfg.Storage
	s.Storage = &models.StorageSettings{
		Provider: st.Kind(), MaxSize: st.MaxSize,
		Endpoint: st.Endpoint, Region: st.Region, Bucket: st.Bucket,
		AccessKey: st.AccessKey, SecretKey: st.SecretKey,
		AdminEndpoint: st.AdminEndpoint, AdminToken: st.AdminToken,
	}
	oc := a.cfg.OIDC
	s.OIDC = &models.OIDCSettings{
		Enabled: oc.Enabled, ProviderURL: oc.ProviderURL, ClientID: oc.ClientID,
		ClientSecret: oc.ClientSecret, ProviderName: oc.ProviderName, AutoCreate: oc.AutoCreate,
	}
	ac := ai.Config{}
	if a.cfg.AI != nil {
		ac = a.cfg.AI.Config()
	}
	provider := ac.Provider
	if provider == "" {
		provider = ai.InferProvider(ac.BaseURL)
	}
	baseURL := ""
	if provider == ai.ProviderCustom {
		baseURL = ac.BaseURL
	}
	s.AI = &models.AISettings{Provider: provider, APIKey: ac.APIKey, BaseURL: baseURL}
	pc := a.cfg.Payments
	s.Payments = &models.PaymentsSettings{KeyID: pc.KeyID, KeySecret: pc.KeySecret, BaseURL: pc.BaseURL}
	return s
}

func copyEmail(in *models.EmailSettings) *models.EmailSettings {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
func copyStorage(in *models.StorageSettings) *models.StorageSettings {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
func copyOIDC(in *models.OIDCSettings) *models.OIDCSettings {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
func copyAI(in *models.AISettings) *models.AISettings {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}
func copyPayments(in *models.PaymentsSettings) *models.PaymentsSettings {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

// effectiveSettingsFrom merges saved database settings over the config defaults.
func (a *App) effectiveSettingsFrom(db models.Settings) models.Settings {
	out := db
	base := a.baselineSettings()
	out.Email = copyEmail(db.Email)
	if out.Email == nil {
		out.Email = base.Email
	}
	out.Storage = copyStorage(db.Storage)
	if out.Storage == nil {
		out.Storage = base.Storage
	}
	out.OIDC = copyOIDC(db.OIDC)
	if out.OIDC == nil {
		out.OIDC = base.OIDC
	}
	out.AI = copyAI(db.AI)
	if out.AI == nil {
		out.AI = base.AI
	}
	out.Payments = copyPayments(db.Payments)
	if out.Payments == nil {
		out.Payments = base.Payments
	}
	if out.DefaultTextModel == "" && a.cfg.AI != nil {
		out.DefaultTextModel = a.cfg.AI.Config().TextModel
	}
	if out.DefaultImageModel == "" && a.cfg.AI != nil {
		out.DefaultImageModel = a.cfg.AI.Config().ImageModel
	}
	return out
}

func (a *App) effectiveSettings() (models.Settings, error) {
	db, err := a.core.GetSettings()
	if err != nil {
		return models.Settings{}, err
	}
	return a.effectiveSettingsFrom(db), nil
}

func emailConfigFromSettings(s models.Settings) mailer.EmailConfig {
	out := mailer.EmailConfig{Adapter: mailer.AdapterSMTP}
	if s.Email == nil {
		return out
	}
	if s.Email.Adapter != "" {
		out.Adapter = s.Email.Adapter
	}
	sm := s.Email.SMTP
	out.SMTP = mailer.Config{
		Host: sm.Host, Port: sm.Port, Username: sm.Username, Password: sm.Password,
		From: sm.From, TLS: sm.TLS,
	}
	out.Gmail = mailer.GmailConfig{
		ClientID: s.Email.Gmail.ClientID, ClientSecret: s.Email.Gmail.ClientSecret,
		RefreshToken: s.Email.Gmail.RefreshToken, From: s.Email.Gmail.From,
	}
	out.Microsoft = mailer.MicrosoftConfig{
		TenantID: s.Email.Microsoft.TenantID, ClientID: s.Email.Microsoft.ClientID,
		ClientSecret: s.Email.Microsoft.ClientSecret, From: s.Email.Microsoft.From,
	}
	out.RatePerMinute = s.Email.RatePerMinute
	return out
}

// storageConfigFromSettings is the storage the settings name. The
// filesystem provider's directory is path, from the config file: it is
// never set from the web.
func storageConfigFromSettings(s models.Settings, path string) media.StorageConfig {
	if s.Storage == nil {
		return media.StorageConfig{Path: path}
	}
	return media.StorageConfig{
		Provider: s.Storage.Provider, Path: path, MaxSize: s.Storage.MaxSize,
		Endpoint: s.Storage.Endpoint, Region: s.Storage.Region,
		Bucket: s.Storage.Bucket, AccessKey: s.Storage.AccessKey, SecretKey: s.Storage.SecretKey,
		AdminEndpoint: s.Storage.AdminEndpoint, AdminToken: s.Storage.AdminToken,
	}
}

func oidcConfigFromSettings(s models.Settings) auth.OIDCConfig {
	if s.OIDC == nil {
		return auth.OIDCConfig{}
	}
	return auth.OIDCConfig{
		Enabled: s.OIDC.Enabled, ProviderURL: s.OIDC.ProviderURL, ClientID: s.OIDC.ClientID,
		ClientSecret: s.OIDC.ClientSecret, ProviderName: s.OIDC.ProviderName, AutoCreate: s.OIDC.AutoCreate,
	}
}

func (a *App) baseAIConfig() ai.Config {
	if a.cfg.AI == nil {
		return ai.Config{}
	}
	return a.cfg.AI.Config()
}

func (a *App) aiConfigFromSettings(s models.Settings) ai.Config {
	cfg := a.baseAIConfig()
	if s.AI != nil {
		cfg.Provider = s.AI.Provider
		cfg.APIKey = s.AI.APIKey
		if s.AI.Provider == ai.ProviderCustom || s.AI.Provider == "" {
			cfg.BaseURL = s.AI.BaseURL
		} else {
			cfg.BaseURL = ai.ProviderBaseURL(s.AI.Provider)
		}
	}
	if cfg.Provider == "" {
		cfg.Provider = ai.InferProvider(cfg.BaseURL)
	}
	if s.DefaultTextModel != "" {
		cfg.TextModel = s.DefaultTextModel
	}
	if s.DefaultImageModel != "" {
		cfg.ImageModel = s.DefaultImageModel
	}
	return cfg
}

func paymentsConfigFromSettings(s models.Settings) payments.Config {
	if s.Payments == nil {
		return payments.Config{}
	}
	return payments.Config{KeyID: s.Payments.KeyID, KeySecret: s.Payments.KeySecret, BaseURL: s.Payments.BaseURL}
}

func configuredFromSettings(s models.Settings) map[string]bool {
	ec := emailConfigFromSettings(s)
	oc := oidcConfigFromSettings(s)
	pc := paymentsConfigFromSettings(s)
	storageOn := storageConfigFromSettings(s, "").Ready()
	aiOn := s.AI != nil && s.AI.APIKey != ""
	oidcOn := oc.Enabled && oc.ProviderURL != "" && oc.ClientID != "" && oc.ClientSecret != ""
	payOn := pc.KeyID != "" && pc.KeySecret != ""
	return map[string]bool{
		"smtp":     ec.Enabled(),
		"storage":  storageOn,
		"oidc":     oidcOn,
		"ai":       aiOn,
		"payments": payOn,
	}
}

func settingsSecrets(s models.Settings) map[string]any {
	out := map[string]any{
		"smtp":      map[string]bool{"password": false},
		"gmail":     map[string]bool{"client_secret": false, "refresh_token": false},
		"microsoft": map[string]bool{"client_secret": false},
		"storage":   map[string]bool{"access_key": false, "secret_key": false, "admin_token": false},
		"oidc":      map[string]bool{"client_secret": false},
		"ai":        map[string]bool{"api_key": false},
		"payments":  map[string]bool{"key_secret": false},
	}
	if s.Email != nil {
		out["smtp"] = map[string]bool{"password": s.Email.SMTP.Password != ""}
		out["gmail"] = map[string]bool{"client_secret": s.Email.Gmail.ClientSecret != "", "refresh_token": s.Email.Gmail.RefreshToken != ""}
		out["microsoft"] = map[string]bool{"client_secret": s.Email.Microsoft.ClientSecret != ""}
	}
	if s.Storage != nil {
		out["storage"] = map[string]bool{"access_key": s.Storage.AccessKey != "", "secret_key": s.Storage.SecretKey != "", "admin_token": s.Storage.AdminToken != ""}
	}
	if s.OIDC != nil {
		out["oidc"] = map[string]bool{"client_secret": s.OIDC.ClientSecret != ""}
	}
	if s.AI != nil {
		out["ai"] = map[string]bool{"api_key": s.AI.APIKey != ""}
	}
	if s.Payments != nil {
		out["payments"] = map[string]bool{"key_secret": s.Payments.KeySecret != ""}
	}
	return out
}

// settingsResponse strips secrets and fills defaults so the form can bind
// every field without ever receiving a stored key or password.
func (a *App) settingsResponse(s models.Settings) map[string]any {
	payload := models.Settings{
		AllowedEmailDomains: s.AllowedEmailDomains,
		AllowSignup:         s.AllowSignup,
		LinkedinShareText:   s.LinkedinShareText,
		XShareText:          s.XShareText,
		DefaultTextModel:    s.DefaultTextModel,
		DefaultImageModel:   s.DefaultImageModel,
		// The form shows the retention in effect, a year unless changed.
		RecordingRetentionDays: s.RetentionDays(),
		OutboxRetentionDays:    s.OutboxRetention(),
		// The saved values: an empty field shows its default as a hint.
		Site: s.Site,
	}
	if s.Email != nil {
		em := *s.Email
		if em.Adapter == "" {
			em.Adapter = mailer.AdapterSMTP
		}
		if em.SMTP.Port == 0 {
			em.SMTP.Port = 587
		}
		if em.SMTP.TLS == "" {
			em.SMTP.TLS = "starttls"
		}
		em.SMTP.Password = ""
		em.Gmail.ClientSecret = ""
		em.Gmail.RefreshToken = ""
		em.Microsoft.ClientSecret = ""
		payload.Email = &em
	}
	if s.Storage != nil {
		st := *s.Storage
		sc := storageConfigFromSettings(s, "")
		st.Provider = sc.Kind()
		if st.Region == "" && sc.IsBucket() {
			st.Region = sc.SignRegion()
		}
		st.AccessKey = ""
		st.SecretKey = ""
		st.AdminToken = ""
		payload.Storage = &st
	}
	if s.OIDC != nil {
		oc := *s.OIDC
		if oc.ProviderName == "" {
			oc.ProviderName = "SSO"
		}
		oc.ClientSecret = ""
		payload.OIDC = &oc
	}
	if s.AI != nil {
		aiSet := *s.AI
		if aiSet.Provider == "" {
			aiSet.Provider = ai.ProviderOpenRouter
		}
		if aiSet.Provider != ai.ProviderCustom {
			aiSet.BaseURL = ""
		}
		aiSet.APIKey = ""
		payload.AI = &aiSet
	}
	if s.Payments != nil {
		pay := *s.Payments
		pay.KeySecret = ""
		payload.Payments = &pay
	}
	return map[string]any{
		"settings":   payload,
		"configured": configuredFromSettings(s),
		"secrets":    settingsSecrets(s),
		// The filesystem provider's directory, from the config file.
		"storage_path": a.storagePath(),
		// What an empty App field falls back to.
		"site_defaults": a.siteDefaults(),
	}
}

// storagePath is the recordings directory of the filesystem provider, as
// an absolute path where it can be made one.
func (a *App) storagePath() string {
	p := a.cfg.Storage.DiskPath()
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// siteDefaults are what the App settings fall back to when left empty.
func (a *App) siteDefaults() map[string]string {
	def := a.core.SiteDefaults()
	return map[string]string{"name": def.Name, "timezone": def.Timezone, "default_theme": def.DefaultTheme, "footer_html": core.DefaultFooterHTML}
}

func oidcSame(a, b *models.OIDCSettings) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// applyStoredIntegrations boots the runtime clients from saved settings.
// Sections without a saved value keep whatever the config file wired in.
func (a *App) applyStoredIntegrations() {
	st, err := a.core.GetSettings()
	if err != nil {
		a.lo.Printf("settings: reading saved settings: %v", err)
		return
	}
	if st.Email != nil && a.cfg.SMTPSender != nil {
		if err := a.cfg.SMTPSender.Configure(emailConfigFromSettings(st), a.lo); err != nil {
			a.lo.Printf("settings: email: %v", err)
		}
	}
	if st.Storage != nil {
		sc := storageConfigFromSettings(st, a.cfg.Storage.Path)
		switch {
		case sc.Ready():
			store, err := media.Open(sc)
			if err != nil {
				a.lo.Printf("settings: storage: %v", err)
				break
			}
			a.setStore(a.core, store)
		case sc.Enabled():
			a.lo.Printf("settings: storage: the %s bucket %s has no access key; recordings cannot be stored", sc.Kind(), sc.Bucket)
			a.setStore(a.core, nil)
		default:
			a.setStore(a.core, nil)
		}
	}
	if st.OIDC != nil {
		oc := oidcConfigFromSettings(st)
		if oc.Enabled {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			o, err := auth.NewOIDC(ctx, oc, a.cfg.RootURL)
			cancel()
			if err != nil {
				a.lo.Printf("settings: oidc: %v", err)
			} else {
				a.auth.SetOIDC(o)
			}
		} else {
			a.auth.SetOIDC(nil)
		}
	}
	if st.Payments != nil {
		pc := paymentsConfigFromSettings(st)
		if g, err := payments.New(pc); err != nil {
			a.lo.Printf("settings: payments: %v", err)
		} else {
			a.core.SetPayments(g)
		}
	}
}

func (a *App) adSettings(c echo.Context) error {
	s, err := a.effectiveSettings()
	if err != nil {
		return err
	}
	return ok(c, a.settingsResponse(s))
}

func (a *App) adSaveSettings(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	oldDB, err := a.co(c).GetSettings()
	if err != nil {
		return err
	}
	prev := a.effectiveSettingsFrom(oldDB)
	next := oldDB
	next.AllowedEmailDomains = in.list("allowed_email_domains")
	next.AllowSignup = in.flag("allow_signup")
	next.LinkedinShareText = strings.TrimSpace(in.str("linkedin_share_text"))
	next.XShareText = strings.TrimSpace(in.str("x_share_text"))
	next.DefaultTextModel = strings.TrimSpace(in.str("default_text_model"))
	next.DefaultImageModel = strings.TrimSpace(in.str("default_image_model"))
	for _, v := range []string{next.LinkedinShareText, next.XShareText, next.DefaultTextModel, next.DefaultImageModel} {
		if len(v) > 1000 {
			return core.Invalid("A setting is too long")
		}
	}
	if in.has("recording_retention_days") {
		days, err := in.int("recording_retention_days", 0)
		if err != nil || days < 1 || days > models.MaxRecordingRetentionDays {
			return core.Invalid("Keep recordings for 1 to %d days", models.MaxRecordingRetentionDays)
		}
		next.RecordingRetentionDays = days
	}
	if in.has("outbox_retention_days") {
		days, err := in.int("outbox_retention_days", 0)
		if err != nil || days < 1 || days > models.MaxOutboxRetentionDays {
			return core.Invalid("Keep sent messages for 1 to %d days", models.MaxOutboxRetentionDays)
		}
		next.OutboxRetentionDays = days
	}

	if in.has("site") {
		var site models.SiteSettings
		if err := in.decode("site", &site); err != nil {
			return err
		}
		next.Site = site
	}

	// Decode the integration sections that were actually sent, preserving
	// stored secrets when a masked field comes back blank.
	if in.has("email") {
		var em models.EmailSettings
		if err := in.decode("email", &em); err != nil {
			return err
		}
		em.Adapter = strings.TrimSpace(em.Adapter)
		if em.Adapter == "" {
			em.Adapter = mailer.AdapterSMTP
		}
		em.SMTP.Host = strings.TrimSpace(em.SMTP.Host)
		em.SMTP.Username = strings.TrimSpace(em.SMTP.Username)
		em.SMTP.From = strings.TrimSpace(em.SMTP.From)
		em.SMTP.TLS = strings.TrimSpace(em.SMTP.TLS)
		if em.SMTP.Port == 0 {
			em.SMTP.Port = 587
		}
		if em.SMTP.TLS == "" {
			em.SMTP.TLS = "starttls"
		}
		em.Gmail.ClientID = strings.TrimSpace(em.Gmail.ClientID)
		em.Gmail.From = strings.TrimSpace(em.Gmail.From)
		em.Microsoft.TenantID = strings.TrimSpace(em.Microsoft.TenantID)
		em.Microsoft.ClientID = strings.TrimSpace(em.Microsoft.ClientID)
		em.Microsoft.From = strings.TrimSpace(em.Microsoft.From)
		if prev.Email != nil && prev.Email.Adapter == em.Adapter {
			switch em.Adapter {
			case mailer.AdapterSMTP:
				if em.SMTP.Password == "" && em.SMTP.Host == prev.Email.SMTP.Host && em.SMTP.Username == prev.Email.SMTP.Username {
					em.SMTP.Password = prev.Email.SMTP.Password
				}
			case mailer.AdapterGmail:
				if em.Gmail.ClientID == prev.Email.Gmail.ClientID && em.Gmail.From == prev.Email.Gmail.From {
					if em.Gmail.ClientSecret == "" {
						em.Gmail.ClientSecret = prev.Email.Gmail.ClientSecret
					}
					if em.Gmail.RefreshToken == "" {
						em.Gmail.RefreshToken = prev.Email.Gmail.RefreshToken
					}
				}
			case mailer.AdapterMicrosoft:
				if em.Microsoft.TenantID == prev.Email.Microsoft.TenantID && em.Microsoft.ClientID == prev.Email.Microsoft.ClientID && em.Microsoft.From == prev.Email.Microsoft.From && em.Microsoft.ClientSecret == "" {
					em.Microsoft.ClientSecret = prev.Email.Microsoft.ClientSecret
				}
			}
		}
		next.Email = &em
	}
	if in.has("storage") {
		var st models.StorageSettings
		if err := in.decode("storage", &st); err != nil {
			return err
		}
		st.Provider = strings.ToLower(strings.TrimSpace(st.Provider))
		st.MaxSize = strings.TrimSpace(st.MaxSize)
		st.Endpoint = strings.TrimSpace(st.Endpoint)
		st.Region = strings.TrimSpace(st.Region)
		st.Bucket = strings.TrimSpace(st.Bucket)
		st.AccessKey = strings.TrimSpace(st.AccessKey)
		st.SecretKey = strings.TrimSpace(st.SecretKey)
		st.AdminEndpoint = strings.TrimSpace(st.AdminEndpoint)
		st.AdminToken = strings.TrimSpace(st.AdminToken)
		if st.Provider == "" {
			st.Provider = storageConfigFromSettings(models.Settings{Storage: &st}, "").Kind()
		}
		// Saved keys are kept only for the same provider, bucket and
		// endpoint they were given for.
		if prev.Storage != nil && st.Provider == storageConfigFromSettings(prev, "").Kind() {
			if st.AccessKey == "" && st.Bucket == prev.Storage.Bucket && st.Endpoint == prev.Storage.Endpoint {
				st.AccessKey = prev.Storage.AccessKey
			}
			if st.SecretKey == "" && st.AccessKey == prev.Storage.AccessKey {
				st.SecretKey = prev.Storage.SecretKey
			}
			// A saved token is only reused for the admin API it was for.
			if st.AdminToken == "" && st.AdminEndpoint == prev.Storage.AdminEndpoint {
				st.AdminToken = prev.Storage.AdminToken
			}
		}
		next.Storage = &st
	}
	if in.has("oidc") {
		var oc models.OIDCSettings
		if err := in.decode("oidc", &oc); err != nil {
			return err
		}
		oc.ProviderURL = strings.TrimSpace(oc.ProviderURL)
		oc.ClientID = strings.TrimSpace(oc.ClientID)
		oc.ProviderName = strings.TrimSpace(oc.ProviderName)
		if oc.ProviderName == "" {
			oc.ProviderName = "SSO"
		}
		if prev.OIDC != nil && oc.ClientSecret == "" && oc.ProviderURL == prev.OIDC.ProviderURL && oc.ClientID == prev.OIDC.ClientID {
			oc.ClientSecret = prev.OIDC.ClientSecret
		}
		next.OIDC = &oc
	}
	if in.has("ai") {
		var ac models.AISettings
		if err := in.decode("ai", &ac); err != nil {
			return err
		}
		ac.Provider = strings.TrimSpace(ac.Provider)
		if ac.Provider == "" {
			ac.Provider = ai.ProviderOpenRouter
		}
		ac.BaseURL = strings.TrimSpace(ac.BaseURL)
		if prev.AI != nil && ac.APIKey == "" && ac.Provider == prev.AI.Provider && (ac.Provider != ai.ProviderCustom || ac.BaseURL == prev.AI.BaseURL) {
			ac.APIKey = prev.AI.APIKey
		}
		next.AI = &ac
	}
	if in.has("payments") {
		var pay models.PaymentsSettings
		if err := in.decode("payments", &pay); err != nil {
			return err
		}
		pay.KeyID = strings.TrimSpace(pay.KeyID)
		pay.KeySecret = strings.TrimSpace(pay.KeySecret)
		pay.BaseURL = strings.TrimSpace(pay.BaseURL)
		if prev.Payments != nil {
			if pay.KeySecret == "" && pay.KeyID == prev.Payments.KeyID {
				pay.KeySecret = prev.Payments.KeySecret
			}
			if pay.BaseURL == "" {
				pay.BaseURL = prev.Payments.BaseURL
			}
		}
		next.Payments = &pay
	}

	// Validate every changed integration before writing anything.
	var (
		store        media.Store
		newOIDC      *auth.OIDC
		newGateway   *payments.Client
		oidcChanged  bool
		newEmailCfg  mailer.EmailConfig
		storageReady bool
	)
	if in.has("email") {
		newEmailCfg = emailConfigFromSettings(next)
		if err := newEmailCfg.Validate(); err != nil {
			return core.Invalid("%s", err)
		}
	}
	if in.has("storage") {
		sc := storageConfigFromSettings(next, a.cfg.Storage.Path)
		if !slices.Contains(media.Providers, sc.Kind()) {
			return core.Invalid("Choose where recordings are kept: %s", strings.Join(media.Providers, ", "))
		}
		if err := sc.Validate(); err != nil {
			return core.Invalid("%s", err)
		}
		if a.cfg.UploadsProvider == config.UploadsStorage && !sc.IsBucket() {
			return core.Invalid("Studio images are kept in the recordings bucket (uploads.provider \"storage\"), so recordings need a bucket")
		}
		s, err := media.Open(sc)
		if err != nil {
			return core.Invalid("%s", err)
		}
		store = s
		storageReady = true
	}
	if in.has("oidc") {
		oc := oidcConfigFromSettings(next)
		oidcChanged = !oidcSame(prev.OIDC, next.OIDC)
		if oc.Enabled && oidcChanged {
			ctx, cancel := context.WithTimeout(c.Request().Context(), 15*time.Second)
			o, err := auth.NewOIDC(ctx, oc, a.cfg.RootURL)
			cancel()
			if err != nil {
				return core.Invalid("%s", err)
			}
			newOIDC = o
		}
	}
	if in.has("ai") {
		if _, err := ai.New(a.aiConfigFromSettings(next)); err != nil {
			return core.Invalid("%s", err)
		}
	}
	if in.has("payments") {
		g, err := payments.New(paymentsConfigFromSettings(next))
		if err != nil {
			return core.Invalid("%s", err)
		}
		newGateway = g
	}

	if err := a.co(c).SaveSettings(next); err != nil {
		return err
	}

	// Swap the live runtime clients to the saved settings.
	if in.has("email") && a.cfg.SMTPSender != nil {
		if err := a.cfg.SMTPSender.Configure(newEmailCfg, a.lo); err != nil {
			a.lo.Printf("settings: email: %v", err)
		}
	}
	if storageReady {
		a.setStore(a.co(c), store)
	}
	if in.has("oidc") && oidcChanged {
		if newOIDC != nil {
			a.auth.SetOIDC(newOIDC)
		} else {
			a.auth.SetOIDC(nil)
		}
	}
	if newGateway != nil {
		a.co(c).SetPayments(newGateway)
	}

	eff := a.effectiveSettingsFrom(next)
	return ok(c, a.settingsResponse(eff))
}

// setStore puts a recordings store in place (nil turns recordings off),
// and with uploads.provider "storage" keeps studio images in its bucket.
func (a *App) setStore(co *core.Core, store media.Store) {
	if store == nil {
		co.SetMedia(nil)
	} else {
		co.SetMedia(store)
	}
	if a.cfg.UploadsProvider != config.UploadsStorage {
		return
	}
	if b, ok := store.(*media.Bucket); ok {
		co.SetUploads(b.Uploads())
	} else {
		co.SetUploads(nil)
	}
}
