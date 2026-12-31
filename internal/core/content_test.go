package core_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// --- fixtures --------------------------------------------------------------

var staff = core.Scope{All: true}

func sp(s string) *string    { return &s }
func ip(i int) *core.FlexInt { v := core.FlexInt(i); return &v }

func fi(i int) *core.FlexInt       { v := core.FlexInt(i); return &v }
func fb(b bool) *core.FlexBool     { v := core.FlexBool(b); return &v }
func ff(f float64) *core.FlexFloat { v := core.FlexFloat(f); return &v }

// mkPartner creates a partner with one member and returns the member's scope.
func mkPartner(t *testing.T, c *core.Core, name string) core.Scope {
	t.Helper()
	_, err := c.CreatePartner(core.PartnerInput{Name: name})
	noErr(t, err)
	u := mkUser(t, c, strings.ToLower(name)+"-user@example.com")
	noErr(t, c.AddPartnerUser(name, u.ID))
	u, err = c.GetUser(u.ID)
	noErr(t, err)
	sc, err := core.ScopeFor(u)
	noErr(t, err)
	return sc
}

func mkCategory(t *testing.T, c *core.Core, sc core.Scope, title string) *models.Category {
	t.Helper()
	cat, err := c.CreateCategory(sc, title, nil)
	noErr(t, err)
	return cat
}

// choiceQ builds a valid two-option choice question input.
func choiceQ(category, text string, mark int) core.QuestionInput {
	return core.QuestionInput{
		Question: sp(text), Category: category, Type: models.TypeChoices, Mark: ip(mark),
		Options: []core.QuestionOption{{Text: "right", IsCorrect: true}, {Text: "wrong"}},
	}
}

func inputQ(category, text string, mark int) core.QuestionInput {
	return core.QuestionInput{
		Question: sp(text), Category: category, Type: models.TypeUserInput, Mark: ip(mark),
		PossibleAnswers: []string{"an answer"},
	}
}

// fill adds n choice questions of the given mark to a category.
func fill(t *testing.T, c *core.Core, sc core.Scope, category string, n, mark int) {
	t.Helper()
	for i := 0; i < n; i++ {
		_, err := c.CreateQuestion(sc, choiceQ(category, fmt.Sprintf("%s q%d m%d", category, i, mark), mark))
		noErr(t, err)
	}
}

func examIn(title string, rows ...core.CategorySettingInput) core.ExamInput {
	return core.ExamInput{
		Title: sp(title), Description: sp("<p>About</p>"), Duration: fi(60), SelectQuestions: &rows,
	}
}

func row(cat string, n, mark int) core.CategorySettingInput {
	return core.CategorySettingInput{QuestionCategory: cat, NoOfQuestions: core.FlexInt(n), MarkPerQuestion: core.FlexInt(mark)}
}

// --- scope and partners ----------------------------------------------------

func TestScopeFor(t *testing.T) {
	c := setup(t)
	_, err := core.ScopeFor(nil)
	wantCode(t, err, 403)

	cand := mkUser(t, c, "cand@example.com", models.RoleCandidate)
	_, err = core.ScopeFor(cand)
	wantCode(t, err, 403)

	// The partner role without a partner link is not enough.
	orphan := mkUser(t, c, "orphan@example.com", models.RolePartner)
	_, err = core.ScopeFor(orphan)
	wantCode(t, err, 403)

	for _, role := range []string{models.RoleAdmin, models.RoleManager} {
		u := mkUser(t, c, role+"@example.com", role)
		sc, err := core.ScopeFor(u)
		noErr(t, err)
		// Only an admin is unrestricted; a manager is bound to their teams.
		if !sc.Staff() || sc.All != (role == models.RoleAdmin) || sc.Manager == sc.All || sc.UserID != u.ID {
			t.Fatalf("%s scope: %+v", role, sc)
		}
	}

	sc := mkPartner(t, c, "Acme")
	if sc.All || sc.Partner != "Acme" {
		t.Fatalf("partner scope: %+v", sc)
	}
}

func TestPartners(t *testing.T) {
	c := setup(t)

	_, err := c.CreatePartner(core.PartnerInput{Name: "  "})
	wantCode(t, err, 400)
	p, err := c.CreatePartner(core.PartnerInput{Name: " Acme ", Description: " A partner "})
	noErr(t, err)
	if p.ID != "Acme" || !p.IsActive || p.Description != "A partner" {
		t.Fatalf("unexpected partner: %+v", p)
	}
	_, err = c.CreatePartner(core.PartnerInput{Name: "Acme"})
	wantCode(t, err, 409)

	off := false
	p, err = c.UpdatePartner("Acme", core.PartnerInput{Logo: "/uploads/l.png", IsActive: &off})
	noErr(t, err)
	if p.IsActive || p.Logo != "/uploads/l.png" {
		t.Fatalf("update failed: %+v", p)
	}
	_, err = c.UpdatePartner("Nope", core.PartnerInput{})
	wantCode(t, err, 404)
	_, err = c.GetPartner("Nope")
	wantCode(t, err, 404)

	_, err = c.CreatePartner(core.PartnerInput{Name: "Beta"})
	noErr(t, err)
	all, err := c.QueryPartners(false)
	noErr(t, err)
	active, err := c.QueryPartners(true)
	noErr(t, err)
	if len(all) != 2 || len(active) != 1 || active[0].ID != "Beta" {
		t.Fatalf("all=%d active=%d", len(all), len(active))
	}

	// Membership grants the partner role; a user has one partner at most.
	u := mkUser(t, c, "member@example.com")
	noErr(t, c.AddPartnerUser("Acme", u.ID))
	got, _ := c.GetUser(u.ID)
	if !got.HasRole(models.RolePartner) || got.PartnerID != "Acme" {
		t.Fatalf("member not linked: %+v", got)
	}
	wantCode(t, c.AddPartnerUser("Beta", u.ID), 409)
	wantCode(t, c.AddPartnerUser("Nope", u.ID), 404)
	wantCode(t, c.AddPartnerUser("Beta", 424242), 404)
	p, _ = c.GetPartner("Acme")
	if p.UserCount != 1 {
		t.Fatalf("user count = %d", p.UserCount)
	}

	// Removing a member revokes the role.
	noErr(t, c.RemovePartnerUser("Acme", u.ID))
	got, _ = c.GetUser(u.ID)
	if got.HasRole(models.RolePartner) || got.PartnerID != "" {
		t.Fatalf("member not unlinked: %+v", got)
	}
	wantCode(t, c.RemovePartnerUser("Acme", u.ID), 404)

	// Deleting a partner revokes its members' role and keeps its content.
	noErr(t, c.AddPartnerUser("Beta", u.ID))
	sc, _ := core.ScopeFor(mustUser(t, c, u.ID))
	mkCategory(t, c, sc, "Beta Cat")
	noErr(t, c.DeletePartner("Beta"))
	got, _ = c.GetUser(u.ID)
	if got.HasRole(models.RolePartner) {
		t.Fatal("role kept after the partner was deleted")
	}
	cat, err := c.GetCategory(staff, "Beta Cat")
	noErr(t, err)
	if cat.PartnerID != nil {
		t.Fatal("category still points at the deleted partner")
	}
	wantCode(t, c.DeletePartner("Beta"), 404)
}

