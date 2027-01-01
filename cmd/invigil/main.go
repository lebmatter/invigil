// Command invigil runs the Invigil proctored examination server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/stuffbin"
	flag "github.com/spf13/pflag"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/demo"
	"github.com/lebmatter/invigil/internal/jobs"
	"github.com/lebmatter/invigil/internal/mailer"
	"github.com/lebmatter/invigil/internal/media"
	"github.com/lebmatter/invigil/internal/payments"
	"github.com/lebmatter/invigil/internal/realtime"
	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/internal/web"
	"github.com/lebmatter/invigil/models"
)

var version = "dev"

// assets are the paths stuffed into the binary, and read from the working
// directory when running an unstuffed build (go run).
var assets = []string{"schema.sql", "queries.sql", "config.sample.toml", "static", "templates"}

func main() {
	var (
		cfgPath    = flag.String("config", "config.toml", "path to the config file")
		install    = flag.Bool("install", false, "create the database schema and the first admin, then exit")
		upgrade    = flag.Bool("upgrade", false, "bring the database of an earlier version up to this one, then exit (back it up first)")
		adminEmail = flag.String("admin-email", "", "email of the admin to create with --install")
		newConfig  = flag.Bool("new-config", false, "write a sample config.toml and exit")
		setupStore = flag.Bool("setup-storage", false, "only set up the Garage bucket (storage.provider \"garage\"), as --install and --upgrade do, then exit (needs INVIGIL_STORAGE_SETUP_TOKEN, Garage's admin token)")
		showVer    = flag.Bool("version", false, "print the version and exit")
	)
	flag.Parse()
	lo := log.New(os.Stdout, "", log.LstdFlags)

	if *showVer {
		fmt.Println(version)
		return
	}

	fs, err := initFS()
	if err != nil {
		lo.Fatalf("loading embedded assets: %v", err)
	}

	if *newConfig {
		if err := writeSampleConfig(fs, *cfgPath); err != nil {
			lo.Fatal(err)
		}
		lo.Printf("wrote %s", *cfgPath)
		return
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		lo.Fatalf("config: %v", err)
	}

	var demoUntil time.Time
	if cfg.Demo.Enabled {
		if *install || *upgrade || *setupStore {
			lo.Fatal("demo.enabled is on: a demo site sets itself up when it starts; run it without --install, --upgrade or --setup-storage")
		}
		demoUntil = time.Now().Add(cfg.Demo.ResetEvery)
		if err := startDemo(cfg, fs); err != nil {
			lo.Fatal(err)
		}
		lo.Printf("demo mode: the database was emptied and filled with samples; it starts over at %s", demoUntil.Format(time.RFC3339))
	}

	// Migrations may run longer than the site's statement timeout, so
	// --install and --upgrade get a connection of their own without it.
	if *install || *upgrade {
		mdb, err := store.Connect(cfg.DSN(), 2, 2)
		if err != nil {
			lo.Fatal(err)
		}
		err = prepareDB(mdb, fs, *install, *upgrade, lo)
		mdb.Close()
		if err != nil {
			lo.Fatal(err)
		}
	}

	db, err := store.Connect(cfg.AppDSN(), cfg.DB.MaxOpen, cfg.DB.MaxIdle)
	if err != nil {
		lo.Fatal(err)
	}
	defer db.Close()

	if !*install && !*upgrade {
		if err := prepareDB(db, fs, false, false, lo); err != nil {
			lo.Fatal(err)
		}
	}

	q, err := store.LoadQueries(db, fs)
	if err != nil {
		lo.Fatalf("%v (is the database installed and up to date? run with --install, or --upgrade after a new version)", err)
	}
	hub := realtime.New()
	gateway, err := payments.New(cfg.Payments)
	if err != nil {
		lo.Fatal(err)
	}
	if !gateway.Enabled() {
		lo.Println("payments: no gateway keys configured; paid exams cannot be registered for online")
	}
	typst, err := cfg.TypstPath()
	if err != nil {
		lo.Printf("%v: certificates are issued and mailed as a link, but cannot be shown or attached as PDF until Typst is installed", err)
	} else if typst == "" {
		lo.Println("certificates.typst is empty: certificates are issued and mailed as a link, but cannot be shown or attached as PDF")
	}
	opt := core.Opt{
		RootURL: cfg.App.RootURL, SiteName: cfg.App.SiteName, Notify: hub, Payments: gateway,
		Typst: typst, TypstFonts: cfg.Certificates.Fonts,
		MaxUploads: cfg.Recordings.MaxUploads, MaxPlaybacks: cfg.Recordings.MaxPlaybacks, Log: lo,
		NoRecording: cfg.Demo.Enabled,
	}
	switch st := cfg.Storage; {
	case st.Ready():
		store, err := media.Open(st)
		if err != nil {
			lo.Fatalf("storage: %v", err)
		}
		opt.Media = store
		if d, ok := store.(*media.Disk); ok {
			lo.Printf("storage: recordings are kept in %s on this server", d.Dir())
		}
		if b, ok := store.(*media.Bucket); ok && cfg.Uploads.Provider == config.UploadsStorage {
			opt.Uploads = b.Uploads()
		}
	case st.Enabled():
		// --install saves Garage's keys in the database; they are picked
		// up from there below (web.New).
		if !*install && !*upgrade && !*setupStore {
			lo.Printf("storage: no access key for the %s bucket in the config; using the one saved in the settings, if any", st.Kind())
		}
	default:
		lo.Println("storage: storage.provider is \"none\"; video proctoring and screen recording uploads are off")
	}
	if opt.Uploads == nil {
		files, err := media.NewFS(cfg.Uploads.Path)
		if err != nil {
			lo.Fatal(err)
		}
		opt.Uploads = files
	}
	co := core.New(db, q, opt)

	if *install {
		if err := runInstall(co, cfg, *adminEmail, lo); err != nil {
			lo.Fatal(err)
		}
		if err := setupStorage(co, cfg, false, lo); err != nil {
			lo.Fatalf("storage setup: %v", err)
		}
		return
	}
	if *setupStore {
		if err := setupStorage(co, cfg, true, lo); err != nil {
			lo.Fatalf("storage setup: %v", err)
		}
		return
	}
	if *upgrade {
		// A new version may bring templates the site does not have yet.
		if err := installDefaults(co); err != nil {
			lo.Fatal(err)
		}
		lo.Println("the database is up to date")
		if err := setupStorage(co, cfg, false, lo); err != nil {
			lo.Fatalf("storage setup: %v", err)
		}
		return
	}

	au, err := auth.New(db.DB, co, auth.Opt{Secure: cfg.Session.SecureCookies, TTL: cfg.Session.TTL})
	if err != nil {
		lo.Fatalf("sessions: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if cfg.Demo.Enabled {
		var cancel context.CancelFunc
		ctx, cancel = context.WithDeadline(ctx, demoUntil)
		defer cancel()
	}

	if cfg.OIDC.Enabled {
		o, err := auth.NewOIDC(ctx, cfg.OIDC, cfg.App.RootURL)
		if err != nil {
			lo.Fatalf("oidc: %v", err)
		}
		au.SetOIDC(o)
	}

	// Without SMTP, mail goes to the log; whole only for a site on this
	// computer, as a set-password link in a server's log signs in whoever
	// reads it.
	local := isLoopbackURL(cfg.App.RootURL)
	var sender mailer.Sender = mailer.LogSender{Logger: lo, Bodies: local}
	if cfg.SMTP.Enabled() {
		s, err := mailer.NewSMTP(cfg.SMTP)
		if err != nil {
			lo.Fatalf("smtp: %v", err)
		}
		sender = s
	} else if cfg.Demo.Enabled {
		sender = mailer.DiscardSender{}
	} else if local {
		lo.Println("smtp is not configured: outgoing mail will be written to this log")
	} else {
		lo.Println("smtp is not configured: outgoing mail is NOT sent; only its recipient and subject are logged")
	}
	senderSwitch := mailer.NewSwitch(sender)
	// When Typst is available, a certificate's mail carries the certificate
	// as a PDF.
	go mailer.Run(ctx, co, mailer.Attaching(senderSwitch, co.MailAttachments, lo), co.MailQueued(), 15*time.Second, lo)
	go pruneSessions(ctx, au, co, cfg.Audit.ChangeDays, cfg.Audit.AccessDays, lo)
	go jobs.RunSweeper(ctx, co, 30*time.Second, lo)
	go jobs.RunImports(ctx, co, co.UserImportQueued(), 30*time.Second, lo)
	go jobs.RunRetention(ctx, co, time.Hour, lo)
	go jobs.RunReminders(ctx, co, time.Minute, lo)
	go jobs.RunTrainingNotices(ctx, co, 5*time.Minute, lo)

	aiClient, err := ai.New(cfg.AI)
	if err != nil {
		lo.Fatal(err)
	}
	proxies, err := cfg.ProxyNets()
	if err != nil {
		lo.Fatal(err)
	}
	app, err := web.New(co, au, fs, web.Config{
		RootURL:        cfg.App.RootURL,
		SecureCookies:  cfg.Session.SecureCookies,
		TrustedProxies: proxies,
		AI:             aiClient,
		Hub:            hub,
		Configured: map[string]bool{
			"smtp":     cfg.SMTP.Enabled(),
			"storage":  cfg.Storage.Enabled(),
			"oidc":     cfg.OIDC.Enabled,
			"ai":       aiClient.Enabled(),
			"payments": gateway.Enabled(),
		},
		SMTP:            cfg.SMTP,
		Storage:         cfg.Storage,
		OIDC:            cfg.OIDC,
		Payments:        cfg.Payments,
		UploadsProvider: cfg.Uploads.Provider,
		TransferTimeout: cfg.Recordings.TransferTimeout,
		SMTPSender:      senderSwitch,
		MCP: web.MCPConfig{
			Enabled:       cfg.MCP.Enabled,
			MaxBodySize:   cfg.MCP.MaxBodySize,
			RatePerMinute: cfg.MCP.RatePerMinute,
			Version:       version,
		},
		API: web.APIConfig{
			Enabled:       cfg.API.Enabled,
			MaxBodySize:   cfg.API.MaxBodySize,
			RatePerMinute: cfg.API.RatePerMinute,
			Version:       version,
		},
		Demo: web.DemoConfig{Enabled: cfg.Demo.Enabled, Until: demoUntil},
	}, lo)
	if err != nil {
		lo.Fatalf("templates: %v", err)
	}

	e := app.Echo()
	srv := &http.Server{
		Addr:              cfg.App.Address,
		Handler:           e,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		lo.Printf("invigil %s listening on %s", version, cfg.App.Address)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			lo.Fatalf("server: %v", err)
		}
	}()

	<-ctx.Done()
	lo.Println("shutting down")
	// Event streams never finish on their own; end them so Shutdown can.
	hub.Close()
	sctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := srv.Shutdown(sctx); err != nil {
		lo.Printf("shutdown: %v", err)
	}
	// Reset and sign-up mails are queued after the response.
	app.Wait()

	if cfg.Demo.Enabled && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		// The same program again, in the same process: it starts by
		// emptying the database.
		db.Close()
		exe, err := os.Executable()
		if err == nil {
			err = syscall.Exec(exe, os.Args, os.Environ())
		}
		lo.Fatalf("demo mode: starting over: %v", err)
	}
}

