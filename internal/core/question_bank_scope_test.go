package core_test

import (
	"encoding/csv"
	"errors"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The admin page's question bank is the whole site's, and for admins only;
// what it shares with the studio (renaming a category, moving a question,
// its reading time, the CSV import that reads an export) keeps each
// manager to their teams, each partner to its own rows and a token to its
// one team.
func TestQuestionBankScopes(t *testing.T) {
	c := setup(t)
	a := scopeOf(t, c, mkTeam(t, c, "A"))
	b := scopeOf(t, c, mkTeam(t, c, "B"))
	acme := mkPartner(t, c, "Acme")
	globex := mkPartner(t, c, "Globex")
	token := core.TeamScope("A", 0)

	mkCategory(t, c, a, "A bank")
	mkCategory(t, c, a, "A spare")
	mkCategory(t, c, b, "B bank")
	mkCategory(t, c, staff, "Common")
	mkCategory(t, c, acme, "Acme bank")
	mkCategory(t, c, globex, "Globex bank")
	fill(t, c, a, "A bank", 1, 1)
	fill(t, c, b, "B bank", 1, 1)
	fill(t, c, acme, "Acme bank", 1, 1)
	// B shares its questions with A: A reads them, never changes them.
	_, err := c.UpdateTeam("B", core.TeamInput{QuestionsVisibility: models.VisibleSelected, QuestionsTeams: []string{"A"}})
	noErr(t, err)
	a = scopeOf(t, c, mustUser(t, c, a.UserID))
	first := func(sc core.Scope, cat string) string {
		t.Helper()
		qs, err := c.CategoryQuestions(sc, cat)
		noErr(t, err)
		return qs[0].ID
	}
	aQ, bQ, acmeQ := first(staff, "A bank"), first(staff, "B bank"), first(staff, "Acme bank")

	// The admin lists and the export: admins only, whoever else asks.
	for name, sc := range map[string]core.Scope{"manager": a, "partner": acme, "token": token} {
		if _, _, err := c.ListCategories(sc, core.CategoryFilter{}); !isCode(err, 403) {
			t.Errorf("%s lists every category: %v", name, err)
		}
		if _, _, err := c.ListQuestions(sc, core.QuestionFilter{}); !isCode(err, 403) {
			t.Errorf("%s lists every question: %v", name, err)
		}
		if _, err := c.ExportQuestionsCSV(sc, core.QuestionFilter{}); !isCode(err, 403) {
			t.Errorf("%s exports every question: %v", name, err)
		}
	}
	// An admin's lists hold every team's and partner's rows.
	all, total, err := c.ListCategories(staff, core.CategoryFilter{})
	noErr(t, err)
	if total != 6 || len(all) != 6 {
		t.Fatalf("admin sees %d categories", total)
	}

	// Renaming a category: its owner only.
	_, err = c.RenameCategory(a, "B bank", "Taken over")
	wantCode(t, err, 403) // shared with A, but not A's
	_, err = c.RenameCategory(b, "A bank", "Taken over")
	wantCode(t, err, 403) // not shared with B
	_, err = c.RenameCategory(acme, "Globex bank", "Taken over")
	wantCode(t, err, 403)
	_, err = c.RenameCategory(acme, "Common", "Taken over")
	wantCode(t, err, 403)
	_, err = c.RenameCategory(token, "Common", "Taken over")
	wantCode(t, err, 403) // a token keeps to its team, not even no team
	_, err = c.RenameCategory(a, "Common", "Common too")
	noErr(t, err) // no team is every manager's
	_, err = c.RenameCategory(a, "Common too", "Common")
	noErr(t, err)
	_, err = c.RenameCategory(token, "A spare", "A spare 2")
	noErr(t, err)
	_, err = c.RenameCategory(acme, "Acme bank", "Acme bank 2")
	noErr(t, err)

	// The help reading time, the same.
	wantCode(t, c.SetCategoryReadingTime(a, "B bank", 5), 403)
	wantCode(t, c.SetCategoryReadingTime(acme, "Globex bank", 5), 403)
	noErr(t, c.SetCategoryReadingTime(a, "A bank", 5))

	// Moving a question: from a category the caller may change, into one.
	_, err = c.MoveQuestion(a, bQ, "A bank")
	wantCode(t, err, 403) // out of B's, which A only reads
	_, err = c.MoveQuestion(a, aQ, "B bank")
	wantCode(t, err, 403) // into B's
	_, err = c.MoveQuestion(b, aQ, "B bank")
	wantCode(t, err, 403)
	_, err = c.MoveQuestion(acme, acmeQ, "Globex bank")
	wantCode(t, err, 403)
	_, err = c.MoveQuestion(token, aQ, "Common")
	wantCode(t, err, 403) // a token cannot take it out of its team
	moved, err := c.MoveQuestion(a, aQ, "A spare 2")
	noErr(t, err)
	if moved.CategoryID != "A spare 2" {
		t.Fatalf("moved: %s", moved.CategoryID)
	}
	_, err = c.MoveQuestion(acme, acmeQ, "Acme bank 2")
	noErr(t, err)

	// An exported file's category column names where its rows came from;
	// an import puts them into its own category, and only into one the
	// caller may change.
	rows, err := c.ExportQuestionsCSV(staff, core.QuestionFilter{Category: "B bank"})
	noErr(t, err)
	var buf strings.Builder
	noErr(t, csv.NewWriter(&buf).WriteAll(rows))
	file := buf.String()
	_, err = c.ImportQuestionsCSV(a, "B bank", file, "x.csv")
	wantCode(t, err, 403)
	res, err := c.ImportQuestionsCSV(a, "A bank", file, "x.csv")
	noErr(t, err)
	if res.Created != 1 {
		t.Fatalf("import: %+v", res)
	}
	if qs, _ := c.CategoryQuestions(staff, "B bank"); len(qs) != 1 {
		t.Fatalf("B's category gained rows from the import: %d", len(qs))
	}
}

func isCode(err error, code int) bool {
	var ce *core.Error
	return errors.As(err, &ce) && ce.Code == code
}
