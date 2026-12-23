package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSampleConfigLoads(t *testing.T) {
	c, err := Load(filepath.Join("..", "..", "config.sample.toml"))
	if err != nil {
		t.Fatalf("config.sample.toml does not load: %v", err)
	}
	if c.App.Address != "127.0.0.1:9000" || c.DB.Database != "invigil" || c.Session.TTL != 24*time.Hour {
		t.Fatalf("unexpected values: %+v", c)
	}
	if c.SMTP.Enabled() || c.OIDC.Enabled {
		t.Fatal("sample config should not enable smtp or oidc")
	}
}

func TestDefaultsAndEnvOverride(t *testing.T) {
	p := write(t, `
[app]
root_url = "http://exams.test/"
[db]
user = "u"
database = "d"
`)
	t.Setenv("INVIGIL_DB__PASSWORD", "from-env")
	t.Setenv("INVIGIL_APP__SITE_NAME", "My Exams")
	t.Setenv("INVIGIL_SESSION__TTL", "2h")
	t.Setenv("INVIGIL_RECORDINGS__MAX_UPLOADS", "2000")

	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.Password != "from-env" || c.App.SiteName != "My Exams" || c.Session.TTL != 2*time.Hour {
		t.Fatalf("env override failed: %+v", c)
	}
	if c.App.RootURL != "http://exams.test" {
		t.Fatalf("trailing slash not trimmed: %q", c.App.RootURL)
	}
	// Typst is looked up on PATH by default; "" turns it off, and one that
	// is not installed is reported, not fatal.
	if c.Certificates.Typst != "typst" {
		t.Fatalf("typst by default: %q", c.Certificates.Typst)
	}
	c.Certificates.Typst = "sh"
	if p, err := c.TypstPath(); err != nil || !strings.HasSuffix(p, "/sh") {
		t.Fatalf("typst path: %q %v", p, err)
	}
	c.Certificates.Typst = "no-such-typst-here"
	if p, err := c.TypstPath(); err == nil || p != "" {
		t.Fatalf("a missing typst: %q %v", p, err)
	}
	c.Certificates.Typst = ""
	if p, err := c.TypstPath(); err != nil || p != "" {
		t.Fatalf("typst turned off: %q %v", p, err)
	}
	if r := c.Recordings; r.MaxUploads != 2000 || r.MaxPlaybacks != 256 || r.TransferTimeout != time.Minute {
		t.Fatalf("recordings: %+v", r)
	}
	// Recordings go to a directory on this server unless told otherwise.
	if c.Storage.Kind() != "filesystem" || !c.Storage.Ready() || c.Storage.DiskPath() != "recordings" || c.Uploads.Provider != UploadsFilesystem {
		t.Fatalf("storage defaults: %+v", c.Storage)
	}
	if c.DB.Port != 5432 || c.DB.SSLMode != "disable" || c.DB.MaxOpen != 25 || c.DB.MaxIdle != 25 {
		t.Fatalf("defaults not applied: %+v", c.DB)
	}
	dsn := c.DSN()
	if !strings.HasPrefix(dsn, "postgres://u:from-env@127.0.0.1:5432/d") || !strings.Contains(dsn, "sslmode=disable") {
		t.Fatalf("unexpected DSN shape")
	}
}

