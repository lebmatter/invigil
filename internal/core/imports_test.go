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
		if _, err := c.StartUserImport(admin.ID, text, true, ""); core.ErrCode(err) != 400 {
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
	imp, err := c.StartUserImport(admin.ID, text, true, "")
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
	noErr(t, tdb.Get(&kept, `SELECT csv FROM bulk_imports WHERE id = $1`, imp.ID))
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
	quiet, err := c.StartUserImport(admin.ID, "email\nquiet@example.com\n", false, "")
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

	imp, err := c.StartUserImport(admin.ID, "email\none@example.com\ntwo@example.com\nthree@example.com\n", false, "")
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
	_, err = tdb.Exec(`UPDATE bulk_imports SET status = 'Running', processed = 1, existing = 1, updated_at = $2 WHERE id = $1`,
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
	imp, err := c.StartUserImport(admin.ID, "email\n"+strings.Repeat("nope\n", 510), false, "")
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

// An import into a batch makes candidates of the file's rows, whatever roles
// it names, and adds them to the batch and to the schedules that follow it.
func TestBatchImport(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	mkUser(t, c, "old@example.com", models.RoleCandidate)
	e := mkExam(t, c, "Acme Exam", "Acme")
	s := mkSchedule(t, c, "sched", e.ID, 1)
	_, err := c.CreateBatch(acme, "Cohort", "")
	noErr(t, err)
	_, err = tdb.DB.Exec(`UPDATE schedules SET auto_assign_batch_users = TRUE WHERE id = $1`, s.ID)
	noErr(t, err)
	_, err = c.SetScheduleBatches(staff, s.ID, []string{"Cohort"})
	noErr(t, err)
	ctx := context.Background()

	_, err = c.StartBatchImport(acme, "Ghost", "email,first_name\na@example.com,A\n", "")
	wantCode(t, err, 404)
	_, err = c.StartBatchImport(beta, "Cohort", "email,first_name\na@example.com,A\n", "")
	wantCode(t, err, 403)
	_, err = c.StartBatchImport(acme, "Cohort", "first_name\nA\n", "")
	wantCode(t, err, 400)
	_, err = c.GetBatchImport(acme, "Cohort", 0)
	wantCode(t, err, 404)

	// An import of the admin page is not one of the batch.
	admin := mkUser(t, c, "boss@example.com")
	other, err := c.StartUserImport(admin.ID, "email\nplain@example.com\n", false, "")
	noErr(t, err)
	_, err = c.GetBatchImport(acme, "Cohort", other.ID)
	wantCode(t, err, 404)
	_, err = c.RunNextUserImport(ctx, noLog(t))
	noErr(t, err)

	text := "email,first_name,last_name,roles\n" +
		"Ada@Example.com,Ada,Lovelace,admin\n" +
		"old@example.com,Someone,Else,\n" +
		"nofirst@example.com,,Name,\n" +
		"broken,B,,\n"
	imp, err := c.StartBatchImport(acme, "Cohort", text, "")
	noErr(t, err)
	if imp.Status != models.ImportPending || imp.Total != 4 || !imp.SendInvite {
		t.Fatalf("queued import: %+v", imp)
	}
	// The admin page's latest import is still its own.
	if latest, err := c.GetUserImport(0); err != nil || latest.ID != other.ID {
		t.Fatalf("latest admin import: %+v %v", latest, err)
	}
	if got, err := c.GetBatchImport(acme, "Cohort", 0); err != nil || got.ID != imp.ID {
		t.Fatalf("latest batch import: %+v %v", got, err)
	}
	_, err = c.GetBatchImport(beta, "Cohort", imp.ID)
	wantCode(t, err, 403)

	ran, err := c.RunNextUserImport(ctx, noLog(t))
	noErr(t, err)
	imp, err = c.GetBatchImport(acme, "Cohort", imp.ID)
	noErr(t, err)
	if !ran || imp.Status != models.ImportDone || imp.Created != 1 || imp.Existing != 1 || imp.Failed != 2 {
		t.Fatalf("finished import: %+v", imp)
	}
	var failures []models.ImportFailure
	noErr(t, json.Unmarshal(imp.Failures, &failures))
	if len(failures) != 2 || failures[0].Email != "nofirst@example.com" || failures[0].Error != "First name is required" || failures[1].Line != 5 {
		t.Fatalf("failures: %+v", failures)
	}
	if _, err := c.GetUserByEmail("nofirst@example.com"); core.ErrCode(err) != 404 {
		t.Fatal("a row without a first name was created")
	}

	// The file asked for admin; a batch import only makes candidates.
	ada, err := c.GetUserByEmail("ada@example.com")
	noErr(t, err)
	if len(ada.Roles) != 1 || ada.Roles[0] != models.RoleCandidate {
		t.Fatalf("roles of an imported batch user: %v", ada.Roles)
	}
	members, err := c.BatchUsers(acme, "Cohort")
	noErr(t, err)
	if len(members) != 2 {
		t.Fatalf("%d batch members, want 2", len(members))
	}
	// Both were registered for the schedule that follows the batch.
	list, err := c.ScheduleCandidates(acme, s.ID)
	noErr(t, err)
	if len(list) != 2 {
		t.Fatalf("%d registered, want 2", len(list))
	}
	// Only the new account is invited.
	var mails int
	noErr(t, tdb.Get(&mails, `SELECT COUNT(*) FROM email_outbox WHERE subject ILIKE '%password%' OR body ILIKE '%set-password%'`))
	if mails != 1 {
		t.Fatalf("%d invitations queued, want 1", mails)
	}

	// Deleting the batch takes a waiting import with it.
	_, err = c.StartBatchImport(acme, "Cohort", "email,first_name\nlate@example.com,Late\n", "")
	noErr(t, err)
	noErr(t, c.DeleteBatch(acme, "Cohort"))
	if ran, _ := c.RunNextUserImport(ctx, noLog(t)); ran {
		t.Fatal("an import into a deleted batch was run")
	}
}