// startDemo empties the demo database and fills it with samples. Like
// --install it uses a connection without the site's statement timeout.
func startDemo(cfg *config.Config, fs stuffbin.FileSystem) error {
	db, err := store.Connect(cfg.DSN(), 4, 4)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := demo.Reset(db, fs); err != nil {
		return fmt.Errorf("demo mode: %w", err)
	}
	q, err := store.LoadQueries(db, fs)
	if err != nil {
		return err
	}
	clock := &demo.Clock{}
	return demo.Seed(core.New(db, q, core.Opt{RootURL: cfg.App.RootURL, SiteName: cfg.App.SiteName, Now: clock.Now}), clock, time.Now())
}

// initFS returns the assets stuffed into the binary, or the same paths from
// the working directory when the binary has not been stuffed.
func initFS() (stuffbin.FileSystem, error) {
	exe, err := os.Executable()
	if err == nil {
		if fs, err := stuffbin.UnStuff(exe); err == nil {
			return fs, nil
		}
	}
	paths := make([]string, 0, len(assets))
	for _, a := range assets {
		if _, err := os.Stat(a); err != nil {
			return nil, fmt.Errorf("%s not found: run from the repository root or use a stuffed binary (make build)", a)
		}
		abs, err := filepath.Abs(a)
		if err != nil {
			return nil, err
		}
		paths = append(paths, abs+":/"+a)
	}
	return stuffbin.NewLocalFS("/", paths...)
}

