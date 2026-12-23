// Package config loads Invigil's configuration from a TOML file and the
// environment.
package config

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/toml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/v2"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/mailer"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/internal/payments"
)

// Config is the full application configuration.
type Config struct {
	App struct {
		Address  string `koanf:"address"`
		RootURL  string `koanf:"root_url"`
		SiteName string `koanf:"site_name"`
		// TrustedProxies are the addresses or networks of reverse proxies
		// whose X-Forwarded-For header is believed.
		TrustedProxies []string `koanf:"trusted_proxies"`
	} `koanf:"app"`

	DB struct {
		Host     string `koanf:"host"`
		Port     int    `koanf:"port"`
		User     string `koanf:"user"`
		Password string `koanf:"password"`
		Database string `koanf:"database"`
		SSLMode  string `koanf:"ssl_mode"`
		MaxOpen  int    `koanf:"max_open"`
		MaxIdle  int    `koanf:"max_idle"`
		// StatementTimeout cancels any one statement of the running site
		// that takes longer, so slow queries cannot hold every pooled
		// connection. IdleInTxTimeout ends a session left idle inside a
		// transaction. 0 turns either off; neither applies to --install
		// and --upgrade.
		StatementTimeout time.Duration `koanf:"statement_timeout"`
		IdleInTxTimeout  time.Duration `koanf:"idle_in_transaction_timeout"`
	} `koanf:"db"`

	Session struct {
		TTL           time.Duration `koanf:"ttl"`
		SecureCookies bool          `koanf:"secure_cookies"`
	} `koanf:"session"`

	SMTP mailer.Config   `koanf:"smtp"`
	OIDC auth.OIDCConfig `koanf:"oidc"`

	Uploads struct {
		// Provider is "filesystem", or "storage" to keep them in the
		// [storage] bucket (garage, s3 or r2). "garage" is the older
		// name of "storage".
		Provider string `koanf:"provider"`
		// Path is the directory uploaded images are kept in.
		Path string `koanf:"path"`
	} `koanf:"uploads"`

	// Storage is where proctoring recordings are kept: a directory on
	// this server (the default), Garage, S3 or R2.
	Storage media.StorageConfig `koanf:"storage"`

	// Recordings bounds the webcam chunks and screenshots streaming
	// through this server to and from storage.
	Recordings struct {
		// MaxUploads and MaxPlaybacks are how many may stream at once;
		// more wait up to 5 seconds, then get a 503.
		MaxUploads   int `koanf:"max_uploads"`
		MaxPlaybacks int `koanf:"max_playbacks"`
		// TransferTimeout is how long one upload or playback may take, so
		// a stalled connection gives its slot back.
		TransferTimeout time.Duration `koanf:"transfer_timeout"`
	} `koanf:"recordings"`

	AI ai.Config `koanf:"ai"`

	Certificates struct {
		// Typst is the typst program that draws certificates: a path, or
		// a name looked up on PATH. Defaults to "typst"; "" turns drawing
		// off, leaving certificate mails with the link only.
		Typst string `koanf:"typst"`
		// Fonts is a folder of extra fonts for certificate templates.
		Fonts string `koanf:"fonts"`
	} `koanf:"certificates"`

	// Payments is the Razorpay gateway for paid public exams.
	Payments payments.Config `koanf:"payments"`

	// MCP is the Model Context Protocol endpoint for AI agents, reached
	// with personal API tokens.
	MCP struct {
		Enabled bool `koanf:"enabled"`
		// MaxBodySize caps a request to /mcp, in bytes.
		MaxBodySize int64 `koanf:"max_body_size"`
		// RatePerMinute caps the calls one token makes in a minute.
		RatePerMinute int `koanf:"rate_per_minute"`
	} `koanf:"mcp"`

	// API is the REST API (/api/v1) for integrations such as an ERP or
	// an LMS, reached with team tokens made by an admin.
	API struct {
		Enabled bool `koanf:"enabled"`
		// MaxBodySize caps a request to /api/v1, in bytes.
		MaxBodySize int64 `koanf:"max_body_size"`
		// RatePerMinute caps the calls one token makes in a minute.
		RatePerMinute int `koanf:"rate_per_minute"`
	} `koanf:"api"`

	// Audit is how long the audit log keeps its entries: changes for
	// ChangeDays; exports, recordings watched and token calls for
	// AccessDays.
	Audit struct {
		ChangeDays int `koanf:"change_days"`
		AccessDays int `koanf:"access_days"`
	} `koanf:"audit"`

	// Demo turns the server into a public demo site (internal/demo): its
	// database is emptied and filled with samples at every start, and
	// everything that reaches outside the server is off.
	Demo struct {
		Enabled bool `koanf:"enabled"`
		// ResetEvery is how long the site runs before it starts over.
		ResetEvery time.Duration `koanf:"reset_every"`
	} `koanf:"demo"`
}