func TestTrustedProxies(t *testing.T) {
	base := "[db]\nuser = \"u\"\ndatabase = \"d\"\n[app]\n"
	c, err := Load(write(t, base+`trusted_proxies = ["10.0.3.7", "172.18.0.0/16", "fd00::1"]`))
	if err != nil {
		t.Fatal(err)
	}
	nets, err := c.ProxyNets()
	if err != nil || len(nets) != 3 {
		t.Fatalf("nets: %v %v", nets, err)
	}
	if nets[0].String() != "10.0.3.7/32" || nets[1].String() != "172.18.0.0/16" || nets[2].String() != "fd00::1/128" {
		t.Fatalf("parsed as %v", nets)
	}
	// Nothing listed, nothing extra trusted.
	if c, err = Load(write(t, base)); err != nil {
		t.Fatal(err)
	}
	if nets, _ := c.ProxyNets(); len(nets) != 0 {
		t.Fatalf("default: %v", nets)
	}
	// From the environment, comma separated.
	t.Setenv("INVIGIL_APP__TRUSTED_PROXIES", "10.0.3.7,10.0.3.8")
	if c, err = Load(write(t, base)); err != nil {
		t.Fatal(err)
	}
	if nets, _ := c.ProxyNets(); len(nets) != 2 {
		t.Fatalf("from env: %v", nets)
	}
	os.Unsetenv("INVIGIL_APP__TRUSTED_PROXIES")
	for _, bad := range []string{`["proxy.internal"]`, `["0.0.0.0/0"]`, `["::/0"]`, `["10.0.0.0/33"]`} {
		if _, err := Load(write(t, base+"trusted_proxies = "+bad)); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
			t.Errorf("%s accepted: %v", bad, err)
		}
	}
}

func TestDSNEscapesPassword(t *testing.T) {
	t.Setenv("INVIGIL_DB__USER", "u")
	t.Setenv("INVIGIL_DB__DATABASE", "d")
	t.Setenv("INVIGIL_DB__PASSWORD", "p@ss/w:rd?x")
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(c.DSN(), "p@ss/w:rd?x") {
		t.Fatal("password with URL characters was not escaped in the DSN")
	}
}

