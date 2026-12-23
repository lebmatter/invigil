package core_test

import (
	"os"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func readTemplate(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("../../static/templates/" + name)
	noErr(t, err)
	return string(b)
}

// The template offered for download imports as it is.
func TestImportQuestionsTemplate(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Basics")
	res, err := c.ImportQuestionsCSV(staff, "Basics", readTemplate(t, "questions.csv"), "")
	noErr(t, err)
	if res.Created != 3 || res.Failed != 0 || res.Rows != 3 {
		t.Fatalf("result: %+v", res)
	}
	qs, err := c.CategoryQuestions(staff, "Basics")
	noErr(t, err)
	by := map[string]models.Question{}
	for _, q := range qs {
		by[q.Question] = q
	}
	cap := by["What is the capital of France?"]
	if cap.Type != models.TypeChoices || !cap.IsCorrect2 || cap.IsCorrect1 || cap.Multiple || cap.Difficulty != "Simple" {
		t.Errorf("capital: %+v", cap)
	}
	pr := by["Which of these are prime numbers?"]
	if !pr.IsCorrect1 || !pr.IsCorrect3 || !pr.Multiple || pr.Mark != 2 || pr.HelpShow != "After wrong answer" || pr.HelpText == "" {
		t.Errorf("primes: %+v", pr)
	}
	w := by["What is the chemical symbol for water?"]
	if w.Type != models.TypeUserInput || w.Possibility1 != "H2O" || w.Possibility2 != "H₂O" {
		t.Errorf("water: %+v", w)
	}
}

// One bad row stops the whole file, so fixing it and importing again does
// not duplicate the good rows.
func TestImportQuestionsAllOrNothing(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Basics")
	csv := "question,type,option_1,option_2,correct,mark,difficulty\n" +
		"Good one,choices,a,b,A,,\n" +
		"No correct option,Choices,a,b,,,\n" +
		"Bad mark,Choices,a,b,1,two,\n" +
		"Bad option number,Choices,a,b,5,,\n" +
		"Bad difficulty,Choices,a,b,1,,easy\n" +
		",Choices,a,b,1,,\n" +
		"Bad type,Essay,a,b,1,,\n"
	res, err := c.ImportQuestionsCSV(staff, "Basics", csv, "")
	noErr(t, err)
	if res.Created != 0 || res.Failed != 6 || len(res.Failures) != 6 {
		t.Fatalf("result: %+v", res)
	}
	if res.Failures[0].Line != 3 || !strings.Contains(res.Failures[0].Error, "correct") {
		t.Errorf("first failure: %+v", res.Failures[0])
	}
	qs, err := c.CategoryQuestions(staff, "Basics")
	noErr(t, err)
	if len(qs) != 0 {
		t.Fatalf("saved %d questions from a file with errors", len(qs))
	}
}

func TestImportQuestionsFileErrors(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Basics")
	for name, csv := range map[string]string{
		"no question column": "email\nx@example.com\n",
		"unknown column":     "question,opton_1\nQ,a\n",
		"header only":        "question,type\n",
		"blank rows only":    "question,type\n,\n",
	} {
		if _, err := c.ImportQuestionsCSV(staff, "Basics", csv, ""); core.ErrCode(err) != 400 {
			t.Errorf("%s: err %v", name, err)
		}
	}
	// A spreadsheet's byte order mark and blank trailing rows are fine.
	res, err := c.ImportQuestionsCSV(staff, "Basics", "\ufeffQuestion,Option_1,Option_2,Correct\nQ1,a,b,2\n,,,\n", "")
	noErr(t, err)
	if res.Created != 1 {
		t.Fatalf("result: %+v", res)
	}
}

// Only those who may change the category can import into it.
func TestImportQuestionsScope(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Staff bank")
	acme := mkPartner(t, c, "Acme")
	_, err := c.ImportQuestionsCSV(acme, "Staff bank", "question,option_1,option_2,correct\nQ,a,b,1\n", "")
	if core.ErrCode(err) != 403 {
		t.Fatalf("partner into staff category: %v", err)
	}
	if _, err := c.ImportQuestionsCSV(staff, "Missing", "question\nQ\n", ""); core.ErrCode(err) != 404 {
		t.Fatalf("missing category: %v", err)
	}
}

// The exam template offered for download imports as it is.
func TestImportExamTemplate(t *testing.T) {
	c := setup(t)
	e, err := c.ImportExam(staff, []byte(readTemplate(t, "exam.json")), "")
	noErr(t, err)
	if !strings.HasPrefix(e.Title, "Sample exam") || len(e.SelectQuestions) != 1 {
		t.Fatalf("exam: %+v", e)
	}
	qs, err := c.CategoryQuestions(staff, e.SelectQuestions[0].QuestionCategory)
	noErr(t, err)
	if len(qs) != 2 {
		t.Fatalf("questions: %d", len(qs))
	}
}
