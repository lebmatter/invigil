package core_test

import (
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