func TestValidation(t *testing.T) {
	bad := map[string]string{
		"missing db": `[app]
root_url = "http://x.test"`,
		"bad root url": `[app]
root_url = "ftp://x"
[db]
user = "u"
database = "d"`,
		"bad ssl mode": `[db]
user = "u"
database = "d"
ssl_mode = "sometimes"`,
		"https without secure cookies": `[app]
root_url = "https://x.test"
[db]
user = "u"
database = "d"`,
		"negative statement timeout": `[db]
user = "u"
database = "d"
statement_timeout = "-1s"`,
		"sub-millisecond idle timeout": `[db]
user = "u"
database = "d"
idle_in_transaction_timeout = "10us"`,
		"malformed toml": `[app`,
		"fonts folder that is not there": `[db]
user = "u"
database = "d"
[certificates]
fonts = "/no/such/fonts/folder"`,
		"unknown uploads provider": `[db]
user = "u"
database = "d"
[uploads]
provider = "ftp"`,
		"garage uploads without a bucket": `[db]
user = "u"
database = "d"
[uploads]
provider = "garage"`,
		"s3 is not an uploads provider": `[db]
user = "u"
database = "d"
[uploads]
provider = "s3"`,
		"bucket uploads with recordings on the filesystem": `[db]
user = "u"
database = "d"
[uploads]
provider = "storage"
[storage]
provider = "filesystem"`,
		"unknown storage provider": `[db]
user = "u"
database = "d"
[storage]
provider = "dropbox"`,
		"s3 without a bucket": `[db]
user = "u"
database = "d"
[storage]
provider = "s3"`,
		"r2 without an endpoint": `[db]
user = "u"
database = "d"
[storage]
provider = "r2"
bucket = "recordings"`,
		"bad size limit": `[db]
user = "u"
database = "d"
[storage]
max_size = "plenty"`,
		"bucket without endpoint": `[db]
user = "u"
database = "d"
[storage]
bucket = "recordings"`,
		"plain http to a public host": `[db]
user = "u"
database = "d"
[storage]
bucket = "recordings"
endpoint = "http://garage.example.com:3900"`,
		"bucket over plain http": `[db]
user = "u"
database = "d"
[storage]
bucket = "recordings"
endpoint = "http://storage.example.com"
access_key = "placeholder"
secret_key = "placeholder"`,
	}
	for name, body := range bad {
		if _, err := Load(write(t, body)); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}

	okCfg := write(t, `[app]
root_url = "https://x.test"
[db]
user = "u"
database = "d"
ssl_mode = "verify-full"
[session]
secure_cookies = true`)
	if _, err := Load(okCfg); err != nil {
		t.Fatalf("valid https config rejected: %v", err)
	}

	// A Garage bucket for recordings, also used for studio images. The
	// keys may be missing: --install saves them in the database.
	c, err := Load(write(t, `[db]
user = "u"
database = "d"
[uploads]
provider = "garage"
[storage]
bucket = "recordings"
endpoint = "http://garage:3900"
admin_endpoint = "http://garage:3903"
admin_token = "placeholder-token"`))
	if err != nil {
		t.Fatalf("valid storage config without keys rejected: %v", err)
	}
	// "garage" is the older name of "storage".
	if c.Storage.Kind() != "garage" || !c.Storage.Enabled() || c.Storage.HasKeys() || c.Uploads.Provider != UploadsStorage {
		t.Fatalf("storage config: %+v", c.Storage)
	}
	// Or they come from the environment.
	t.Setenv("INVIGIL_STORAGE__ACCESS_KEY", "placeholder-access")
	t.Setenv("INVIGIL_STORAGE__SECRET_KEY", "placeholder-secret")
	c, err = Load(write(t, `[db]
user = "u"
database = "d"
[storage]
bucket = "recordings"
endpoint = "https://s3.garage.example.com"`))
	if err != nil {
		t.Fatalf("valid storage config rejected: %v", err)
	}
	if c.Storage.SecretKey != "placeholder-secret" || c.Storage.Validate() != nil {
		t.Fatalf("storage config: %+v", c.Storage)
	}
	t.Setenv("INVIGIL_STORAGE__ACCESS_KEY", "")
	t.Setenv("INVIGIL_STORAGE__SECRET_KEY", "")

	// Recordings in an R2 bucket, chosen from the environment, studio
	// images with them.
	t.Setenv("INVIGIL_STORAGE__PROVIDER", "r2")
	t.Setenv("INVIGIL_STORAGE__ENDPOINT", "https://0123abcd.r2.cloudflarestorage.com")
	c, err = Load(write(t, `[db]
user = "u"
database = "d"
[uploads]
provider = "storage"
[storage]
bucket = "recordings"
max_size = "2TiB"`))
	if err != nil {
		t.Fatalf("r2 config rejected: %v", err)
	}
	if lim, _ := c.Storage.Limit(); c.Storage.Kind() != "r2" || c.Storage.SignRegion() != "auto" || lim != 2<<40 || c.Uploads.Provider != UploadsStorage {
		t.Fatalf("r2 config: %+v", c.Storage)
	}
	// An empty variable would still override the file: unset them.
	os.Unsetenv("INVIGIL_STORAGE__PROVIDER")
	os.Unsetenv("INVIGIL_STORAGE__ENDPOINT")

	// Amazon S3 needs no endpoint.
	c, err = Load(write(t, `[db]
user = "u"
database = "d"
[storage]
provider = "s3"
region = "ap-south-1"
bucket = "recordings"`))
	if err != nil || c.Storage.Kind() != "s3" || c.Storage.Ready() {
		t.Fatalf("s3 config: %+v %v", c.Storage, err)
	}

	// A missing file is fine when the environment supplies the config.
	t.Setenv("INVIGIL_DB__USER", "u")
	t.Setenv("INVIGIL_DB__DATABASE", "d")
	if _, err := Load(filepath.Join(t.TempDir(), "absent.toml")); err != nil {
		t.Fatalf("missing file with env config: %v", err)
	}
}

