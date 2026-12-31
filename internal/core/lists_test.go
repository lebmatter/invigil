package core_test

import (
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The paged lists of the admin page sort by a named column, and fall back
// to their own order for one they do not know.
func TestListSort(t *testing.T) {
	c := setup(t)
	mkUser(t, c, "bob@example.com", models.RoleCandidate)
	mkUser(t, c, "carol@example.com", models.RoleManager)
	mkUser(t, c, "alice@example.com", models.RoleCandidate)

	emails := func(f core.UserFilter) []string {
		t.Helper()
		list, _, err := c.FilterUsers(f, 0, 10)
		noErr(t, err)
		out := []string{}
		for _, u := range list {
			out = append(out, u.Email)
		}
		return out
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	same(emails(core.UserFilter{Sort: core.Sort{By: "email"}}), "alice@example.com", "bob@example.com", "carol@example.com")
	same(emails(core.UserFilter{Sort: core.Sort{By: "email", Desc: true}}), "carol@example.com", "bob@example.com", "alice@example.com")
	// Newest first is the list's own order; an unknown column keeps it.
	same(emails(core.UserFilter{}), "alice@example.com", "carol@example.com", "bob@example.com")
	same(emails(core.UserFilter{Sort: core.Sort{By: "password_hash; DROP TABLE users"}}), "alice@example.com", "carol@example.com", "bob@example.com")

	u, err := c.GetUserByEmail("bob@example.com")
	noErr(t, err)
	noErr(t, c.SetUserEnabled(u.ID, false))
	same(emails(core.UserFilter{Status: "disabled"}), "bob@example.com")
	same(emails(core.UserFilter{Status: "active", Sort: core.Sort{By: "name"}}), "alice@example.com", "carol@example.com")
	same(emails(core.UserFilter{Sort: core.Sort{By: "enabled"}})[:1], "bob@example.com")
	_, _, err = c.FilterUsers(core.UserFilter{Status: "asleep"}, 0, 10)
	wantCode(t, err, 400)
}

func TestListExams(t *testing.T) {
	c := setup(t)
	a := mkExam(t, c, "Alpha", "")
	b := mkExam(t, c, "Beta", "")
	mkPartner(t, c, "Acme")
	p := mkExam(t, c, "Partnered", "Acme")
	mkSchedule(t, c, "S1", b.ID, 2)
	public := core.FlexBool(true)
	_, err := c.SaveExam(staff, a.ID, core.ExamInput{IsPublic: &public})
	noErr(t, err)

	titles := func(f core.ExamFilter) []string {
		t.Helper()
		list, total, err := c.ListExams(staff, f)
		noErr(t, err)
		out := []string{}
		for _, e := range list {
			out = append(out, e.Title)
		}
		if f.Limit == 0 && total != len(out) {
			t.Fatalf("total %d for %d rows", total, len(out))
		}
		return out
	}
	is := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	is(titles(core.ExamFilter{Sort: core.Sort{By: "title"}}), "Alpha", "Beta", "Partnered")
	is(titles(core.ExamFilter{Sort: core.Sort{By: "title", Desc: true}}), "Partnered", "Beta", "Alpha")
	is(titles(core.ExamFilter{Sort: core.Sort{By: "schedules", Desc: true}})[:1], "Beta")
	is(titles(core.ExamFilter{Search: "alp"}), "Alpha")
	is(titles(core.ExamFilter{Search: p.ID}), "Partnered")
	is(titles(core.ExamFilter{Partner: "Acme"}), "Partnered")
	is(titles(core.ExamFilter{Partner: "-", Sort: core.Sort{By: "title"}}), "Alpha", "Beta")
	is(titles(core.ExamFilter{Team: "-", Sort: core.Sort{By: "title"}}), "Alpha", "Beta", "Partnered")
	is(titles(core.ExamFilter{Team: "nobody"}))
	is(titles(core.ExamFilter{Visibility: "public"}), "Alpha")
	is(titles(core.ExamFilter{Visibility: "private", Sort: core.Sort{By: "title"}}), "Beta", "Partnered")
	seb := core.FlexBool(true)
	_, err = c.SaveExam(staff, b.ID, core.ExamInput{RequireSEB: &seb})
	noErr(t, err)
	is(titles(core.ExamFilter{Browser: "seb"}), "Beta")
	is(titles(core.ExamFilter{Browser: "any", Sort: core.Sort{By: "title"}}), "Alpha", "Partnered")
	if list, _, _ := c.ListExams(staff, core.ExamFilter{Browser: "seb"}); !list[0].RequireSEB {
		t.Fatal("the row must say the exam requires SEB")
	}
	is(titles(core.ExamFilter{QuestionType: models.TypeUserInput}))
	// By the certificate template the exam draws from.
	_, err = tdb.Exec(`INSERT INTO certificate_templates (id, source) VALUES ('Mine', 'x')`)
	noErr(t, err)
	_, err = tdb.Exec(`UPDATE exams SET certificate_template_id = 'Mine' WHERE id = $1`, b.ID)
	noErr(t, err)
	is(titles(core.ExamFilter{CertificateTemplate: "Mine"}), "Beta")
	is(titles(core.ExamFilter{CertificateTemplate: "Nobody's"}))

	list, total, err := c.ListExams(staff, core.ExamFilter{Sort: core.Sort{By: "title"}, Offset: 1, Limit: 1})
	noErr(t, err)
	if total != 3 || len(list) != 1 || list[0].Title != "Beta" || list[0].ScheduleCount != 1 {
		t.Fatalf("page: total=%d %+v", total, list)
	}

	_, _, err = c.ListExams(staff, core.ExamFilter{QuestionType: "Essay"})
	wantCode(t, err, 400)
	_, _, err = c.ListExams(staff, core.ExamFilter{Browser: "chrome"})
	wantCode(t, err, 400)
	_, _, err = c.ListExams(staff, core.ExamFilter{Visibility: "hidden"})
	wantCode(t, err, 400)
	// The list is the whole site's: not for a partner or a team's manager.
	_, _, err = c.ListExams(core.Scope{Partner: "Acme"}, core.ExamFilter{})
	wantCode(t, err, 403)
	_, _, err = c.ListExams(core.Scope{Manager: true}, core.ExamFilter{})
	wantCode(t, err, 403)
}

// The admin page lists every question category and every question of the
// site, with filters, sorting, paging and archived ones on request.
func TestListCategoriesAndQuestions(t *testing.T) {
	c := setup(t)
	mkTeam(t, c, "Blue")
	blue := "Blue"
	_, err := c.CreateCategory(staff, "Algebra", &blue)
	noErr(t, err)
	mkCategory(t, c, staff, "Biology")
	acme := mkPartner(t, c, "Acme")
	mkCategory(t, c, acme, "Chemistry")
	fill(t, c, staff, "Algebra", 3, 1)
	_, err = c.CreateQuestion(staff, inputQ("Biology", "<p>Name a &amp; cell</p>", 2))
	noErr(t, err)
	hard := choiceQ("Biology", "Which cell is hard?", 5)
	hard.Difficulty = sp("Hard")
	_, err = c.CreateQuestion(staff, hard)
	noErr(t, err)
	maths, err := c.SaveExam(staff, "", examIn("Maths", core.CategorySettingInput{QuestionCategory: "Algebra", NoOfQuestions: 2, MarkPerQuestion: 1}))
	noErr(t, err)

	cats := func(f core.CategoryFilter) []string {
		t.Helper()
		list, total, err := c.ListCategories(staff, f)
		noErr(t, err)
		out := []string{}
		for _, r := range list {
			out = append(out, r.ID)
		}
		if f.Limit == 0 && total != len(out) {
			t.Fatalf("total %d for %d rows", total, len(out))
		}
		return out
	}
	is := func(got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
	is(cats(core.CategoryFilter{Sort: core.Sort{By: "name"}}), "Algebra", "Biology", "Chemistry")
	is(cats(core.CategoryFilter{Sort: core.Sort{By: "questions", Desc: true}})[:1], "Algebra")
	is(cats(core.CategoryFilter{Search: "bio"}), "Biology")
	is(cats(core.CategoryFilter{Team: "Blue"}), "Algebra")
	is(cats(core.CategoryFilter{Team: "-", Sort: core.Sort{By: "name"}}), "Biology", "Chemistry")
	is(cats(core.CategoryFilter{Partner: "Acme"}), "Chemistry")
	list, _, err := c.ListCategories(staff, core.CategoryFilter{Search: "Algebra"})
	noErr(t, err)
	if list[0].QuestionCount != 3 || list[0].ExamCount != 1 || list[0].TeamID == nil || *list[0].TeamID != "Blue" {
		t.Fatalf("algebra row: %+v", list[0])
	}

	qs := func(f core.QuestionFilter) []string {
		t.Helper()
		list, total, err := c.ListQuestions(staff, f)
		noErr(t, err)
		out := []string{}
		for _, r := range list {
			out = append(out, r.Text)
		}
		if f.Limit == 0 && total != len(out) {
			t.Fatalf("total %d for %d rows", total, len(out))
		}
		return out
	}
	if got := qs(core.QuestionFilter{}); len(got) != 5 {
		t.Fatalf("every question: %v", got)
	}
	// The text is without markup, and its entities read as text.
	is(qs(core.QuestionFilter{Search: "name a"}), "Name a & cell")
	is(qs(core.QuestionFilter{Type: models.TypeUserInput}), "Name a & cell")
	is(qs(core.QuestionFilter{Difficulty: "Hard"}), "Which cell is hard?")
	is(qs(core.QuestionFilter{Category: "Biology", Sort: core.Sort{By: "mark", Desc: true}}), "Which cell is hard?", "Name a & cell")
	if got := qs(core.QuestionFilter{Team: "Blue"}); len(got) != 3 {
		t.Fatalf("questions of team Blue: %v", got)
	}
	is(qs(core.QuestionFilter{Partner: "Acme"}))
	// An exam's questions: the two it drew, and nothing for an unknown exam.
	if got := qs(core.QuestionFilter{Exam: maths.ID}); len(got) != 2 {
		t.Fatalf("questions of the exam: %v", got)
	}
	if got := qs(core.QuestionFilter{Exam: maths.ID, Category: "Biology"}); len(got) != 0 {
		t.Fatalf("questions of the exam in another category: %v", got)
	}
	is(qs(core.QuestionFilter{Exam: "nope"}))
	rows, _, err := c.ListQuestions(staff, core.QuestionFilter{Category: "Algebra", Sort: core.Sort{By: "exams", Desc: true}})
	noErr(t, err)
	if rows[0].ExamCount != 1 || rows[2].ExamCount != 0 {
		t.Fatalf("exam counts: %+v", rows)
	}
	for _, by := range []string{"question", "category", "type", "mark", "difficulty", "team", "exams", "updated", "nope"} {
		for _, desc := range []bool{false, true} {
			_, _, err := c.ListQuestions(staff, core.QuestionFilter{Sort: core.Sort{By: by, Desc: desc}})
			noErr(t, err)
		}
	}

	// A category's questions are archived with it.
	noErr(t, c.SetArchived(staff, core.KindCategory, "Biology", true))
	is(cats(core.CategoryFilter{Sort: core.Sort{By: "name"}}), "Algebra", "Chemistry")
	is(cats(core.CategoryFilter{Archived: core.OnlyArchived}), "Biology")
	archived, n, err := c.ListQuestions(staff, core.QuestionFilter{Archived: core.OnlyArchived})
	noErr(t, err)
	if n != 2 || archived[0].ArchivedVia != "category" {
		t.Fatalf("archived questions: %d %+v", n, archived)
	}
	if got := qs(core.QuestionFilter{}); len(got) != 3 {
		t.Fatalf("live questions: %v", got)
	}
	if got := qs(core.QuestionFilter{Archived: core.WithArchived}); len(got) != 5 {
		t.Fatalf("all questions: %v", got)
	}

	page, total, err := c.ListQuestions(staff, core.QuestionFilter{Sort: core.Sort{By: "question"}, Offset: 1, Limit: 1})
	noErr(t, err)
	if total != 3 || len(page) != 1 {
		t.Fatalf("page: total=%d %+v", total, page)
	}

	_, _, err = c.ListQuestions(staff, core.QuestionFilter{Type: "Essay"})
	wantCode(t, err, 400)
	_, _, err = c.ListQuestions(staff, core.QuestionFilter{Difficulty: "Brutal"})
	wantCode(t, err, 400)
	// The lists are the whole site's: not for a partner.
	_, _, err = c.ListCategories(acme, core.CategoryFilter{})
	wantCode(t, err, 403)
	_, _, err = c.ListQuestions(acme, core.QuestionFilter{})
	wantCode(t, err, 403)
}
