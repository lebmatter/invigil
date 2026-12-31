package core_test

import (
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// Questions archive, come back and are deleted many at a time; one out of
// the caller's reach refuses the whole batch, and nothing changes.
func TestBulkQuestions(t *testing.T) {
	c := setup(t)
	a := scopeOf(t, c, mkTeam(t, c, "A"))
	b := scopeOf(t, c, mkTeam(t, c, "B"))
	acme := mkPartner(t, c, "Acme")
	mkCategory(t, c, a, "A bank")
	mkCategory(t, c, b, "B bank")
	mkCategory(t, c, acme, "Acme bank")
	fill(t, c, a, "A bank", 3, 1)
	fill(t, c, b, "B bank", 1, 1)
	fill(t, c, acme, "Acme bank", 1, 1)
	// B shares its questions with A: A reads them, never changes them.
	_, err := c.UpdateTeam("B", core.TeamInput{QuestionsVisibility: models.VisibleSelected, QuestionsTeams: []string{"A"}})
	noErr(t, err)
	a = scopeOf(t, c, mustUser(t, c, a.UserID))
	ids := func(cat string) []string {
		t.Helper()
		qs, err := c.CategoryQuestions(staff, cat)
		noErr(t, err)
		out := []string{}
		for _, q := range qs {
			out = append(out, q.ID)
		}
		return out
	}
	aIDs, bIDs, acmeIDs := ids("A bank"), ids("B bank"), ids("Acme bank")
	_, err = c.SaveExam(a, "", examIn("Uses A", core.CategorySettingInput{QuestionCategory: "A bank", NoOfQuestions: 3, MarkPerQuestion: 1}))
	noErr(t, err)
	archivedCount := func() int {
		t.Helper()
		_, n, err := c.ListQuestions(staff, core.QuestionFilter{Archived: core.OnlyArchived})
		noErr(t, err)
		return n
	}

	// Out of reach: a team's that is only shared, another team's, another
	// partner's. The batch is refused whole.
	mixed := append(append([]string{}, aIDs...), bIDs[0])
	_, err = c.BulkArchive(a, core.KindQuestion, mixed, true)
	wantCode(t, err, 403)
	_, err = c.BulkDelete(a, core.KindQuestion, mixed)
	wantCode(t, err, 403)
	_, err = c.BulkDeleteImpact(a, core.KindQuestion, mixed)
	wantCode(t, err, 403)
	_, err = c.BulkArchive(b, core.KindQuestion, aIDs, true)
	wantCode(t, err, 403)
	_, err = c.BulkDelete(acme, core.KindQuestion, append(acmeIDs, aIDs[0]))
	wantCode(t, err, 403)
	_, err = c.BulkArchive(core.TeamScope("B", 0), core.KindQuestion, aIDs[:1], true)
	wantCode(t, err, 403)
	if n := archivedCount(); n != 0 {
		t.Fatalf("a refused batch archived %d", n)
	}
	if got := ids("B bank"); len(got) != 1 {
		t.Fatalf("a refused batch deleted B's question")
	}
	_, err = c.BulkArchive(a, core.KindQuestion, nil, true)
	wantCode(t, err, 400)
	_, err = c.BulkDelete(staff, core.KindQuestion, []string{"no-such-question"})
	wantCode(t, err, 404)

	// What a delete takes: the exams that have them.
	im, err := c.BulkDeleteImpact(a, core.KindQuestion, aIDs)
	noErr(t, err)
	if im.Count != 3 || im.Questions != 3 || im.Exams != 1 || im.Archived != 0 {
		t.Fatalf("impact: %+v", im)
	}

	// Archive two (one named twice), then bring one back.
	n, err := c.BulkArchive(a, core.KindQuestion, []string{aIDs[0], aIDs[1], aIDs[0]}, true)
	noErr(t, err)
	if n != 2 || archivedCount() != 2 {
		t.Fatalf("archived %d, listed %d", n, archivedCount())
	}
	if im, _ := c.BulkDeleteImpact(a, core.KindQuestion, aIDs); im.Archived != 2 {
		t.Fatalf("impact after archiving: %+v", im)
	}
	_, err = c.BulkArchive(a, core.KindQuestion, aIDs[:1], false)
	noErr(t, err)
	if archivedCount() != 1 {
		t.Fatalf("after unarchiving: %d", archivedCount())
	}

	// Delete them all: gone, and out of the exam's set.
	n, err = c.BulkDelete(a, core.KindQuestion, aIDs)
	noErr(t, err)
	if n != 3 || len(ids("A bank")) != 0 {
		t.Fatalf("deleted %d, left %v", n, ids("A bank"))
	}
	var left int
	noErr(t, tdb.Get(&left, `SELECT COUNT(*) FROM exam_questions`))
	if left != 0 {
		t.Fatalf("exam question links left: %d", left)
	}
	// Each delete is in the audit log.
	var logged int
	noErr(t, tdb.Get(&logged, `SELECT COUNT(*) FROM audit_log WHERE action = 'delete_question'`))
	if logged != 3 {
		t.Fatalf("audit rows: %d", logged)
	}
	// A partner deletes its own.
	_, err = c.BulkDelete(acme, core.KindQuestion, acmeIDs)
	noErr(t, err)

	many := make([]string, core.MaxBulk+1)
	_, err = c.BulkDelete(staff, core.KindQuestion, many)
	wantCode(t, err, 400)
}

// Categories archive, come back and are deleted many at a time, with their
// questions; one out of the caller's reach refuses the whole batch.
func TestBulkCategories(t *testing.T) {
	c := setup(t)
	a := scopeOf(t, c, mkTeam(t, c, "A"))
	b := scopeOf(t, c, mkTeam(t, c, "B"))
	acme := mkPartner(t, c, "Acme")
	for _, n := range []string{"A one", "A two"} {
		mkCategory(t, c, a, n)
		fill(t, c, a, n, 2, 1)
	}
	mkCategory(t, c, b, "B one")
	mkCategory(t, c, acme, "Acme one")
	mkCategory(t, c, staff, "Common")
	_, err := c.UpdateTeam("B", core.TeamInput{QuestionsVisibility: models.VisibleAll})
	noErr(t, err)
	a = scopeOf(t, c, mustUser(t, c, a.UserID))
	_, err = c.SaveExam(a, "", examIn("Uses A one", core.CategorySettingInput{QuestionCategory: "A one", NoOfQuestions: 2, MarkPerQuestion: 1}))
	noErr(t, err)
	archived := func() int {
		t.Helper()
		_, n, err := c.ListCategories(staff, core.CategoryFilter{Archived: core.OnlyArchived})
		noErr(t, err)
		return n
	}

	// Out of reach: B's (only shared with A), A's for B, no team's for a
	// partner, a token's other team. Refused whole; nothing changes.
	for name, try := range map[string]struct {
		sc  core.Scope
		ids []string
	}{
		"shared":       {a, []string{"A one", "B one"}},
		"other team":   {b, []string{"A one"}},
		"other tenant": {acme, []string{"Acme one", "Common"}},
		"token":        {core.TeamScope("B", 0), []string{"A two"}},
	} {
		if _, err := c.BulkArchive(try.sc, core.KindCategory, try.ids, true); !isCode(err, 403) {
			t.Errorf("%s: archive: %v", name, err)
		}
		if _, err := c.BulkDelete(try.sc, core.KindCategory, try.ids); !isCode(err, 403) {
			t.Errorf("%s: delete: %v", name, err)
		}
	}
	if archived() != 0 {
		t.Fatal("a refused batch archived")
	}
	_, err = c.BulkArchive(staff, "exam", []string{"x"}, true)
	wantCode(t, err, 400)

	im, err := c.BulkDeleteImpact(a, core.KindCategory, []string{"A one", "A two", "Common"})
	noErr(t, err)
	if im.Count != 3 || im.Questions != 4 || im.Exams != 1 || im.Archived != 0 {
		t.Fatalf("impact: %+v", im)
	}

	// Archived with their questions, then back.
	n, err := c.BulkArchive(a, core.KindCategory, []string{"A one", "A two"}, true)
	noErr(t, err)
	if n != 2 || archived() != 2 {
		t.Fatalf("archived %d, listed %d", n, archived())
	}
	_, q, err := c.ListQuestions(staff, core.QuestionFilter{Archived: core.OnlyArchived})
	noErr(t, err)
	if q != 4 {
		t.Fatalf("questions archived with them: %d", q)
	}
	_, err = c.BulkArchive(a, core.KindCategory, []string{"A one", "A two"}, false)
	noErr(t, err)
	if archived() != 0 {
		t.Fatal("not back")
	}

	// Deleted with their questions, and out of the exam's table.
	n, err = c.BulkDelete(a, core.KindCategory, []string{"A one", "A two", "Common"})
	noErr(t, err)
	if n != 3 {
		t.Fatalf("deleted %d", n)
	}
	var qs, settings, logged int
	noErr(t, tdb.Get(&qs, `SELECT COUNT(*) FROM questions`))
	noErr(t, tdb.Get(&settings, `SELECT COUNT(*) FROM exam_category_settings`))
	noErr(t, tdb.Get(&logged, `SELECT COUNT(*) FROM audit_log WHERE action = 'delete_category'`))
	if qs != 0 || settings != 0 || logged != 3 {
		t.Fatalf("left: %d questions, %d exam rows; %d audit rows", qs, settings, logged)
	}
}
