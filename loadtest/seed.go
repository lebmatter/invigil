package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"

	"github.com/knadh/stuffbin"

	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/models"
)

// localHost reports whether the database host is this machine.
func localHost(host string) bool {
	if host == "localhost" || host == "" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func seed(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ExitOnError)
	cfgPath := fs.String("config", "config.toml", "Invigil config file naming the database to seed")
	n := fs.Int("candidates", 50, "candidates to create and register")
	questions := fs.Int("questions", 20, "questions in the exam")
	duration := fs.Int("duration", 30, "exam duration in minutes")
	out := fs.String("out", "loadtest/candidates.csv", "where to write the candidate list for 'run'")
	remote := fs.Bool("allow-remote-db", false, "seed a database that is not on this machine (never production)")
	fs.Parse(args)

	pw, err := password()
	if err != nil {
		return err
	}
	if *n < 1 || *n > 20000 || *questions < 1 || *questions > 200 || *duration < 1 {
		return fmt.Errorf("candidates must be 1-20000, questions 1-200, duration at least 1")
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	if !localHost(cfg.DB.Host) && !*remote {
		return fmt.Errorf("database host %q is not this machine; pass --allow-remote-db if it is a disposable test database", cfg.DB.Host)
	}

	db, err := store.Connect(cfg.DSN(), 4, 2)
	if err != nil {
		return err
	}
	defer db.Close()
	abs, err := filepath.Abs("queries.sql")
	if err != nil {
		return err
	}
	if _, err := os.Stat(abs); err != nil {
		return fmt.Errorf("queries.sql not found: run from the repository root")
	}
	assets, err := stuffbin.NewLocalFS("/", abs+":/queries.sql")
	if err != nil {
		return err
	}
	q, err := store.LoadQueries(db, assets)
	if err != nil {
		return fmt.Errorf("%w (has the schema been installed? run invigil --install)", err)
	}
	c := core.New(db, q, core.Opt{RootURL: cfg.App.RootURL, SiteName: cfg.App.SiteName})
	staff := core.Scope{All: true}

	// Everything made by one seeding carries the same tag, so runs do not
	// collide and are easy to find and remove.
	tag := time.Now().UTC().Format("20060102-150405")
	title := "Load Test " + tag
	sp := func(s string) *string { return &s }
	fi := func(i int) *core.FlexInt { v := core.FlexInt(i); return &v }
	fb := func(b bool) *core.FlexBool { v := core.FlexBool(b); return &v }

	cat, err := c.CreateCategory(staff, title, nil)
	if err != nil {
		return fmt.Errorf("category: %w", err)
	}
	for i := 1; i <= *questions; i++ {
		_, err := c.CreateQuestion(staff, core.QuestionInput{
			Question: sp(fmt.Sprintf("<p>Load test question %d: which option is first?</p>", i)),
			Category: cat.ID, Type: models.TypeChoices, Mark: fi(1),
			Options: []core.QuestionOption{{Text: "The first", IsCorrect: true}, {Text: "The second"}, {Text: "The third"}, {Text: "The fourth"}},
		})
		if err != nil {
			return fmt.Errorf("question %d: %w", i, err)
		}
	}
	rows := []core.CategorySettingInput{{QuestionCategory: cat.ID, NoOfQuestions: core.FlexInt(*questions), MarkPerQuestion: 1}}
	exam, err := c.SaveExam(staff, "", core.ExamInput{
		Title: sp(title), Description: sp("<p>Generated for load testing.</p>"), Duration: fi(*duration),
		SelectQuestions: &rows, EnableVideoProctoring: fb(false), EnableScreenRecording: fb(false),
	})
	if err != nil {
		return fmt.Errorf("exam: %w", err)
	}
	start := time.Now().Add(-time.Minute).Local().Format("2006-01-02 15:04:05")
	sched, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: title, Exam: exam.ID, StartDateTime: sp(start),
		ScheduleType: sp(models.ScheduleFlexible), ScheduleExpireInDays: fi(7)})
	if err != nil {
		return fmt.Errorf("schedule: %w", err)
	}

	// .invalid never resolves: no mail can reach a real mailbox.
	emails := make([]string, *n)
	for i := range emails {
		emails[i] = fmt.Sprintf("candidate%d-%s@loadtest.invalid", i+1, tag)
		u, err := c.CreateUser(core.NewUser{Email: emails[i], FirstName: "Load", LastName: fmt.Sprintf("Test %d", i+1),
			Roles: []string{models.RoleCandidate}})
		if err != nil {
			return fmt.Errorf("user %s: %w", emails[i], err)
		}
		if err := c.SetPassword(u.ID, pw); err != nil {
			return fmt.Errorf("password for %s: %w", emails[i], err)
		}
		if (i+1)%100 == 0 {
			fmt.Printf("  %d users\n", i+1)
		}
	}
	for at := 0; at < len(emails); at += 500 {
		if _, err := c.AddCandidates(staff, sched.ID, emails[at:min(at+500, len(emails))], ""); err != nil {
			return fmt.Errorf("registering: %w", err)
		}
	}
	cands, err := c.ScheduleCandidates(staff, sched.ID)
	if err != nil {
		return err
	}

	f, err := os.OpenFile(*out, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	w.Write([]string{"email", "submission"})
	for _, cd := range cands {
		w.Write([]string{cd.Candidate, cd.ID})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		return err
	}
	fmt.Printf("seeded exam %q, schedule %q, %d candidates\nwrote %s\n", exam.ID, sched.ID, len(cands), *out)
	return nil
}