func mustUser(t *testing.T, c *core.Core, id int64) *models.User {
	t.Helper()
	u, err := c.GetUser(id)
	noErr(t, err)
	return u
}

// --- categories ------------------------------------------------------------

func TestCategories(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")

	_, err := c.CreateCategory(staff, "  ", nil)
	wantCode(t, err, 400)
	_, err = c.CreateCategory(staff, strings.Repeat("x", 141), nil)
	wantCode(t, err, 400)

	shared := mkCategory(t, c, staff, " Networking ")
	if shared.ID != "Networking" || shared.PartnerID != nil || shared.HelpMinimumReadingTime != 15 {
		t.Fatalf("unexpected category: %+v", shared)
	}
	_, err = c.CreateCategory(staff, "Networking", nil)
	wantCode(t, err, 409)

	// A partner's category is stamped with the partner.
	ac := mkCategory(t, c, acme, "Acme Security")
	if ac.PartnerID == nil || *ac.PartnerID != "Acme" {
		t.Fatalf("category not stamped: %+v", ac)
	}
	mkCategory(t, c, beta, "Beta Finance")

	// Tenant isolation: a partner sees only its own categories, never
	// another partner's and never the unowned ones.
	list, err := c.QueryCategories(acme, "", 0, core.Live)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != "Acme Security" {
		t.Fatalf("acme sees %v", list)
	}
	_, err = c.GetCategory(acme, "Beta Finance")
	wantCode(t, err, 403)
	_, err = c.GetCategory(acme, "Networking")
	wantCode(t, err, 403)
	_, err = c.GetCategory(acme, "Missing")
	wantCode(t, err, 404)
	wantCode(t, c.DeleteCategory(acme, "Beta Finance"), 403)
	wantCode(t, c.SetCategoryReadingTime(acme, "Beta Finance", 10), 403)

	all, err := c.QueryCategories(staff, "", 0, core.Live)
	noErr(t, err)
	if len(all) != 3 {
		t.Fatalf("staff sees %d categories, want 3", len(all))
	}
	found, err := c.QueryCategories(staff, "SECUR", 10, core.Live)
	noErr(t, err)
	if len(found) != 1 || found[0].ID != "Acme Security" {
		t.Fatalf("search: %v", found)
	}

	noErr(t, c.SetCategoryReadingTime(acme, "Acme Security", 30))
	wantCode(t, c.SetCategoryReadingTime(acme, "Acme Security", -1), 400)
	got, _ := c.GetCategory(acme, "Acme Security")
	if got.HelpMinimumReadingTime != 30 {
		t.Fatal("reading time not saved")
	}

	// Deleting a category removes its questions and their help quizzes.
	hq := []core.HelpQuizInput{{QuizQuestion: "q?", Choice1: "a", Choice2: "b", CorrectChoice: 1}}
	in := choiceQ("Acme Security", "with quiz", 1)
	in.HelpShow, in.HelpText, in.HelpQuiz = sp("Before question"), sp("read this"), &hq
	q, err := c.CreateQuestion(acme, in)
	noErr(t, err)
	got, _ = c.GetCategory(acme, "Acme Security")
	if got.QuestionCount != 1 {
		t.Fatalf("question count = %d", got.QuestionCount)
	}
	noErr(t, c.DeleteCategory(acme, "Acme Security"))
	_, err = c.GetQuestion(staff, q.ID)
	wantCode(t, err, 404)
	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM question_help_quiz`))
	if n != 0 {
		t.Fatalf("%d orphaned help-quiz rows", n)
	}
}

// --- questions -------------------------------------------------------------

func TestQuestionCreateAndRead(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Cat")

	in := core.QuestionInput{
		Question: sp(` <p>What is 2+2?</p><script>alert(1)</script> `), Category: "Cat", Type: models.TypeChoices,
		Mark: ip(2), Difficulty: sp("Medium"),
		Options: []core.QuestionOption{
			{Text: " 4 ", IsCorrect: true, Explanation: "sum", Image: "/uploads/abcdefghij0123456789.png"},
			{Text: "5"}, {Text: "four", IsCorrect: true}, {Text: "6"}, {Text: "ignored fifth"},
		},
	}
	q, err := c.CreateQuestion(staff, in)
	noErr(t, err)
	if strings.Contains(q.Question, "<script") || !strings.Contains(q.Question, "<p>What is 2+2?</p>") {
		t.Fatalf("question HTML not sanitised: %q", q.Question)
	}
	if q.Option1 != "4" || q.Option4 != "6" || !q.IsCorrect1 || q.IsCorrect2 || !q.IsCorrect3 {
		t.Fatalf("options wrong: %+v", q)
	}
	if !q.Multiple {
		t.Fatal("two correct options should set multiple")
	}
	if q.Explanation1 != "sum" || q.Option1Image != "/uploads/abcdefghij0123456789.png" || q.Mark != 2 || q.Difficulty != "Medium" {
		t.Fatalf("fields not saved: %+v", q)
	}
	if q.HelpShow != "Do not show" || q.HelpType != "Text" || q.HelpQuiz == nil {
		t.Fatalf("help defaults wrong: %+v", q)
	}
	if len(q.ID) != 10 {
		t.Fatalf("id = %q", q.ID)
	}
	if q.Options() != [4]string{"4", "5", "four", "6"} || q.Correct() != [4]bool{true, false, true, false} {
		t.Fatal("option accessors wrong")
	}
	if q.OptionImages()[0] != "/uploads/abcdefghij0123456789.png" || q.Explanations()[0] != "sum" {
		t.Fatal("image/explanation accessors wrong")
	}

	ui, err := c.CreateQuestion(staff, core.QuestionInput{
		Question: sp("Explain TCP"), Category: "Cat", Type: models.TypeUserInput,
		PossibleAnswers: []string{" reliable ", "ordered", "", "x", "y"},
	})
	noErr(t, err)
	if ui.Possibilities() != [4]string{"reliable", "ordered", "", "x"} || ui.Multiple || ui.Mark != 1 {
		t.Fatalf("user input question wrong: %+v", ui)
	}

	// Type defaults to Choices.
	d := choiceQ("Cat", "default type", 1)
	d.Type = ""
	dq, err := c.CreateQuestion(staff, d)
	noErr(t, err)
	if dq.Type != models.TypeChoices {
		t.Fatalf("default type = %q", dq.Type)
	}

	list, err := c.CategoryQuestions(staff, "Cat")
	noErr(t, err)
	if len(list) != 3 {
		t.Fatalf("listed %d questions, want 3", len(list))
	}
	_, err = c.CategoryQuestions(staff, "Missing")
	wantCode(t, err, 404)
}

func TestQuestionValidation(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Cat")

	bad := map[string]func(*core.QuestionInput){
		"empty text":           func(q *core.QuestionInput) { q.Question = sp("  ") },
		"only markup stripped": func(q *core.QuestionInput) { q.Question = sp("<script>x</script>") },
		"bad type":             func(q *core.QuestionInput) { q.Type = "Essay" },
		"zero mark":            func(q *core.QuestionInput) { q.Mark = ip(0) },
		"bad difficulty":       func(q *core.QuestionInput) { q.Difficulty = sp("Impossible") },
		"one option":           func(q *core.QuestionInput) { q.Options = q.Options[:1] },
		"duplicate options": func(q *core.QuestionInput) {
			q.Options = []core.QuestionOption{{Text: "same", IsCorrect: true}, {Text: "same"}}
		},
		"no correct option": func(q *core.QuestionInput) {
			q.Options = []core.QuestionOption{{Text: "a"}, {Text: "b"}}
		},
		"empty option marked correct": func(q *core.QuestionInput) {
			q.Options = []core.QuestionOption{{Text: "a"}, {Text: "b"}, {Text: "", IsCorrect: true}}
		},
		"text help without text": func(q *core.QuestionInput) { q.HelpShow = sp("Before question") },
		"youtube without link":   func(q *core.QuestionInput) { q.HelpShow, q.HelpType = sp("Before question"), sp("YouTube Video") },
		"youtube bad link": func(q *core.QuestionInput) {
			q.HelpShow, q.HelpType, q.HelpLink = sp("Before question"), sp("YouTube Video"), sp("https://vimeo.com/1")
		},
		"slides without link": func(q *core.QuestionInput) { q.HelpShow, q.HelpType = sp("After any answer"), sp("Google Slides") },
		"slides bad link": func(q *core.QuestionInput) {
			q.HelpShow, q.HelpType, q.HelpLink = sp("After any answer"), sp("Google Slides"), sp("https://example.com/deck")
		},
		"unknown help type":      func(q *core.QuestionInput) { q.HelpShow, q.HelpType = sp("Before question"), sp("PDF") },
		"unknown help type, off": func(q *core.QuestionInput) { q.HelpType = sp("PDF") },
		"unknown help show":      func(q *core.QuestionInput) { q.HelpShow = sp("Sometimes") },
		"too many quiz rows": func(q *core.QuestionInput) {
			r := core.HelpQuizInput{QuizQuestion: "q", Choice1: "a", Choice2: "b", CorrectChoice: 1}
			q.HelpQuiz = &[]core.HelpQuizInput{r, r, r, r}
		},
		"quiz correct choice 3 without choice 3": func(q *core.QuestionInput) {
			q.HelpQuiz = &[]core.HelpQuizInput{{QuizQuestion: "q", Choice1: "a", Choice2: "b", CorrectChoice: 3}}
		},
		"quiz correct choice out of range": func(q *core.QuestionInput) {
			q.HelpQuiz = &[]core.HelpQuizInput{{QuizQuestion: "q", Choice1: "a", Choice2: "b", CorrectChoice: 4}}
		},
		"quiz missing choices": func(q *core.QuestionInput) {
			q.HelpQuiz = &[]core.HelpQuizInput{{QuizQuestion: "q", Choice1: "a", CorrectChoice: 1}}
		},
	}
	for name, mutate := range bad {
		in := choiceQ("Cat", "valid text", 1)
		mutate(&in)
		if _, err := c.CreateQuestion(staff, in); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}

	// "After wrong answer" makes no sense for a subjective question.
	ui := inputQ("Cat", "subjective", 1)
	ui.HelpShow, ui.HelpText = sp("After wrong answer"), sp("help")
	_, err := c.CreateQuestion(staff, ui)
	wantCode(t, err, 400)
	ui.HelpShow = sp("After any answer")
	_, err = c.CreateQuestion(staff, ui)
	noErr(t, err)

	// Valid help variants.
	yt := choiceQ("Cat", "yt", 1)
	yt.HelpShow, yt.HelpType, yt.HelpLink = sp("Before question"), sp("YouTube Video"), sp("https://youtu.be/dQw4w9WgXcQ")
	_, err = c.CreateQuestion(staff, yt)
	noErr(t, err)
	gs := choiceQ("Cat", "slides", 1)
	gs.HelpShow, gs.HelpType, gs.HelpLink = sp("After any answer"), sp("Google Slides"), sp("https://docs.google.com/presentation/d/abc/embed")
	_, err = c.CreateQuestion(staff, gs)
	noErr(t, err)

	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM questions`))
	if n != 3 {
		t.Fatalf("%d questions stored, want only the 3 valid ones", n)
	}

	for url, want := range map[string]string{
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ&t=1": "dQw4w9WgXcQ",
		"https://youtu.be/dQw4w9WgXcQ":                    "dQw4w9WgXcQ",
		"https://youtube.com/embed/dQw4w9WgXcQ":           "dQw4w9WgXcQ",
		"https://youtube.com/shorts/dQw4w9WgXcQ":          "dQw4w9WgXcQ",
		"https://example.com/watch?v=dQw4w9WgXcQ":         "",
		"": "",
	} {
		if got := core.YouTubeID(url); got != want {
			t.Errorf("YouTubeID(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestQuestionUpdateAndHelpQuiz(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Cat")
	mkCategory(t, c, staff, "Other")

	hq := []core.HelpQuizInput{
		{QuizQuestion: "first?", Choice1: "a", Choice2: "b", CorrectChoice: 2},
		{QuizQuestion: "  ", Choice1: "skipped", Choice2: "row"},
		{QuizQuestion: "second?", Choice1: "a", Choice2: "b", Choice3: "c", CorrectChoice: 3},
	}
	in := choiceQ("Cat", "original", 1)
	in.HelpShow, in.HelpText, in.HelpQuiz = sp("After wrong answer"), sp("<b>help</b>"), &hq
	q, err := c.CreateQuestion(staff, in)
	noErr(t, err)
	if len(q.HelpQuiz) != 2 || q.HelpQuiz[0].QuizQuestion != "first?" || q.HelpQuiz[1].CorrectChoice != 3 {
		t.Fatalf("help quiz rows: %+v", q.HelpQuiz)
	}

	// A partial update leaves everything else alone, including the quiz.
	up, err := c.UpdateQuestion(staff, q.ID, core.QuestionInput{Question: sp("edited"), Mark: ip(5)})
	noErr(t, err)
	if up.Question != "edited" || up.Mark != 5 || up.Option1 != "right" || !up.IsCorrect1 ||
		up.HelpShow != "After wrong answer" || len(up.HelpQuiz) != 2 {
		t.Fatalf("partial update changed too much: %+v", up)
	}

	// Type and category are fixed after creation.
	up, err = c.UpdateQuestion(staff, q.ID, core.QuestionInput{Type: models.TypeUserInput, Category: "Other"})
	noErr(t, err)
	if up.Type != models.TypeChoices || up.CategoryID != "Cat" {
		t.Fatalf("type or category changed on update: %+v", up)
	}

	// Supplying options replaces all four; supplying a quiz replaces it.
	empty := []core.HelpQuizInput{}
	up, err = c.UpdateQuestion(staff, q.ID, core.QuestionInput{
		Options:  []core.QuestionOption{{Text: "x"}, {Text: "y", IsCorrect: true}},
		HelpQuiz: &empty,
	})
	noErr(t, err)
	if up.Option1 != "x" || up.IsCorrect1 || !up.IsCorrect2 || up.Option3 != "" || len(up.HelpQuiz) != 0 {
		t.Fatalf("options or quiz not replaced: %+v", up)
	}

	// An invalid update is rejected and changes nothing.
	_, err = c.UpdateQuestion(staff, q.ID, core.QuestionInput{Options: []core.QuestionOption{{Text: "only"}}})
	wantCode(t, err, 400)
	still, _ := c.GetQuestion(staff, q.ID)
	if still.Option1 != "x" {
		t.Fatal("a rejected update was partly applied")
	}

	// User Input answers: a shorter list clears the rest.
	ui, err := c.CreateQuestion(staff, core.QuestionInput{Question: sp("ui"), Category: "Cat", Type: models.TypeUserInput,
		PossibleAnswers: []string{"a", "b", "c"}})
	noErr(t, err)
	ui, err = c.UpdateQuestion(staff, ui.ID, core.QuestionInput{PossibleAnswers: []string{"only"}})
	noErr(t, err)
	if ui.Possibilities() != [4]string{"only", "", "", ""} {
		t.Fatalf("possibilities: %v", ui.Possibilities())
	}

	_, err = c.UpdateQuestion(staff, "missing-id", core.QuestionInput{})
	wantCode(t, err, 404)
	noErr(t, c.DeleteQuestion(staff, q.ID))
	wantCode(t, c.DeleteQuestion(staff, q.ID), 404)
}

func TestQuestionTenantIsolation(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	mkCategory(t, c, acme, "Acme Cat")
	mkCategory(t, c, beta, "Beta Cat")
	mkCategory(t, c, staff, "Shared")

	bq, err := c.CreateQuestion(beta, choiceQ("Beta Cat", "beta secret", 1))
	noErr(t, err)

	// Acme cannot create in, read from, edit or delete Beta's or unowned categories.
	_, err = c.CreateQuestion(acme, choiceQ("Beta Cat", "intruder", 1))
	wantCode(t, err, 403)
	_, err = c.CreateQuestion(acme, choiceQ("Shared", "intruder", 1))
	wantCode(t, err, 403)
	_, err = c.CategoryQuestions(acme, "Beta Cat")
	wantCode(t, err, 403)
	_, err = c.GetQuestion(acme, bq.ID)
	wantCode(t, err, 403)
	_, err = c.UpdateQuestion(acme, bq.ID, core.QuestionInput{Question: sp("defaced")})
	wantCode(t, err, 403)
	wantCode(t, c.DeleteQuestion(acme, bq.ID), 403)
	got, _ := c.GetQuestion(beta, bq.ID)
	if got.Question != "beta secret" {
		t.Fatal("another tenant's question was modified")
	}

	// Bulk save: each question is checked against its own category.
	res := c.CreateQuestions(acme, []core.QuestionInput{
		choiceQ("Acme Cat", "ok one", 1),
		choiceQ("Beta Cat", "intruder", 1),
		choiceQ("Acme Cat", strings.Repeat("long ", 40), 1),
		{Question: sp("invalid"), Category: "Acme Cat", Type: models.TypeChoices},
		choiceQ("Missing", "no category", 1),
	})
	if res.Created != 2 || len(res.Failed) != 3 {
		t.Fatalf("bulk save: created=%d failed=%d", res.Created, len(res.Failed))
	}
	if res.Failed[0].Question != "intruder" || res.Failed[0].Error == "" {
		t.Fatalf("failure not reported: %+v", res.Failed[0])
	}
	list, _ := c.CategoryQuestions(beta, "Beta Cat")
	if len(list) != 1 {
		t.Fatal("a question was written into another tenant's category")
	}

	bd, err := c.QuestionBreakdown(acme)
	noErr(t, err)
	if len(bd) != 1 || bd[0].Category != "Acme Cat" || bd[0].Count != 2 {
		t.Fatalf("breakdown leaked or is wrong: %+v", bd)
	}
	all, _ := c.QuestionBreakdown(staff)
	if len(all) != 2 {
		t.Fatalf("staff breakdown: %+v", all)
	}
}

// Image fields are written into pages as image sources, so they may only
// name an uploaded file.
func TestImageFieldsTakeOnlyUploads(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Net")
	const good = "/uploads/abcdefghij0123456789.png"

	for _, tc := range []struct {
		ref string
		ok  bool
	}{
		{"", true},
		{good, true},
		{"/uploads/ABCDEFGHIJ0123456789.webp", true},
		{"https://evil.example/x.png", false},
		{"//evil.example/x.png", false},
		{"javascript:alert(1)", false},
		{"data:image/png;base64,AAAA", false},
		{`/uploads/abcdefghij0123456789.png" onerror="alert(1)`, false},
		{"/uploads/../static/js/invigil.js", false},
		{"/uploads/short.png", false},
		{"/uploads/abcdefghij0123456789.svg", false},
		{"uploads/abcdefghij0123456789.png", false},
	} {
		if got := core.ValidImageRef(tc.ref); got != tc.ok {
			t.Errorf("ValidImageRef(%q) = %v, want %v", tc.ref, got, tc.ok)
		}
	}

	in := choiceQ("Net", "with images", 1)
	in.DescriptionImage, in.HelperTextImage = sp(good), sp(good)
	in.Options[0].Image = good
	q, err := c.CreateQuestion(staff, in)
	noErr(t, err)

	const bad = `x" onerror="alert(1)`
	for name, mutate := range map[string]func(*core.QuestionInput){
		"description": func(in *core.QuestionInput) { in.DescriptionImage = sp(bad) },
		"helper":      func(in *core.QuestionInput) { in.HelperTextImage = sp("https://evil.example/x.png") },
		"option":      func(in *core.QuestionInput) { in.Options[1].Image = "javascript:alert(1)" },
	} {
		in := choiceQ("Net", "bad "+name, 1)
		mutate(&in)
		_, err := c.CreateQuestion(staff, in)
		wantCode(t, err, 400)
		// The same on update; the stored question keeps its images.
		upd := choiceQ("Net", "with images", 1)
		upd.Options[0].Image = good
		mutate(&upd)
		_, err = c.UpdateQuestion(staff, q.ID, upd)
		wantCode(t, err, 400)
	}
	got, err := c.GetQuestion(staff, q.ID)
	noErr(t, err)
	if got.DescriptionImage != good || got.Option1Image != good {
		t.Fatalf("images changed by a refused update: %+v", got)
	}

	// Option text and explanations are inserted as HTML on the exam page.
	in = choiceQ("Net", "active options", 1)
	in.Options[0].Text = `<b>4</b><script>alert(1)</script>`
	in.Options[0].Explanation = `because <img src=x onerror=alert(2)>`
	q, err = c.CreateQuestion(staff, in)
	noErr(t, err)
	if q.Option1 != "<b>4</b>" || strings.Contains(q.Explanation1, "onerror") || !strings.HasPrefix(q.Explanation1, "because") {
		t.Fatalf("option not sanitised: %q / %q", q.Option1, q.Explanation1)
	}

	exam := examIn("Pictured", row("Net", 1, 1))
	exam.Image = sp("https://evil.example/cover.png")
	_, err = c.SaveExam(staff, "", exam)
	wantCode(t, err, 400)
	exam.Image = sp(good)
	_, err = c.SaveExam(staff, "", exam)
	noErr(t, err)
}

func TestSanitizeHTML(t *testing.T) {
	cases := map[string]string{
		`<p>ok</p>`:                                 `<p>ok</p>`,
		`<img src=x onerror=alert(1)>`:              `<img src="x">`,
		`<a href="javascript:alert(1)">x</a>`:       `x`,
		`<iframe src="https://evil"></iframe>after`: `after`,
		`<b onclick="x()">bold</b>`:                 `<b>bold</b>`,
	}
	for in, want := range cases {
		if got := core.SanitizeHTML(in); got != want {
			t.Errorf("SanitizeHTML(%q) = %q, want %q", in, got, want)
		}
	}
}

// --- exams -----------------------------------------------------------------

func TestExamCreate(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Net")
	mkCategory(t, c, staff, "Sec")
	fill(t, c, staff, "Net", 5, 1)
	fill(t, c, staff, "Net", 3, 2)
	fill(t, c, staff, "Sec", 4, 1)

	e, err := c.SaveExam(staff, "", examIn("Security Basics!", row("Net", 3, 1), row("Net", 2, 2), row("Sec", 4, 1)))
	noErr(t, err)
	if e.ID != "security-basics" || len(e.ShortUUID) != 8 {
		t.Fatalf("id=%q short=%q", e.ID, e.ShortUUID)
	}
	if e.TotalQuestions != 9 || e.TotalMarks != 3*1+2*2+4*1 {
		t.Fatalf("totals: %d questions, %d marks", e.TotalQuestions, e.TotalMarks)
	}
	if e.EvaluationRequired || e.PassPercentage != 50 || e.ShowResult != models.ShowAfterSchedule ||
		!e.EnableCalculator || !e.DisableCopyPaste || e.MaxWarningCount != 3 || e.Leaderboard != "No Leaderboard" ||
		e.ProctorRules != models.DefaultProctorRules {
		t.Fatalf("defaults wrong: %+v", e)
	}
	if len(e.SelectQuestions) != 3 || e.SelectQuestions[1].MarkPerQuestion != 2 {
		t.Fatalf("category table: %+v", e.SelectQuestions)
	}

	qs, err := c.ExamQuestions(staff, e.ID)
	noErr(t, err)
	seen := map[string]bool{}
	byCatMark := map[string]int{}
	for _, q := range qs {
		if seen[q.QuestionID] {
			t.Fatalf("question %s picked twice", q.QuestionID)
		}
		seen[q.QuestionID] = true
		byCatMark[fmt.Sprintf("%s/%d", q.CategoryID, q.Mark)]++
	}
	if byCatMark["Net/1"] != 3 || byCatMark["Net/2"] != 2 || byCatMark["Sec/1"] != 4 {
		t.Fatalf("picked the wrong mix: %v", byCatMark)
	}

	// The same title gets a numbered id.
	e2, err := c.SaveExam(staff, "", examIn("Security Basics", row("Net", 1, 1)))
	noErr(t, err)
	e3, err := c.SaveExam(staff, "", examIn("security basics", row("Net", 1, 1)))
	noErr(t, err)
	if e2.ID != "security-basics-2" || e3.ID != "security-basics-3" {
		t.Fatalf("ids: %q %q", e2.ID, e3.ID)
	}

	if core.Slug("  Héllo, Wörld!  ") != "h-llo-w-rld" || core.Slug("!!!") != "item" || len(core.Slug(strings.Repeat("ab ", 80))) > 100 {
		t.Fatal("Slug is wrong")
	}
}

func TestExamValidation(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Net")
	fill(t, c, staff, "Net", 3, 1)

	bad := map[string]func(*core.ExamInput){
		"no title":            func(e *core.ExamInput) { e.Title = sp(" ") },
		"long title":          func(e *core.ExamInput) { e.Title = sp(strings.Repeat("x", 141)) },
		"bad mode":            func(e *core.ExamInput) { e.ExamMode = sp("Quiz") },
		"bad question type":   func(e *core.ExamInput) { e.QuestionType = sp("Essay") },
		"zero duration":       func(e *core.ExamInput) { e.Duration = fi(0) },
		"huge duration":       func(e *core.ExamInput) { e.Duration = fi(100000) },
		"pass over 100":       func(e *core.ExamInput) { e.PassPercentage = ff(101) },
		"negative pass":       func(e *core.ExamInput) { e.PassPercentage = ff(-1) },
		"bad show result":     func(e *core.ExamInput) { e.ShowResult = sp("Whenever") },
		"date policy no date": func(e *core.ExamInput) { e.ShowResult = sp(models.ShowAfterDate) },
		"bad date":            func(e *core.ExamInput) { e.ShowResultAfterDate = sp("next tuesday") },
		"bad leaderboard":     func(e *core.ExamInput) { e.Leaderboard = sp("Global") },
		"negative price":      func(e *core.ExamInput) { e.Price = ff(-5) },
		"paid without price":  func(e *core.ExamInput) { e.EnablePayment = fb(true) },
		"negative warnings":   func(e *core.ExamInput) { e.MaxWarningCount = fi(-1) },
		"no monitor changes":  func(e *core.ExamInput) { e.MaxMonitorChanges = fi(0) },
		"many fullscreen":     func(e *core.ExamInput) { e.MaxFullscreenExits = fi(101) },
		"webcam too quick":    func(e *core.ExamInput) { e.NoWebcamSeconds = fi(5) },
		"face too slow":       func(e *core.ExamInput) { e.NoFaceSeconds = fi(601) },
		"zero questions row":  func(e *core.ExamInput) { e.SelectQuestions = &[]core.CategorySettingInput{row("Net", 0, 1)} },
		"zero mark row":       func(e *core.ExamInput) { e.SelectQuestions = &[]core.CategorySettingInput{row("Net", 1, 0)} },
		"duplicate row": func(e *core.ExamInput) {
			e.SelectQuestions = &[]core.CategorySettingInput{row("Net", 1, 1), row("Net", 2, 1)}
		},
		"too few questions": func(e *core.ExamInput) { e.SelectQuestions = &[]core.CategorySettingInput{row("Net", 4, 1)} },
		"no questions of that mark": func(e *core.ExamInput) {
			e.SelectQuestions = &[]core.CategorySettingInput{row("Net", 1, 5)}
		},
		"no questions of that type": func(e *core.ExamInput) {
			e.QuestionType = sp(models.TypeUserInput)
		},
		"unknown category": func(e *core.ExamInput) { e.SelectQuestions = &[]core.CategorySettingInput{row("Ghost", 1, 1)} },
		"unknown partner":  func(e *core.ExamInput) { e.Partner = sp("Ghost") },
		"unknown template": func(e *core.ExamInput) { e.CertificateTemplate = sp("Ghost") },
	}
	for name, mutate := range bad {
		in := examIn("Valid "+name, row("Net", 2, 1))
		mutate(&in)
		if _, err := c.SaveExam(staff, "", in); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}
	// A failed save must not leave a half-created exam behind.
	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM exams`))
	if n != 0 {
		t.Fatalf("%d exams left behind by failed saves", n)
	}

	// Rows with an empty category are dropped, as the studio sends blanks.
	e, err := c.SaveExam(staff, "", examIn("Blank rows", row("", 1, 1), row("Net", 1, 1)))
	noErr(t, err)
	if len(e.SelectQuestions) != 1 {
		t.Fatalf("blank row kept: %+v", e.SelectQuestions)
	}

	_, err = c.SaveExam(staff, "ghost-exam", examIn("x"))
	wantCode(t, err, 404)
}

func TestExamModesAndTypes(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Mix")
	fill(t, c, staff, "Mix", 2, 1)
	for i := 0; i < 2; i++ {
		_, err := c.CreateQuestion(staff, inputQ("Mix", fmt.Sprintf("subjective %d", i), 1))
		noErr(t, err)
	}

	// Training switches the proctoring tools off, whatever was sent.
	in := examIn("Training", row("Mix", 2, 1))
	in.ExamMode = sp("Training")
	in.EnableVideoProctoring, in.EnableScreenRecording, in.EnableChat, in.EnableCalculator = fb(true), fb(true), fb(true), fb(true)
	in.RequireSEB = fb(true)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	if e.EnableVideoProctoring || e.EnableScreenRecording || e.EnableChat || e.EnableCalculator || e.RequireSEB {
		t.Fatalf("training exam kept proctoring tools: %+v", e)
	}

	// Paste into written answers: a real exam always refuses it; Training
	// may allow it, and refuses it unless told otherwise.
	if !e.DisableCopyPaste {
		t.Fatal("a training exam must block paste by default")
	}
	in = examIn("Open training", row("Mix", 2, 1))
	in.ExamMode, in.DisableCopyPaste = sp("Training"), fb(false)
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if e.DisableCopyPaste {
		t.Fatal("a training exam may allow paste")
	}
	in = examIn("No paste", row("Mix", 2, 1))
	in.DisableCopyPaste = fb(false)
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if !e.DisableCopyPaste {
		t.Fatal("a real exam allowed paste")
	}

	// Safe Exam Browser blocks screen capture: requiring it turns screen
	// recording off and keeps the webcam.
	in = examIn("Locked down", row("Mix", 2, 1))
	in.EnableVideoProctoring, in.EnableScreenRecording, in.RequireSEB = fb(true), fb(true), fb(true)
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if !e.RequireSEB || e.EnableScreenRecording || !e.EnableVideoProctoring {
		t.Fatalf("SEB exam: require_seb %v, screen %v, video %v", e.RequireSEB, e.EnableScreenRecording, e.EnableVideoProctoring)
	}
	dup, err := c.DuplicateExam(staff, e.ID)
	noErr(t, err)
	if !dup.RequireSEB {
		t.Fatal("a copy of an SEB exam must require SEB too")
	}

	// Choices picks only choice questions; User Input only subjective ones.
	in = examIn("Subjective", row("Mix", 2, 1))
	in.QuestionType = sp(models.TypeUserInput)
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if !e.EvaluationRequired {
		t.Fatal("a subjective exam must require evaluation")
	}
	qs, _ := c.ExamQuestions(staff, e.ID)
	for _, q := range qs {
		if q.Type != models.TypeUserInput {
			t.Fatalf("picked a %s question for a User Input exam", q.Type)
		}
	}

	// Mixed draws from both, so all four are available.
	in = examIn("Mixed", row("Mix", 4, 1))
	in.QuestionType = sp(models.TypeMixed)
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if e.TotalQuestions != 4 || !e.EvaluationRequired {
		t.Fatalf("mixed exam: %+v", e)
	}

	// Result date policy round-trips.
	in = examIn("Dated", row("Mix", 1, 1))
	in.ShowResult, in.ShowResultAfterDate = sp(models.ShowAfterDate), sp("2026-03-01 09:30:00")
	e, err = c.SaveExam(staff, "", in)
	noErr(t, err)
	if e.ShowResultAfterDate == nil || e.ShowResultAfterDate.Day() != 1 {
		t.Fatalf("date not saved: %v", e.ShowResultAfterDate)
	}
	e, err = c.SaveExam(staff, e.ID, core.ExamInput{ShowResult: sp(models.ShowNever), ShowResultAfterDate: sp("")})
	noErr(t, err)
	if e.ShowResultAfterDate != nil {
		t.Fatal("date not cleared")
	}
}

func TestExamUpdateRepickRules(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Net")
	fill(t, c, staff, "Net", 30, 1)

	e, err := c.SaveExam(staff, "", examIn("Stable", row("Net", 5, 1)))
	noErr(t, err)
	ids := func() string {
		qs, err := c.ExamQuestions(staff, e.ID)
		noErr(t, err)
		out := make([]string, len(qs))
		for i, q := range qs {
			out[i] = q.QuestionID
		}
		return strings.Join(out, ",")
	}
	before := ids()

	// Editing unrelated settings, or resending the same table, never reshuffles.
	same := []core.CategorySettingInput{row("Net", 5, 1)}
	for i := 0; i < 5; i++ {
		e, err = c.SaveExam(staff, e.ID, core.ExamInput{Title: sp("Stable renamed"), Duration: fi(90), SelectQuestions: &same})
		noErr(t, err)
		if ids() != before {
			t.Fatal("questions were redrawn although the category table did not change")
		}
	}
	if e.ID != "stable" || e.Title != "Stable renamed" || e.Duration != 90 || e.TotalQuestions != 5 {
		t.Fatalf("update result: %+v", e)
	}

	// Changing the table redraws and updates the totals.
	bigger := []core.CategorySettingInput{row("Net", 8, 1)}
	e, err = c.SaveExam(staff, e.ID, core.ExamInput{SelectQuestions: &bigger})
	noErr(t, err)
	if e.TotalQuestions != 8 || e.TotalMarks != 8 {
		t.Fatalf("totals after redraw: %+v", e)
	}

	// A failed redraw keeps the previous question set intact.
	before = ids()
	tooMany := []core.CategorySettingInput{row("Net", 99, 1)}
	_, err = c.SaveExam(staff, e.ID, core.ExamInput{SelectQuestions: &tooMany})
	wantCode(t, err, 400)
	if ids() != before {
		t.Fatal("a failed save changed the exam's questions")
	}
	got, _ := c.GetExam(staff, e.ID)
	if got.TotalQuestions != 8 || len(got.SelectQuestions) != 1 || got.SelectQuestions[0].NoOfQuestions != 8 {
		t.Fatalf("a failed save changed the exam: %+v", got)
	}
}

func TestExamRandomSelectionVaries(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Big")
	fill(t, c, staff, "Big", 40, 1)

	sets := map[string]bool{}
	for i := 0; i < 6; i++ {
		e, err := c.SaveExam(staff, "", examIn(fmt.Sprintf("Rand %d", i), row("Big", 5, 1)))
		noErr(t, err)
		qs, _ := c.ExamQuestions(staff, e.ID)
		key := []string{}
		for _, q := range qs {
			key = append(key, q.QuestionID)
		}
		sets[strings.Join(key, ",")] = true
	}
	if len(sets) < 2 {
		t.Fatal("six draws of 5 from 40 all produced the same set: selection is not random")
	}
}

func TestExamTenantIsolationAndStaffOnly(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")
	mkCategory(t, c, staff, "Net")
	fill(t, c, staff, "Net", 5, 1)

	in := examIn("Acme Exam", row("Net", 2, 1))
	in.Partner = sp("Acme")
	ae, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	in = examIn("Beta Exam", row("Net", 2, 1))
	in.Partner = sp("Beta")
	be, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	shared, err := c.SaveExam(staff, "", examIn("Shared Exam", row("Net", 2, 1)))
	noErr(t, err)

	// Partners cannot create, edit, duplicate or delete exams.
	_, err = c.SaveExam(acme, "", examIn("Sneaky", row("Net", 1, 1)))
	wantCode(t, err, 403)
	_, err = c.SaveExam(acme, ae.ID, core.ExamInput{Title: sp("renamed")})
	wantCode(t, err, 403)
	_, err = c.DuplicateExam(acme, ae.ID)
	wantCode(t, err, 403)
	wantCode(t, c.DeleteExam(acme, ae.ID), 403)

	// A partner reads its own exam only.
	_, err = c.GetExam(acme, ae.ID)
	noErr(t, err)
	_, err = c.GetExam(acme, be.ID)
	wantCode(t, err, 403)
	_, err = c.GetExam(acme, shared.ID)
	wantCode(t, err, 403)
	_, err = c.ExamQuestions(acme, be.ID)
	wantCode(t, err, 403)
	_, err = c.GetExam(acme, "ghost")
	wantCode(t, err, 404)

	list, err := c.QueryExams(acme, "", 0, core.Live)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != ae.ID {
		t.Fatalf("acme sees %d exams", len(list))
	}
	list, _ = c.QueryExams(beta, "exam", 0, core.Live)
	if len(list) != 1 || list[0].ID != be.ID {
		t.Fatalf("beta search sees %d exams", len(list))
	}
	all, _ := c.QueryExams(staff, "", 0, core.Live)
	if len(all) != 3 {
		t.Fatalf("staff sees %d exams", len(all))
	}
	found, _ := c.QueryExams(staff, "SHARED", 5, core.Live)
	if len(found) != 1 {
		t.Fatalf("search: %d", len(found))
	}

	// Clearing the partner makes it unowned again.
	ae, err = c.SaveExam(staff, ae.ID, core.ExamInput{Partner: sp("")})
	noErr(t, err)
	if ae.PartnerID != nil {
		t.Fatal("partner not cleared")
	}
}

func TestExamDuplicateAndDelete(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Net")
	fill(t, c, staff, "Net", 10, 2)
	_, err := c.CreatePartner(core.PartnerInput{Name: "Acme"})
	noErr(t, err)

	in := examIn("Original", row("Net", 4, 2))
	in.Partner, in.PassPercentage, in.EnableChat = sp("Acme"), ff(70), fb(true)
	in.ShowResult, in.ShowResultAfterDate = sp(models.ShowAfterDate), sp("2026-06-01T10:00:00Z")
	in.Instructions = sp("# Read carefully")
	src, err := c.SaveExam(staff, "", in)
	noErr(t, err)

	dup, err := c.DuplicateExam(staff, src.ID)
	noErr(t, err)
	if dup.ID != "original-copy" || dup.Title != "Original (Copy)" || dup.ShortUUID == src.ShortUUID {
		t.Fatalf("duplicate identity: %+v", dup)
	}
	if dup.PassPercentage != 70 || !dup.EnableChat || dup.PartnerID == nil || *dup.PartnerID != "Acme" ||
		dup.Instructions != "# Read carefully" || dup.ShowResultAfterDate == nil ||
		dup.TotalQuestions != 4 || dup.TotalMarks != 8 || len(dup.SelectQuestions) != 1 {
		t.Fatalf("duplicate lost settings: %+v", dup)
	}
	_, err = c.DuplicateExam(staff, "ghost")
	wantCode(t, err, 404)

	noErr(t, c.DeleteExam(staff, src.ID))
	wantCode(t, c.DeleteExam(staff, src.ID), 404)
	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM exam_questions WHERE exam_id = $1`, src.ID))
	if n != 0 {
		t.Fatal("exam questions orphaned after delete")
	}
	// The questions themselves stay in the bank.
	list, _ := c.CategoryQuestions(staff, "Net")
	if len(list) != 10 {
		t.Fatalf("deleting an exam removed bank questions: %d left", len(list))
	}
}