func writeSampleConfig(fs stuffbin.FileSystem, path string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; not overwriting it", path)
	}
	b, err := fs.Read("/config.sample.toml")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// prepareDB gets the database ready for this version. With install, the
// tables are created; with upgrade, a database of an earlier version is
// migrated; with both, whichever the database needs. With neither, it only
// checks that no migration is waiting, so the site never runs on a database
// that is behind it.
func prepareDB(db *sqlx.DB, fs stuffbin.FileSystem, install, upgrade bool, lo *log.Logger) error {
	if !install && !upgrade {
		todo, err := store.Pending(db, store.Migrations)
		if err != nil {
			return err
		}
		if len(todo) > 0 {
			return fmt.Errorf("the database is from an earlier version (%d migration(s) waiting, first: %s): back it up and run with --upgrade", len(todo), todo[0].Name)
		}
		return nil
	}
	if upgrade {
		ran, err := store.Upgrade(context.Background(), db, fs, store.Migrations, lo.Printf)
		switch {
		case errors.Is(err, store.ErrNotInstalled) && install:
			// Nothing to upgrade: it is installed below.
		case err != nil:
			return err
		default:
			lo.Printf("upgrade: %d migration(s) run", len(ran))
		}
	}
	if install {
		if _, err := store.Install(db, fs, store.Migrations); err != nil {
			return err
		}
		if !upgrade {
			// --install creates what is missing and leaves the rest.
			if todo, err := store.Pending(db, store.Migrations); err != nil {
				return err
			} else if len(todo) > 0 {
				lo.Printf("the database is from an earlier version (%d migration(s) waiting): back it up and run with --upgrade", len(todo))
			}
		}
	}
	return nil
}

