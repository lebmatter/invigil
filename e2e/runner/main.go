// Command runner runs the Cypress end-to-end tests against a throwaway
// Invigil.
//
// It creates an empty database on the test PostgreSQL (the one the Go tests
// use), builds the server from the working tree, installs the schema, starts
// the server on a spare port and then runs Cypress against it. Everything is
// removed again at the end.
//
// While the tests run it also serves a small control API on the next port,
// for what a browser test cannot do through the site: read the outgoing
// mail, set a user's password, move a schedule in time (control.go). The
// same server stands in for the AI provider (fakeai.go), so AI generation in
// the studio can be tested without a key or a network.
//
// Run it from the repository root: `make test-e2e`, or
//
//	go build -o e2e/.tmp/runner ./e2e/runner
//	e2e/.tmp/runner [--port 9100] [--spec 'cypress/e2e/auth*.cy.js'] [--open] [--serve]
package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	_ "github.com/lib/pq"
	flag "github.com/spf13/pflag"

	"github.com/lebmatter/invigil/internal/testutil"
)

// The first admin of the throwaway site. Not a secret: the database lives
// only for the length of one run.
const (
	adminEmail    = "admin@e2e.test"
	adminPassword = "e2e-admin-password"
)

func main() {
	var (
		port    = flag.Int("port", 9100, "port for the server under test; the control API takes the next one")
		spec    = flag.String("spec", "", "run only the specs matching this glob (relative to e2e/)")
		open    = flag.Bool("open", false, "open the Cypress app instead of running headless")
		serve   = flag.Bool("serve", false, "start the server and the control API, then wait: for running Cypress by hand")
		browser = flag.String("browser", "", "browser for Cypress to use (default: its bundled Electron)")
	)
	flag.Parse()
	lo := log.New(os.Stderr, "e2e: ", 0)

	code, err := run(lo, *port, *spec, *browser, *open, *serve)
	if err != nil {
		lo.Printf("%v", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func run(lo *log.Logger, port int, spec, browser string, open, serve bool) (int, error) {
	if _, err := os.Stat("schema.sql"); err != nil {
		return 1, errors.New("run this from the repository root")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	tmp, err := filepath.Abs(filepath.Join("e2e", ".tmp"))
	if err != nil {
		return 1, err
	}
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return 1, err
	}

	// ---- ports -------------------------------------------------------------
	// Before the database, which is named after the port: a run on ports
	// another run is using must stop here, not drop that run's database.
	// The control port is held to the very end, after the database is
	// dropped, so the next run cannot begin in between.
	controlAddr := fmt.Sprintf("127.0.0.1:%d", port+1)
	ctl, err := net.Listen("tcp", controlAddr)
	if err != nil {
		return 1, fmt.Errorf("port %d is in use, perhaps by another run; choose another with --port (E2E_PORT): %w", port+1, err)
	}
	defer ctl.Close()
	ctlSrv := &http.Server{ReadHeaderTimeout: 10 * time.Second}
	defer ctlSrv.Close()
	probe, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return 1, fmt.Errorf("port %d is in use, perhaps by another run; choose another with --port (E2E_PORT): %w", port, err)
	}
	probe.Close() // for the server, started below

	// ---- database ----------------------------------------------------------
	admin, err := serverDSN()
	if err != nil {
		return 1, err
	}
	dbName := fmt.Sprintf("invigil_e2e_%d", port)
	adminDB, err := sql.Open("postgres", admin.String())
	if err != nil {
		return 1, err
	}
	defer adminDB.Close()
	if err := adminDB.PingContext(ctx); err != nil {
		return 1, fmt.Errorf("the test PostgreSQL at %s is not reachable (set INVIGIL_E2E_DB or INVIGIL_TEST_DB): %w", admin.Host, err)
	}
	// The name is built from a number above, so it is safe to splice in.
	if _, err := adminDB.Exec(`DROP DATABASE IF EXISTS ` + dbName + ` WITH (FORCE)`); err != nil {
		return 1, fmt.Errorf("dropping the old %s: %w", dbName, err)
	}
	if _, err := adminDB.Exec(`CREATE DATABASE ` + dbName); err != nil {
		return 1, fmt.Errorf("creating %s: %w", dbName, err)
	}
	defer func() {
		if _, err := adminDB.Exec(`DROP DATABASE IF EXISTS ` + dbName + ` WITH (FORCE)`); err != nil {
			lo.Printf("dropping %s: %v", dbName, err)
		}
	}()

	site := *admin
	site.Path = "/" + dbName
	db, err := sql.Open("postgres", site.String())
	if err != nil {
		return 1, err
	}
	defer db.Close()

	// ---- server ------------------------------------------------------------
	bin := filepath.Join(tmp, fmt.Sprintf("invigil-%d", port))
	lo.Println("building the server")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, "./cmd/invigil")
	// A static binary: it runs wherever the tests do, even when the Go
	// toolchain is in a container of its own.
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	build.Stdout, build.Stderr = os.Stderr, os.Stderr
	if err := build.Run(); err != nil {
		return 1, fmt.Errorf("go build: %w", err)
	}

	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	controlURL := "http://" + controlAddr
	uploads := filepath.Join(tmp, fmt.Sprintf("uploads-%d", port))
	os.RemoveAll(uploads)
	defer os.RemoveAll(uploads)
	// Recordings go to the filesystem, the default provider, in a
	// directory of this run's own.
	recordings := filepath.Join(tmp, fmt.Sprintf("recordings-%d", port))
	os.RemoveAll(recordings)
	defer os.RemoveAll(recordings)

	pw, _ := admin.User.Password()
	dbPort := admin.Port()
	if dbPort == "" {
		dbPort = "5432"
	}
	sslmode := admin.Query().Get("sslmode")
	if sslmode == "" {
		sslmode = "disable"
	}
	// Only what is listed here reaches the server: a developer's own
	// INVIGIL_* settings (SMTP, a real AI key) must not leak into a test run.
	env := []string{
		"PATH=" + os.Getenv("PATH"),
		"HOME=" + os.Getenv("HOME"),
		fmt.Sprintf("INVIGIL_APP__ADDRESS=127.0.0.1:%d", port),
		"INVIGIL_APP__ROOT_URL=" + baseURL,
		"INVIGIL_APP__SITE_NAME=Invigil",
		"INVIGIL_DB__HOST=" + admin.Hostname(),
		"INVIGIL_DB__PORT=" + dbPort,
		"INVIGIL_DB__USER=" + admin.User.Username(),
		"INVIGIL_DB__PASSWORD=" + pw,
		"INVIGIL_DB__DATABASE=" + dbName,
		"INVIGIL_DB__SSL_MODE=" + sslmode,
		"INVIGIL_UPLOADS__PATH=" + uploads,
		"INVIGIL_STORAGE__PROVIDER=filesystem",
		"INVIGIL_STORAGE__PATH=" + recordings,
		// The AI provider is the fake one served by this program.
		"INVIGIL_AI__API_KEY=e2e-fake-key",
		"INVIGIL_AI__BASE_URL=" + controlURL + "/ai",
		"INVIGIL_AI__TEXT_MODEL=e2e-text",
		"INVIGIL_AI__IMAGE_MODEL=e2e-image",
		// The MCP endpoint, for AI agents with API tokens.
		"INVIGIL_MCP__ENABLED=true",
		// The REST API, for integrations with team tokens.
		"INVIGIL_API__ENABLED=true",
	}
	// Certificates are drawn by the Typst that `make typst` puts in bin/,
	// or else by a typst on PATH.
	if typst, err := filepath.Abs(filepath.Join("bin", "typst")); err == nil {
		if _, err := os.Stat(typst); err == nil {
			env = append(env, "INVIGIL_CERTIFICATES__TYPST="+typst)
		}
	}
	// The server keeps the machine's time zone, as the browser does: the
	// studio shows and takes wall-clock times. An empty TZ would mean UTC.
	if tz, ok := os.LookupEnv("TZ"); ok && tz != "" {
		env = append(env, "TZ="+tz)
	}
	// A config file that does not exist: the server then runs on the
	// environment above alone, whatever config.toml the developer keeps.
	noConfig := filepath.Join(tmp, "no-config.toml")

	install := exec.CommandContext(ctx, bin, "--config", noConfig, "--install", "--admin-email", adminEmail)
	install.Env = env
	if out, err := install.CombinedOutput(); err != nil {
		return 1, fmt.Errorf("--install: %w\n%s", err, out)
	}
	if err := setPassword(db, adminEmail, adminPassword); err != nil {
		return 1, err
	}

	ctlSrv.Handler = controlHandler(db, lo)
	go ctlSrv.Serve(ctl)

	logPath := filepath.Join(tmp, fmt.Sprintf("server-%d.log", port))
	logFile, err := os.Create(logPath)
	if err != nil {
		return 1, err
	}
	defer logFile.Close()
	srv := exec.Command(bin, "--config", noConfig)
	srv.Env = env
	srv.Stdout, srv.Stderr = logFile, logFile
	if err := srv.Start(); err != nil {
		return 1, err
	}
	exited := make(chan error, 1)
	go func() { exited <- srv.Wait() }()
	defer func() {
		srv.Process.Signal(syscall.SIGTERM)
		select {
		case <-exited:
		case <-time.After(20 * time.Second):
			srv.Process.Kill()
		}
	}()
	if err := waitReady(ctx, baseURL+"/api/ping", exited); err != nil {
		return 1, fmt.Errorf("the server did not start (see %s): %w", logPath, err)
	}
	lo.Printf("server at %s (log: %s), control API at %s", baseURL, logPath, controlURL)

	cyEnv := append(os.Environ(),
		"CYPRESS_BASE_URL="+baseURL,
		"CYPRESS_controlUrl="+controlURL,
		"CYPRESS_adminEmail="+adminEmail,
		"CYPRESS_adminPassword="+adminPassword,
		// Nothing about a run leaves this machine.
		"CYPRESS_CRASH_REPORTS=0",
		"CYPRESS_COMMERCIAL_RECOMMENDATIONS=0",
		// A fake camera and no permission prompt, for exams with video proctoring.
		"ELECTRON_EXTRA_LAUNCH_ARGS=--use-fake-ui-for-media-stream --use-fake-device-for-media-stream",
	)

	if serve {
		lo.Println("serving until interrupted. In another shell, from e2e/:")
		lo.Printf("  CYPRESS_BASE_URL=%s CYPRESS_controlUrl=%s CYPRESS_adminEmail=%s CYPRESS_adminPassword=%s npx cypress open",
			baseURL, controlURL, adminEmail, adminPassword)
		select {
		case <-ctx.Done():
		case err := <-exited:
			exited <- err
			return 1, fmt.Errorf("the server stopped: %v", err)
		}
		return 0, nil
	}

	// ---- cypress -----------------------------------------------------------
	if _, err := os.Stat(filepath.Join("e2e", "node_modules", "cypress")); err != nil {
		lo.Println("installing Cypress (npm ci)")
		npm := exec.CommandContext(ctx, "npm", "ci", "--no-audit", "--no-fund")
		npm.Dir = "e2e"
		npm.Stdout, npm.Stderr = os.Stderr, os.Stderr
		if err := npm.Run(); err != nil {
			return 1, fmt.Errorf("npm ci: %w", err)
		}
	}
	args := []string{"cypress", "run"}
	if open {
		args = []string{"cypress", "open", "--e2e"}
	}
	if spec != "" && !open {
		args = append(args, "--spec", spec)
	}
	if browser != "" {
		args = append(args, "--browser", browser)
	}
	cy := exec.CommandContext(ctx, "npx", args...)
	cy.Dir = "e2e"
	cy.Env = cyEnv
	cy.Stdin, cy.Stdout, cy.Stderr = os.Stdin, os.Stdout, os.Stderr
	cy.Cancel = func() error { return cy.Process.Signal(os.Interrupt) }
	cy.WaitDelay = 10 * time.Second
	err = cy.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		// Cypress exits with the number of failed specs.
		return ee.ExitCode(), fmt.Errorf("cypress: %d failed (server log: %s)", ee.ExitCode(), logPath)
	}
	if err != nil {
		return 1, fmt.Errorf("cypress: %w", err)
	}
	return 0, nil
}