// --- flexible JSON ---------------------------------------------------------

func TestFlexTypes(t *testing.T) {
	var v struct {
		A core.FlexInt   `json:"a"`
		B core.FlexInt   `json:"b"`
		C core.FlexInt   `json:"c"`
		D core.FlexInt   `json:"d"`
		E core.FlexFloat `json:"e"`
		F core.FlexFloat `json:"f"`
		G core.FlexBool  `json:"g"`
		H core.FlexBool  `json:"h"`
		I core.FlexBool  `json:"i"`
		J core.FlexBool  `json:"j"`
		K core.FlexInt   `json:"k"`
		L core.FlexFloat `json:"l"`
	}
	noErr(t, json.Unmarshal([]byte(`{"a":5,"b":"7","c":null,"d":true,"e":"49.5","f":3,"g":1,"h":"0","i":true,"j":"yes","k":"2.0","l":""}`), &v))
	if v.A != 5 || v.B != 7 || v.C != 0 || v.D != 1 || v.E != 49.5 || v.F != 3 || !v.G || v.H || !v.I || !v.J || v.K != 2 || v.L != 0 {
		t.Fatalf("flex decode: %+v", v)
	}
	for _, bad := range []string{`{"a":"x"}`, `{"e":"y"}`, `{"g":"maybe"}`} {
		if err := json.Unmarshal([]byte(bad), &v); err == nil {
			t.Errorf("%s decoded without error", bad)
		}
	}
}

