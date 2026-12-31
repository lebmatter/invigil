package core_test

import (
	"encoding/csv"
	"strconv"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// A category is renamed with its questions and the exams that draw from it;
// a name already taken changes nothing.
func TestRenameCategory(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Old name")
	mkCategory(t, c, staff, "Taken")
	fill(t, c, staff, "Old name", 2, 1)
	e, err := c.SaveExam(staff, "", examIn("Uses it", core.CategorySettingInput{QuestionCategory: "Old name", NoOfQuestions: 2, MarkPerQuestion: 1}))
	noErr(t, err)

	cat, err := c.RenameCategory(staff, "Old name", "  New name ")
	noErr(t, err)
	if cat.ID != "New name" || cat.QuestionCount != 2 {
		t.Fatalf("renamed: %+v", cat)
	}
	_, err = c.ViewCategory(staff, "Old name")
	wantCode(t, err, 404)
	qs, err := c.CategoryQuestions(staff, "New name")
	noErr(t, err)
	if len(qs) != 2 {
		t.Fatalf("questions followed: %d", len(qs))
	}
	got, err := c.GetExam(staff, e.ID)
	noErr(t, err)
	if len(got.SelectQuestions) != 1 || got.SelectQuestions[0].QuestionCategory != "New name" {
		t.Fatalf("exam follows: %+v", got.SelectQuestions)
	}

	// The same name is no change; a taken one, an empty one or a missing
	// category is refused.
	_, err = c.RenameCategory(staff, "New name", "New name")
	noErr(t, err)
	_, err = c.RenameCategory(staff, "New name", "Taken")
	wantCode(t, err, 409)
	_, err = c.RenameCategory(staff, "New name", "  ")
	wantCode(t, err, 400)
	_, err = c.RenameCategory(staff, "Nope", "Other")
	wantCode(t, err, 404)
	// Only who may change the category renames it.
	acme := mkPartner(t, c, "Acme")
	_, err = c.RenameCategory(acme, "New name", "Mine")
	wantCode(t, err, 403)
}

// A question moves to another category its author may change; an update
// alone never moves it.
func TestMoveQuestion(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "From")
	mkCategory(t, c, staff, "To")
	q, err := c.CreateQuestion(staff, choiceQ("From", "Moving question", 1))
	noErr(t, err)

	moved, err := c.MoveQuestion(staff, q.ID, " To ")
	noErr(t, err)
	if moved.CategoryID != "To" || moved.Question != "Moving question" {
		t.Fatalf("moved: %+v", moved)
	}
	same, err := c.MoveQuestion(staff, q.ID, "To")
	noErr(t, err)
	if same.CategoryID != "To" {
		t.Fatalf("to where it is: %+v", same)
	}
	_, err = c.MoveQuestion(staff, q.ID, "Nowhere")
	wantCode(t, err, 404)
	_, err = c.MoveQuestion(staff, q.ID, "")
	wantCode(t, err, 400)
	_, err = c.MoveQuestion(staff, "no-such-question", "From")
	wantCode(t, err, 404)
	acme := mkPartner(t, c, "Acme")
	_, err = c.MoveQuestion(acme, q.ID, "From")
	wantCode(t, err, 403)
}

// A question export is the import template's columns, and imports again as
// the same questions, a formula-like text included.
func TestExportQuestionsCSV(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Source")
	mkCategory(t, c, staff, "Copy")
	mkCategory(t, c, staff, "Elsewhere")
	multi := core.QuestionInput{
		Question: sp("<p>Pick the <b>primes</b></p>"), Category: "Source", Type: "Choices", Mark: ip(2), Difficulty: sp("Medium"),
		Options:  []core.QuestionOption{{Text: "2", IsCorrect: true, Explanation: "even prime"}, {Text: "4"}, {Text: "7", IsCorrect: true}},
		HelpShow: sp("After wrong answer"), HelpText: sp("<p>Two divisors</p>"),
	}
	_, err := c.CreateQuestion(staff, multi)
	noErr(t, err)
	_, err = c.CreateQuestion(staff, choiceQ("Source", "=1+1, a formula?", 1))
	noErr(t, err)
	_, err = c.CreateQuestion(staff, inputQ("Source", "Name it", 3))
	noErr(t, err)
	_, err = c.CreateQuestion(staff, choiceQ("Elsewhere", "Not exported", 1))
	noErr(t, err)

	rows, err := c.ExportQuestionsCSV(staff, core.QuestionFilter{Category: "Source", Sort: core.Sort{By: "mark"}})
	noErr(t, err)
	if len(rows) != 4 || rows[0][0] != "question" || rows[0][len(rows[0])-1] != "category" {
		t.Fatalf("export: %v", rows)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	if r := rows[1]; r[col["question"]] != "'=1+1, a formula?" || r[col["correct"]] != "1" || r[col["category"]] != "Source" {
		t.Fatalf("formula row: %v", r)
	}
	if r := rows[2]; r[col["correct"]] != "1,3" || r[col["option_3"]] != "7" || r[col["help_show"]] != "After wrong answer" || r[col["difficulty"]] != "Medium" {
		t.Fatalf("multi row: %v", r)
	}
	if r := rows[3]; r[col["type"]] != "User Input" || r[col["answer_1"]] != "an answer" || r[col["mark"]] != "3" {
		t.Fatalf("typed row: %v", r)
	}

	// Imported into another category, they are the same questions.
	var b strings.Builder
	w := csv.NewWriter(&b)
	noErr(t, w.WriteAll(rows))
	res, err := c.ImportQuestionsCSV(staff, "Copy", b.String(), "export.csv")
	noErr(t, err)
	if res.Created != 3 || res.Failed != 0 {
		t.Fatalf("import: %+v", res)
	}
	want, err := c.CategoryQuestions(staff, "Source")
	noErr(t, err)
	got, err := c.CategoryQuestions(staff, "Copy")
	noErr(t, err)
	key := func(q models.Question) string {
		return strings.Join([]string{q.Question, q.Type, strconv.Itoa(q.Mark), q.Difficulty, q.Option1, q.Option2, q.Option3,
			strconv.FormatBool(q.IsCorrect1), strconv.FormatBool(q.IsCorrect3), q.Explanation1, q.Possibility1, q.HelpShow, q.HelpText}, "|")
	}
	seen := map[string]bool{}
	for _, q := range want {
		seen[key(q)] = true
	}
	for _, q := range got {
		if !seen[key(q)] {
			t.Fatalf("not the same after a round trip: %s", key(q))
		}
	}

	all, err := c.ExportQuestionsCSV(staff, core.QuestionFilter{})
	noErr(t, err)
	if len(all) != 1+7 {
		t.Fatalf("every question: %d rows", len(all))
	}
	acme := mkPartner(t, c, "Acme")
	_, err = c.ExportQuestionsCSV(acme, core.QuestionFilter{})
	wantCode(t, err, 403)
}
