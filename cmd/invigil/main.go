// Command invigil runs the Invigil proctored examination server.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/knadh/stuffbin"
	flag "github.com/spf13/pflag"

	"github.com/lebmatter/invigil/internal/ai"
	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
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
		adminEmail = flag.String("admin-email", "", "email of the admin to create with --install")
		newConfig  = flag.Bool("new-config", false, "write a sample config.toml and exit")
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

	db, err := store.Connect(cfg.DSN(), cfg.DB.MaxOpen, cfg.DB.MaxIdle)
	if err != nil {
		lo.Fatal(err)
	}
	defer db.Close()

	if *install {
		if err := store.InstallSchema(db, fs); err != nil {
			lo.Fatal(err)
		}
	}

	q, err := store.LoadQueries(db, fs)
	if err != nil {
		lo.Fatalf("%v (has the schema been installed? run with --install)", err)
	}
	hub := realtime.New()
	gateway, err := payments.New(cfg.Payments)
	if err != nil {
		lo.Fatal(err)
	}
	if !gateway.Enabled() {
		lo.Println("payments: no gateway keys configured; paid exams cannot be registered for online")
	}
	opt := core.Opt{RootURL: cfg.App.RootURL, SiteName: cfg.App.SiteName, Notify: hub, Payments: gateway, PDFCommand: cfg.PDFCommand()}
	if cfg.Storage.Enabled() {
		bucket, err := media.NewS3(cfg.Storage)
		if err != nil {
			lo.Fatal(err)
		}
		opt.Media = bucket
		if cfg.Uploads.Provider == "s3" {
			opt.Uploads = bucket.Uploads()
		}
	} else {
		lo.Println("storage: no bucket configured; video proctoring and screen recording uploads are off")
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
		return
	}

	au, err := auth.New(db.DB, co, auth.Opt{Secure: cfg.Session.SecureCookies, TTL: cfg.Session.TTL})
	if err != nil {
		lo.Fatalf("sessions: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.OIDC.Enabled {
		o, err := auth.NewOIDC(ctx, cfg.OIDC, cfg.App.RootURL)
		if err != nil {
			lo.Fatalf("oidc: %v", err)
		}
		au.SetOIDC(o)
	}

	var sender mailer.Sender = mailer.LogSender{Logger: lo}
	if cfg.SMTP.Enabled() {
		s, err := mailer.NewSMTP(cfg.SMTP)
		if err != nil {
			lo.Fatalf("smtp: %v", err)
		}
		sender = s
	} else {
		lo.Println("smtp is not configured: outgoing mail will be written to this log")
	}
	senderSwitch := mailer.NewSwitch(sender)
	// With certificates.pdf_command set, a certificate's mail carries the
	// certificate as a PDF.
	go mailer.Run(ctx, co, mailer.Attaching(senderSwitch, co.MailAttachments, lo), co.MailQueued(), 15*time.Second, lo)
	go pruneSessions(ctx, au, lo)
	go jobs.RunSweeper(ctx, co, 30*time.Second, lo)
	go jobs.RunImports(ctx, co, co.UserImportQueued(), 30*time.Second, lo)

	aiClient, err := ai.New(cfg.AI)
	if err != nil {
		lo.Fatal(err)
	}
	proxies, err := cfg.ProxyNets()
	if err != nil {
		lo.Fatal(err)
	}
	app, err := web.New(co, au, fs, web.Config{
		SiteName:       cfg.App.SiteName,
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
		SMTPSender:      senderSwitch,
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

// runInstall seeds a freshly created schema. It is safe to run again.
func runInstall(co *core.Core, cfg *config.Config, adminEmail string, lo *log.Logger) error {
	if err := co.InstallDefaultEmailTemplates(); err != nil {
		return err
	}
	if err := co.InstallDefaultCertificateTemplate(); err != nil {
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
	// password is ever passed on the command line or stored in a file.
	token, err := co.CreatePasswordToken(u.ID, core.InviteLinkTTL)
	if err != nil {
		return err
	}
	lo.Printf("admin %s is ready. Set the password here (valid for 7 days, single use):", u.Email)
	fmt.Printf("%s/set-password?token=%s\n", cfg.App.RootURL, token)
	return nil
}

func pruneSessions(ctx context.Context, au *auth.Auth, lo *log.Logger) {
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
		}
	}
}
