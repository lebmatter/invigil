package core_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func noLog(t *testing.T) func(string, ...any) {
	return func(format string, args ...any) { t.Errorf("unexpected log: "+format, args...) }
}

func TestUserImport(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	admin := mkUser(t, c, "boss@example.com")
	mkUser(t, c, "old@example.com")
	ctx := context.Background()

	for name, text := range map[string]string{
		"empty":     "",
		"no rows":   "email,first_name\n",
		"no email":  "name,first_name\nA,B\n",
		"bad quote": "email\n\"open@example.com\n",
		"too many":  "email\n" + strings.Repeat("x@example.com\n", core.MaxImportUsers+1),
	} {
		if _, err := c.StartUserImport(admin.ID, text, true); core.ErrCode(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := c.GetUserImport(0); core.ErrCode(err) != 404 {
		t.Fatalf("a refused file left an import behind: %v", err)
	}
	if ran, err := c.RunNextUserImport(ctx, noLog(t)); ran || err != nil {
		t.Fatalf("ran with nothing queued: %v %v", ran, err)
	}

	text := "\ufeffEmail, First_Name ,last_name,roles\n" +
		"Asha@Example.com,Asha,Rao,proctor evaluator\n" +
		"plain@example.com\n" +
		"\n" +
		"old@example.com,Someone,Else,admin\n" +
		"not-an-address,X,Y,\n" +
		"wiz@example.com,W,Z,wizard\n"
	imp, err := c.StartUserImport(admin.ID, text, true)
	noErr(t, err)
	if imp.Status != models.ImportPending || imp.Total != 5 || imp.Processed != 0 || !imp.SendInvite {
		t.Fatalf("queued import: %+v", imp)
	}
	select {
	case <-c.UserImportQueued():
	default:
		t.Fatal("queueing an import did not wake the worker")
	}
	// Nothing happens until the worker runs it.
	if _, err := c.GetUserByEmail("asha@example.com"); core.ErrCode(err) != 404 {
		t.Fatal("a user was created before the import ran")
	}

	ran, err := c.RunNextUserImport(ctx, noLog(t))
	noErr(t, err)
	if !ran {
		t.Fatal("the queued import was not run")
	}
	imp, err = c.GetUserImport(imp.ID)
	noErr(t, err)
	if imp.Status != models.ImportDone || imp.Processed != 5 || imp.Created != 2 || imp.Existing != 1 || imp.Failed != 2 || imp.FinishedAt == nil {
		t.Fatalf("finished import: %+v", imp)
	}
	var failures []models.ImportFailure
	noErr(t, json.Unmarshal(imp.Failures, &failures))
	if len(failures) != 2 || failures[0].Line != 6 || failures[0].Email != "not-an-address" || failures[0].Error == "" ||
		failures[1].Line != 7 || !strings.Contains(failures[1].Error, "wizard") {
		t.Fatalf("failures: %+v", failures)
	}

	u, err := c.GetUserByEmail("asha@example.com")
	noErr(t, err)
	if u.FullName != "Asha Rao" || len(u.Roles) != 2 {
		t.Fatalf("imported user: %+v", u)
	}
	if p, _ := c.GetUserByEmail("plain@example.com"); p == nil || len(p.Roles) != 1 || p.Roles[0] != models.RoleCandidate {
		t.Fatalf("a user without roles is not a candidate: %+v", p)
	}
	// An existing account keeps its roles.
	if o, _ := c.GetUserByEmail("old@example.com"); o.HasRole(models.RoleAdmin) {
		t.Fatal("import changed an existing user's roles")
	}
	// The uploaded file is not kept once the import is over.
	var kept string
	noErr(t, tdb.Get(&kept, `SELECT csv FROM user_imports WHERE id = $1`, imp.ID))
	if kept != "" {
		t.Fatal("the uploaded file was kept after the import")
	}
	// Each new user is invited.
	var mails []models.OutboxMail
	_, _, err = c.ProcessOutbox(50, func(m models.OutboxMail) error { mails = append(mails, m); return nil })
	noErr(t, err)
	if len(mails) != 2 {
		t.Fatalf("invites sent: %d", len(mails))
	}

	// With invites off nobody is mailed. The latest import is the default.
	quiet, err := c.StartUserImport(admin.ID, "email\nquiet@example.com\n", false)
	noErr(t, err)
	latest, err := c.GetUserImport(0)
	noErr(t, err)
	if latest.ID != quiet.ID {
		t.Fatalf("latest import is %d, want %d", latest.ID, quiet.ID)
	}
	ran, err = c.RunNextUserImport(ctx, noLog(t))
	noErr(t, err)
	if !ran {
		t.Fatal("second import not run")
	}
	if n, _, _ := c.ProcessOutbox(50, func(models.OutboxMail) error { return nil }); n != 0 {
		t.Fatalf("invite sent with invites off: %d", n)
	}
	if _, err := c.GetUserByEmail("quiet@example.com"); err != nil {
		t.Fatalf("quiet user: %v", err)
	}
	if ran, _ := c.RunNextUserImport(ctx, noLog(t)); ran {
		t.Fatal("a finished import was run again")
	}
	_, err = c.GetUserImport(99999)
	wantCode(t, err, 404)
}

// An import that is interrupted is carried on from where it stopped, by
// whichever worker finds it.
func TestUserImportResumes(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "boss@example.com")

	imp, err := c.StartUserImport(admin.ID, "email\none@example.com\ntwo@example.com\nthree@example.com\n", false)
	noErr(t, err)

	// The server is shutting down: the import is handed back untouched.
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	ran, err := c.RunNextUserImport(stopped, noLog(t))
	noErr(t, err)
	got, _ := c.GetUserImport(imp.ID)
	if !ran || got.Status != models.ImportPending || got.Processed != 0 {
		t.Fatalf("after a cancelled run: ran=%v %+v", ran, got)
	}

	// A worker took it, did the first row and died.
	_, err = tdb.Exec(`UPDATE user_imports SET status = 'Running', processed = 1, existing = 1, updated_at = $2 WHERE id = $1`,
		imp.ID, clock.Now())
	noErr(t, err)
	// While it may still be alive, nobody else takes the import.
	clock.Advance(time.Minute)
	if ran, _ := c.RunNextUserImport(context.Background(), noLog(t)); ran {
		t.Fatal("an import that is being run was taken by a second worker")
	}
	clock.Advance(2 * time.Minute)
	ran, err = c.RunNextUserImport(context.Background(), noLog(t))
	noErr(t, err)
	got, _ = c.GetUserImport(imp.ID)
	if !ran || got.Status != models.ImportDone || got.Processed != 3 || got.Created != 2 || got.Existing != 1 {
		t.Fatalf("after resuming: ran=%v %+v", ran, got)
	}
	// The row that was already done was not done again.
	if _, err := c.GetUserByEmail("one@example.com"); core.ErrCode(err) != 404 {
		t.Fatal("the resumed import started from the top")
	}
	for _, email := range []string{"two@example.com", "three@example.com"} {
		if _, err := c.GetUserByEmail(email); err != nil {
			t.Fatalf("%s: %v", email, err)
		}
	}
}

// Only the first failures are kept; all of them are counted.
func TestUserImportFailureCap(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "boss@example.com")
	imp, err := c.StartUserImport(admin.ID, "email\n"+strings.Repeat("nope\n", 510), false)
	noErr(t, err)
	_, err = c.RunNextUserImport(context.Background(), noLog(t))
	noErr(t, err)
	got, _ := c.GetUserImport(imp.ID)
	var failures []models.ImportFailure
	noErr(t, json.Unmarshal(got.Failures, &failures))
	if got.Failed != 510 || len(failures) != 500 {
		t.Fatalf("failed=%d kept=%d", got.Failed, len(failures))
	}
}
