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
	_, err = c.ArchiveQuestions(a, mixed, true)
	wantCode(t, err, 403)
	_, err = c.DeleteQuestions(a, mixed)
	wantCode(t, err, 403)
	_, err = c.QuestionsImpact(a, mixed)
	wantCode(t, err, 403)
	_, err = c.ArchiveQuestions(b, aIDs, true)
	wantCode(t, err, 403)
	_, err = c.DeleteQuestions(acme, append(acmeIDs, aIDs[0]))
	wantCode(t, err, 403)
	_, err = c.ArchiveQuestions(core.TeamScope("B", 0), aIDs[:1], true)
	wantCode(t, err, 403)
	if n := archivedCount(); n != 0 {
		t.Fatalf("a refused batch archived %d", n)
	}
	if got := ids("B bank"); len(got) != 1 {
		t.Fatalf("a refused batch deleted B's question")
	}
	_, err = c.ArchiveQuestions(a, nil, true)
	wantCode(t, err, 400)
	_, err = c.DeleteQuestions(staff, []string{"no-such-question"})
	wantCode(t, err, 404)

	// What a delete takes: the exams that have them.
	im, err := c.QuestionsImpact(a, aIDs)
	noErr(t, err)
	if im.Questions != 3 || im.Exams != 1 || im.Archived != 0 {
		t.Fatalf("impact: %+v", im)
	}

	// Archive two (one named twice), then bring one back.
	n, err := c.ArchiveQuestions(a, []string{aIDs[0], aIDs[1], aIDs[0]}, true)
	noErr(t, err)
	if n != 2 || archivedCount() != 2 {
		t.Fatalf("archived %d, listed %d", n, archivedCount())
	}
	if im, _ := c.QuestionsImpact(a, aIDs); im.Archived != 2 {
		t.Fatalf("impact after archiving: %+v", im)
	}
	_, err = c.ArchiveQuestions(a, aIDs[:1], false)
	noErr(t, err)
	if archivedCount() != 1 {
		t.Fatalf("after unarchiving: %d", archivedCount())
	}

	// Delete them all: gone, and out of the exam's set.
	n, err = c.DeleteQuestions(a, aIDs)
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
	_, err = c.DeleteQuestions(acme, acmeIDs)
	noErr(t, err)

	many := make([]string, core.MaxBulkQuestions+1)
	_, err = c.DeleteQuestions(staff, many)
	wantCode(t, err, 400)
}