const envPrefix = "INVIGIL_"

// Load reads the TOML file at path (if it exists) and then overlays
// INVIGIL_* environment variables. INVIGIL_DB__PASSWORD maps to db.password.
func Load(path string) (*Config, error) {
	k := koanf.New(".")
	if path != "" {
		if _, err := os.Stat(path); err == nil {
			if err := k.Load(file.Provider(path), toml.Parser()); err != nil {
				return nil, fmt.Errorf("reading %s: %w", path, err)
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	if err := k.Load(env.Provider(envPrefix, ".", func(s string) string {
		return strings.ReplaceAll(strings.ToLower(strings.TrimPrefix(s, envPrefix)), "__", ".")
	}), nil); err != nil {
		return nil, fmt.Errorf("reading environment: %w", err)
	}

	// Set before reading so that an explicit 0 (off) is kept.
	var c Config
	c.DB.StatementTimeout = 15 * time.Second
	c.DB.IdleInTxTimeout = time.Minute
	c.Certificates.Typst = "typst"
	if err := k.Unmarshal("", &c); err != nil {
		return nil, fmt.Errorf("parsing config: %w", err)
	}
	c.defaults()
	if c.Demo.Enabled {
		c.closeForDemo()
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Config) defaults() {
	if c.App.Address == "" {
		c.App.Address = "127.0.0.1:9000"
	}
	if c.App.SiteName == "" {
		c.App.SiteName = "Invigil"
	}
	c.App.RootURL = strings.TrimRight(c.App.RootURL, "/")
	if c.App.RootURL == "" {
		c.App.RootURL = "http://localhost:9000"
	}
	if c.DB.Host == "" {
		c.DB.Host = "127.0.0.1"
	}
	if c.DB.Port == 0 {
		c.DB.Port = 5432
	}
	if c.DB.SSLMode == "" {
		c.DB.SSLMode = "disable"
	}
	if c.DB.MaxOpen == 0 {
		c.DB.MaxOpen = 25
	}
	// Idle connections are kept up to the pool's size, so a burst does not
	// close connections that the next one has to open and prepare again.
	if c.DB.MaxIdle == 0 || c.DB.MaxIdle > c.DB.MaxOpen {
		c.DB.MaxIdle = c.DB.MaxOpen
	}
	if c.Session.TTL <= 0 {
		c.Session.TTL = 24 * time.Hour
	}
	if c.MCP.MaxBodySize <= 0 {
		c.MCP.MaxBodySize = 1 << 20
	}
	if c.MCP.RatePerMinute <= 0 {
		c.MCP.RatePerMinute = 120
	}
	if c.API.MaxBodySize <= 0 {
		c.API.MaxBodySize = 4 << 20
	}
	if c.API.RatePerMinute <= 0 {
		c.API.RatePerMinute = 300
	}
	switch c.Uploads.Provider {
	case "":
		c.Uploads.Provider = UploadsFilesystem
	case "garage":
		c.Uploads.Provider = UploadsStorage
	}
	if c.Recordings.MaxUploads <= 0 {
		c.Recordings.MaxUploads = 1024
	}
	if c.Recordings.MaxPlaybacks <= 0 {
		c.Recordings.MaxPlaybacks = 256
	}
	if c.Recordings.TransferTimeout <= 0 {
		c.Recordings.TransferTimeout = time.Minute
	}
	if c.Uploads.Path == "" {
		c.Uploads.Path = "uploads"
	}
	if c.Audit.ChangeDays <= 0 {
		c.Audit.ChangeDays = 730
	}
	if c.Audit.AccessDays <= 0 {
		c.Audit.AccessDays = 90
	}
	if c.Demo.ResetEvery == 0 {
		c.Demo.ResetEvery = 24 * time.Hour
	}
}

// closeForDemo turns off what a demo site must not do for strangers,
// whatever the rest of the configuration says: send mail, keep recordings
// of visitors, spend money on AI, take payments, or hand out API access.
func (c *Config) closeForDemo() {
	c.SMTP = mailer.Config{}
	c.OIDC = auth.OIDCConfig{}
	c.Storage = media.StorageConfig{Provider: media.ProviderNone}
	c.Uploads.Provider = UploadsFilesystem
	c.AI.APIKey = ""
	c.Payments = payments.Config{}
	c.MCP.Enabled = false
	c.API.Enabled = false
}

// Where studio images are kept (uploads.provider).
const (
	// UploadsFilesystem keeps them in uploads.path.
	UploadsFilesystem = "filesystem"
	// UploadsStorage keeps them in the recordings bucket, under uploads/.
	UploadsStorage = "storage"
)

func (c *Config) validate() error {
	u, err := url.Parse(c.App.RootURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("app.root_url must be an http(s) URL, got %q", c.App.RootURL)
	}
	if c.DB.User == "" || c.DB.Database == "" {
		return fmt.Errorf("db.user and db.database are required")
	}
	switch c.Uploads.Provider {
	case UploadsFilesystem:
	case UploadsStorage:
		if !c.Storage.IsBucket() || !c.Storage.Enabled() {
			return fmt.Errorf("uploads.provider \"storage\" needs a [storage] bucket (garage, s3 or r2); with recordings on the filesystem use \"filesystem\"")
		}
	default:
		return fmt.Errorf("uploads.provider %q is not supported (use \"filesystem\" or \"storage\")", c.Uploads.Provider)
	}
	// The keys may be missing here: `invigil --install` makes them
	// and saves them in the database.
	if err := c.Storage.ValidateEndpoints(); err != nil {
		return err
	}
	for name, d := range map[string]time.Duration{
		"db.statement_timeout":           c.DB.StatementTimeout,
		"db.idle_in_transaction_timeout": c.DB.IdleInTxTimeout,
	} {
		if d < 0 || d > 0 && d < time.Millisecond {
			return fmt.Errorf("%s must be 0 (off) or at least 1ms, got %s", name, d)
		}
	}
	switch c.DB.SSLMode {
	case "disable", "require", "verify-ca", "verify-full":
	default:
		return fmt.Errorf("db.ssl_mode %q is not valid", c.DB.SSLMode)
	}
	if u.Scheme == "https" && !c.Session.SecureCookies {
		return fmt.Errorf("session.secure_cookies must be true when app.root_url is https")
	}
	if _, err := c.ProxyNets(); err != nil {
		return err
	}
	if d := c.Demo.ResetEvery; c.Demo.Enabled && d < 10*time.Minute {
		return fmt.Errorf("demo.reset_every must be at least 10m, got %s", d)
	}
	if f := c.Certificates.Fonts; f != "" {
		if st, err := os.Stat(f); err != nil || !st.IsDir() {
			return fmt.Errorf("certificates.fonts: %q is not a folder", f)
		}
	}
	return nil
}

// TypstPath returns the typst program to draw certificates with, or "" when
// drawing is turned off. An error says it is configured but not found;
// Invigil then runs without drawing certificates.
func (c *Config) TypstPath() (string, error) {
	if c.Certificates.Typst == "" {
		return "", nil
	}
	p, err := exec.LookPath(c.Certificates.Typst)
	if err != nil {
		return "", fmt.Errorf("certificates.typst: %q cannot be run: %v", c.Certificates.Typst, err)
	}
	return p, nil
}

// ProxyNets returns app.trusted_proxies as networks. A bare address means
// that one host.
func (c *Config) ProxyNets() ([]*net.IPNet, error) {
	var out []*net.IPNet
	// From the environment the list arrives as one comma-separated value.
	for _, s := range strings.Split(strings.Join(c.App.TrustedProxies, ","), ",") {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if ip := net.ParseIP(s); ip != nil {
			bits := 128
			if ip.To4() != nil {
				ip, bits = ip.To4(), 32
			}
			out = append(out, &net.IPNet{IP: ip, Mask: net.CIDRMask(bits, bits)})
			continue
		}
		_, n, err := net.ParseCIDR(s)
		if err != nil {
			return nil, fmt.Errorf("app.trusted_proxies: %q is not an IP address or CIDR network", s)
		}
		if ones, _ := n.Mask.Size(); ones == 0 {
			return nil, fmt.Errorf("app.trusted_proxies: %q would trust every address", s)
		}
		out = append(out, n)
	}
	return out, nil
}

// DSN returns the PostgreSQL connection string.
func (c *Config) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DB.User, c.DB.Password),
		Host:   fmt.Sprintf("%s:%d", c.DB.Host, c.DB.Port),
		Path:   "/" + c.DB.Database,
	}
	q := u.Query()
	q.Set("sslmode", c.DB.SSLMode)
	u.RawQuery = q.Encode()
	return u.String()
}

// AppDSN is DSN with the running site's session limits
// (db.statement_timeout, db.idle_in_transaction_timeout) as startup
// parameters, so every pooled connection carries them.
func (c *Config) AppDSN() string {
	u, err := url.Parse(c.DSN())
	if err != nil {
		return c.DSN()
	}
	q := u.Query()
	if d := c.DB.StatementTimeout; d > 0 {
		q.Set("statement_timeout", strconv.FormatInt(d.Milliseconds(), 10))
	}
	if d := c.DB.IdleInTxTimeout; d > 0 {
		q.Set("idle_in_transaction_session_timeout", strconv.FormatInt(d.Milliseconds(), 10))
	}
	u.RawQuery = q.Encode()
	return u.String()
}
