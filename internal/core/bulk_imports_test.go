package core_test

import (
	"context"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Every kind of import lands in the history, with its file name and what it
// went into; question and exam files are recorded whether they were saved
// or not.
func TestImportHistory(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	admin := scopeOf(t, c, mkUser(t, c, "boss@example.com", models.RoleAdmin))
	mgr := scopeOf(t, c, mkUser(t, c, "mgr@example.com", models.RoleManager))
	other := scopeOf(t, c, mkUser(t, c, "other@example.com", models.RoleManager))
	acme := mkPartner(t, c, "Acme")

	_, err := c.StartUserImport(admin.UserID, "email\nnew@example.com\n", false, `C:\Users\me\people.csv`)
	noErr(t, err)
	_, err = c.RunNextUserImport(context.Background(), noLog(t))
	noErr(t, err)

	_, err = c.CreateBatch(acme, "Cohort", "")
	noErr(t, err)
	_, err = c.StartBatchImport(acme, "Cohort", "email,first_name\nb@example.com,B\n", "cohort.csv")
	noErr(t, err)

	mkCategory(t, c, mgr, "Mine")
	_, err = c.ImportQuestionsCSV(mgr, "Mine", "question,option_1,option_2,correct\nQ,a,b,1\n", "good.csv")
	noErr(t, err)
	_, err = c.ImportQuestionsCSV(mgr, "Mine", "question,option_1,option_2,correct\nQ,a,b,\n", "bad.csv")
	noErr(t, err)
	_, err = c.ImportQuestionsCSV(mgr, "Mine", "nothing\nhere\n", "worse.csv")
	wantCode(t, err, 400)
	// Refused before anything is read: not recorded.
	_, err = c.ImportQuestionsCSV(acme, "Mine", "question\nQ\n", "theirs.csv")
	wantCode(t, err, 403)

	e, err := c.ImportExam(mgr, []byte(readTemplate(t, "exam.json")), "exam.json")
	noErr(t, err)
	_, err = c.ImportExam(mgr, []byte("not json"), "broken.json")
	wantCode(t, err, 400)
	_, err = c.ImportExam(acme, []byte(readTemplate(t, "exam.json")), "partner.json")
	wantCode(t, err, 403)

	all, err := c.ListImports(admin, core.ImportHistoryFilter{})
	noErr(t, err)
	if len(all) != 7 {
		t.Fatalf("admin sees %d imports: %+v", len(all), all)
	}
	type row struct {
		kind, status, target, file string
		total, created, failed     int
	}
	got := []row{}
	for _, r := range all {
		got = append(got, row{r.Kind, r.Status, r.Target, r.Filename, r.Total, r.Created, r.Failed})
	}
	want := []row{
		{"exam", "Failed", "", "broken.json", 0, 0, 0},
		{"exam", "Done", e.ID, "exam.json", 2, 2, 0},
		{"questions", "Failed", "Mine", "worse.csv", 0, 0, 0},
		{"questions", "Failed", "Mine", "bad.csv", 1, 0, 1},
		{"questions", "Done", "Mine", "good.csv", 1, 1, 0},
		{"batch_users", "Pending", "Cohort", "cohort.csv", 1, 0, 0},
		{"users", "Done", "", "people.csv", 1, 1, 0},
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d: got %+v, want %+v", i, got[i], want[i])
		}
	}
	if all[0].Error != "The file is not a valid exam export" || all[2].Error == "" {
		t.Errorf("errors: %q %q", all[0].Error, all[2].Error)
	}
	if all[1].CreatedByEmail != "mgr@example.com" || all[6].CreatedByEmail != "boss@example.com" {
		t.Errorf("who: %q %q", all[1].CreatedByEmail, all[6].CreatedByEmail)
	}

	// Anyone else sees what they ran, and only that.
	mine, err := c.ListImports(mgr, core.ImportHistoryFilter{})
	noErr(t, err)
	if len(mine) != 5 {
		t.Fatalf("manager sees %d", len(mine))
	}
	if theirs, _ := c.ListImports(other, core.ImportHistoryFilter{}); len(theirs) != 0 {
		t.Fatalf("other manager sees %d", len(theirs))
	}
	if p, _ := c.ListImports(acme, core.ImportHistoryFilter{}); len(p) != 1 || p[0].Kind != "batch_users" {
		t.Fatalf("partner sees %+v", p)
	}

	// The details carry the failures; others cannot read them.
	bad, err := c.GetImport(mgr, all[3].ID)
	noErr(t, err)
	if string(bad.Failures) == "[]" || bad.Failed != 1 {
		t.Errorf("failures: %s", bad.Failures)
	}
	_, err = c.GetImport(other, all[3].ID)
	wantCode(t, err, 404)
	_, err = c.GetImport(admin, all[3].ID)
	noErr(t, err)
	_, err = c.GetImport(admin, 999)
	wantCode(t, err, 404)

	// By kind, and a page at a time.
	qs, err := c.ListImports(admin, core.ImportHistoryFilter{Kind: "questions"})
	noErr(t, err)
	if len(qs) != 3 {
		t.Fatalf("questions: %d", len(qs))
	}
	page, err := c.ListImports(admin, core.ImportHistoryFilter{Limit: 2})
	noErr(t, err)
	next, err := c.ListImports(admin, core.ImportHistoryFilter{Limit: 2, Before: page[1].ID})
	noErr(t, err)
	if len(page) != 2 || len(next) != 2 || next[0].ID != all[2].ID {
		t.Fatalf("paging: %+v %+v", page, next)
	}
	_, err = c.ListImports(admin, core.ImportHistoryFilter{Kind: "spells"})
	wantCode(t, err, 400)
}