// serverDSN is the PostgreSQL the throwaway database is made on: the Go
// tests' server unless INVIGIL_E2E_DB names another. The user must be
// allowed to create databases.
func serverDSN() (*url.URL, error) {
	raw := testutil.DefaultDSN
	for _, k := range []string{"INVIGIL_E2E_DB", "INVIGIL_TEST_DB"} {
		if v := os.Getenv(k); v != "" {
			raw = v
			break
		}
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User == nil {
		return nil, errors.New("the test database must be given as a postgres:// URL")
	}
	// A browser test suite has no business on a remote database.
	if ip := net.ParseIP(u.Hostname()); u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, fmt.Errorf("refusing to run against %s: the end-to-end tests only use a PostgreSQL on this machine", u.Hostname())
	}
	if strings.TrimPrefix(u.Path, "/") == "" {
		u.Path = "/postgres"
	}
	return u, nil
}

func waitReady(ctx context.Context, pingURL string, exited chan error) error {
	deadline := time.After(30 * time.Second)
	for {
		res, err := http.Get(pingURL)
		if err == nil {
			res.Body.Close()
			if res.StatusCode == http.StatusOK {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-exited:
			exited <- err
			return fmt.Errorf("it exited: %v", err)
		case <-deadline:
			return errors.New("no answer after " + strconv.Itoa(30) + "s")
		case <-time.After(200 * time.Millisecond):
		}
	}
}