func TestSessionTimeouts(t *testing.T) {
	base := `[db]
user = "u"
database = "d"
`
	c, err := Load(write(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if c.DB.StatementTimeout != 15*time.Second || c.DB.IdleInTxTimeout != time.Minute {
		t.Fatalf("timeout defaults: %+v", c.DB)
	}
	app := c.AppDSN()
	if !strings.Contains(app, "statement_timeout=15000") || !strings.Contains(app, "idle_in_transaction_session_timeout=60000") ||
		!strings.Contains(app, "sslmode=disable") {
		t.Fatalf("app DSN lacks the limits: %s", app)
	}
	// Migrations connect without them.
	if strings.Contains(c.DSN(), "timeout") {
		t.Fatalf("plain DSN carries a timeout: %s", c.DSN())
	}

	c, err = Load(write(t, base+`statement_timeout = "0"
idle_in_transaction_timeout = "2m30s"
`))
	if err != nil {
		t.Fatal(err)
	}
	app = c.AppDSN()
	if c.DB.StatementTimeout != 0 || strings.Contains(app, "statement_timeout=") ||
		!strings.Contains(app, "idle_in_transaction_session_timeout=150000") {
		t.Fatalf("explicit 0 not kept as off: %+v %s", c.DB, app)
	}

	t.Setenv("INVIGIL_DB__STATEMENT_TIMEOUT", "5s")
	c, err = Load(write(t, base))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(c.AppDSN(), "statement_timeout=5000") {
		t.Fatalf("env override: %s", c.AppDSN())
	}
}

func TestMaxIdleFollowsMaxOpen(t *testing.T) {
	for _, tc := range []struct {
		body          string
		maxOpen, idle int
	}{
		{"", 25, 25},
		{"max_open = 40\n", 40, 40},
		{"max_open = 40\nmax_idle = 5\n", 40, 5},
		{"max_open = 10\nmax_idle = 30\n", 10, 10},
	} {
		c, err := Load(write(t, "[db]\nuser = \"u\"\ndatabase = \"d\"\n"+tc.body))
		if err != nil {
			t.Fatal(err)
		}
		if c.DB.MaxOpen != tc.maxOpen || c.DB.MaxIdle != tc.idle {
			t.Fatalf("%q: max_open %d max_idle %d, want %d %d", tc.body, c.DB.MaxOpen, c.DB.MaxIdle, tc.maxOpen, tc.idle)
		}
	}
}

// An explicit empty certificates.typst is kept, turning drawing off.
func TestTypstOff(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.toml")
	if err := os.WriteFile(p, []byte("[db]\nuser = \"u\"\ndatabase = \"d\"\n[certificates]\ntypst = \"\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if c.Certificates.Typst != "" {
		t.Fatalf("typst: %q", c.Certificates.Typst)
	}
}

func TestDemo(t *testing.T) {
	body := `
[app]
root_url = "https://demo.test"
[session]
secure_cookies = true
[db]
user = "u"
database = "d"
[smtp]
host = "smtp.test"
from = "x@example.com"
[uploads]
provider = "garage"
[storage]
bucket = "b"
endpoint = "http://127.0.0.1:3900"
[ai]
api_key = "placeholder"
[payments]
key_id = "placeholder"
key_secret = "placeholder"
[mcp]
enabled = true
[api]
enabled = true
[demo]
`
	c, err := Load(write(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if c.Demo.Enabled || !c.SMTP.Enabled() || !c.MCP.Enabled || c.AI.APIKey == "" {
		t.Fatalf("an ordinary site was closed: %+v", c)
	}
	// Whatever else is configured, a demo reaches nothing outside itself.
	c, err = Load(write(t, body+"enabled = true\n"))
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTP.Enabled() || c.Storage.Enabled() || c.Storage.Kind() != "none" || c.OIDC.Enabled || c.AI.APIKey != "" || c.Payments.KeyID != "" ||
		c.MCP.Enabled || c.API.Enabled || c.Uploads.Provider != "filesystem" {
		t.Fatalf("left on in a demo: %+v", c)
	}
	if c.Demo.ResetEvery != 24*time.Hour {
		t.Fatalf("reset_every: %s", c.Demo.ResetEvery)
	}
	if _, err := Load(write(t, body+"enabled = true\nreset_every = \"5s\"\n")); err == nil || !strings.Contains(err.Error(), "reset_every") {
		t.Fatalf("a reset every 5 seconds: %v", err)
	}
}