// installDefaults adds the default templates that the site does not have.
func installDefaults(co *core.Core) error {
	if err := co.InstallDefaultEmailTemplates(); err != nil {
		return err
	}
	return co.InstallDefaultCertificateTemplate()
}

// runInstall seeds a freshly created schema. It is safe to run again.
func runInstall(co *core.Core, cfg *config.Config, adminEmail string, lo *log.Logger) error {
	if err := installDefaults(co); err != nil {
		return err
	}
	lo.Println("schema, default email templates and certificate template installed")

	if adminEmail == "" {
		lo.Println("no --admin-email given: skipping admin creation")
		return nil
	}
	u, created, err := co.GetOrCreateUser(core.NewUser{Email: adminEmail, FirstName: "Admin", Roles: []string{models.RoleAdmin}})
	if err != nil {
		return err
	}
	if !created {
		if err := co.AddUserRoles(u.ID, models.RoleAdmin); err != nil {
			return err
		}
	}
	// The admin chooses their own password through a one-time link, so no
	// password is ever passed on the command line or stored in a file. Once
	// they have one, a rerun (every upgrade runs --install) prints no link:
	// it would reset the admin's password for whoever reads the log.
	if u.PasswordHash != "" {
		lo.Printf("admin %s is ready and has a password (to reset it, use Forgot password)", u.Email)
		return nil
	}
	token, err := co.CreatePasswordToken(u.ID, core.InviteLinkTTL)
	if err != nil {
		return err
	}
	lo.Printf("admin %s is ready. Set the password here (valid for 7 days, single use):", u.Email)
	fmt.Printf("%s/set-password?token=%s\n", cfg.App.RootURL, token)
	return nil
}

// pruneSessions deletes expired sessions, old Safe Exam Browser launches,
// audit log entries past their retention (changeDays, accessDays) and the
// in-memory cache and rate-limit entries that are over, hourly.
func pruneSessions(ctx context.Context, au *auth.Auth, co *core.Core, changeDays, accessDays int, lo *log.Logger) {
	t := time.NewTicker(time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if err := au.Prune(); err != nil {
				lo.Printf("pruning sessions: %v", err)
			}
			co.PruneMemory()
			if err := co.PruneSEBLaunches(); err != nil {
				lo.Printf("pruning SEB launches: %v", err)
			}
			if n, err := co.PruneAuditLog(changeDays, accessDays); err != nil {
				lo.Printf("pruning the audit log: %v", err)
			} else if n > 0 {
				lo.Printf("pruned %d audit log entries past their retention", n)
			}
		}
	}
}

// isLoopbackURL reports whether the site at root is on this computer only:
// localhost or a loopback address.
func isLoopbackURL(root string) bool {
	u, err := url.Parse(root)
	if err != nil {
		return false
	}
	h := u.Hostname()
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}
