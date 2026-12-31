package core_test

import (
	"testing"

	"github.com/lebmatter/invigil/internal/core"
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