func TestDecodeArg(t *testing.T) {
	type payload struct {
		Name string       `json:"name"`
		N    core.FlexInt `json:"n"`
	}
	var p payload
	// The value itself.
	noErr(t, core.DecodeArg(json.RawMessage(`{"name":"a","n":"3"}`), &p))
	if p.Name != "a" || p.N != 3 {
		t.Fatalf("object: %+v", p)
	}
	// A JSON string containing the value, as JSON.stringify produces.
	p = payload{}
	noErr(t, core.DecodeArg(json.RawMessage(`"{\"name\":\"b\",\"n\":4}"`), &p))
	if p.Name != "b" || p.N != 4 {
		t.Fatalf("stringified: %+v", p)
	}
	for _, bad := range []string{``, `null`, `"not json"`, `{"n":"x"}`, `[1,2]`, `"unterminated`} {
		if err := core.DecodeArg(json.RawMessage(bad), &p); core.ErrCode(err) != 400 {
			t.Errorf("DecodeArg(%s) = %v, want a 400", bad, err)
		}
	}
}

func TestParseTime(t *testing.T) {
	for _, s := range []string{"2026-01-15 10:30:00", "2026-01-15T10:30:00", "2026-01-15 10:30", "2026-01-15T10:30", "2026-01-15T10:30:00Z", "2026-01-15T10:30:00+05:30"} {
		tm, err := core.ParseTimeIn(s, time.Local)
		if err != nil || tm.Minute() != 30 {
			t.Errorf("ParseTime(%q) = %v, %v", s, tm, err)
		}
	}
	for _, s := range []string{"", "tomorrow", "15/01/2026"} {
		if _, err := core.ParseTimeIn(s, time.Local); core.ErrCode(err) != 400 {
			t.Errorf("ParseTime(%q) accepted", s)
		}
	}
}
