package core_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// The certified fixture, with its exam in the team Risk.
func teamCertified(t *testing.T) (*certified, core.Scope) {
	t.Helper()
	x := newCertified(t)
	mkTeam(t, x.c, "Risk")
	mkTeam(t, x.c, "Ops")
	_, err := x.c.SaveExam(staff, x.s.ExamID, core.ExamInput{Team: sp("Risk")})
	noErr(t, err)
	return x, core.TeamScope("Risk", 0)
}

func TestTeamResultsFeed(t *testing.T) {
	x, sc := teamCertified(t)
	c := x.c

	// Only a token's strict scope may ask; another team sees nothing.
	_, _, err := c.TeamResults(staff, core.FeedFilter{})
	wantCode(t, err, 403)
	rows, next, err := c.TeamResults(core.TeamScope("Ops", 0), core.FeedFilter{})
	noErr(t, err)
	if len(rows) != 0 || next != "" {
		t.Fatalf("other team: %+v", rows)
	}

	// Fresh changes wait a few seconds, so none is paged past.
	rows, _, err = c.TeamResults(sc, core.FeedFilter{})
	noErr(t, err)
	if len(rows) != 0 {
		t.Fatalf("unsettled rows shown: %d", len(rows))
	}
	clock.Advance(10 * time.Second)
	rows, next, err = c.TeamResults(sc, core.FeedFilter{})
	noErr(t, err)
	// The absent candidate has not finished: two rows.
	if len(rows) != 2 || next != "" {
		t.Fatalf("results: %+v %q", rows, next)
	}
	byID := map[string]core.ResultRow{}
	for _, r := range rows {
		byID[r.Submission] = r
	}
	p := byID[x.passedID]
	if p.Candidate != "pass@example.com" || p.ResultStatus != models.ResultPassed || p.OutOf == 0 || p.Exam != x.s.ExamID ||
		p.Schedule != x.s.ID || p.SubmittedAt == nil || p.Certificate != nil {
		t.Fatalf("passed row: %+v", p)
	}
	if byID[x.failedID].ResultStatus != models.ResultFailed {
		t.Fatalf("failed row: %+v", byID[x.failedID])
	}

	// One a page: a cursor carries on, and every row comes once.
	seen := map[string]int{}
	cursor := ""
	for i := 0; i < 5; i++ {
		page, nxt, err := c.TeamResults(sc, core.FeedFilter{Limit: 1, Cursor: cursor})
		noErr(t, err)
		for _, r := range page {
			seen[r.Submission]++
		}
		if nxt == "" {
			break
		}
		cursor = nxt
	}
	if len(seen) != 2 || seen[x.passedID] != 1 || seen[x.failedID] != 1 {
		t.Fatalf("paged: %v", seen)
	}
	_, _, err = c.TeamResults(sc, core.FeedFilter{Cursor: "not-a-cursor"})
	wantCode(t, err, 400)

	// Since the last change, nothing; filters narrow.
	last := rows[len(rows)-1].UpdatedAt.Add(time.Microsecond)
	rows, _, err = c.TeamResults(sc, core.FeedFilter{Since: &last})
	noErr(t, err)
	if len(rows) != 0 {
		t.Fatalf("since: %d", len(rows))
	}
	rows, _, err = c.TeamResults(sc, core.FeedFilter{Schedule: "nope"})
	noErr(t, err)
	if len(rows) != 0 {
		t.Fatalf("schedule filter: %d", len(rows))
	}

	// A certificate: in the certificates feed, and on its result row.
	_, err = c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	clock.Advance(10 * time.Second)
	certs, next, err := c.TeamCertificates(sc, core.FeedFilter{})
	noErr(t, err)
	if len(certs) != 1 || next != "" || certs[0].Submission != x.passedID || certs[0].Candidate != "pass@example.com" ||
		!strings.HasSuffix(certs[0].VerifyURL, "/verify-certificate?id="+certs[0].ID) || len(certs[0].IssueDate) != 10 {
		t.Fatalf("certificates: %+v", certs)
	}
	certID := certs[0].ID
	certs, _, err = c.TeamCertificates(core.TeamScope("Ops", 0), core.FeedFilter{})
	noErr(t, err)
	if len(certs) != 0 {
		t.Fatal("another team's certificates")
	}
	rows, _, err = c.TeamResults(sc, core.FeedFilter{})
	noErr(t, err)
	for _, r := range rows {
		if r.Submission == x.passedID && (r.Certificate == nil || *r.Certificate != certID) {
			t.Fatalf("certificate on result: %+v", r)
		}
	}
}

func TestTeamSubmissionCalls(t *testing.T) {
	x, sc := teamCertified(t)
	c := x.c
	_, absent := enrol(t, c, x.s.ID, "late@example.com")

	d, err := c.SubmissionDetailIn(sc, x.passedID)
	noErr(t, err)
	if d.Submission.ID != x.passedID || d.ExamTitle != "Certified" {
		t.Fatalf("detail: %+v", d)
	}
	_, err = c.SubmissionDetailIn(core.TeamScope("Ops", 0), x.passedID)
	wantCode(t, err, 404)
	_, err = c.SubmissionDetailIn(staff, x.passedID)
	wantCode(t, err, 403)

	s, err := c.GrantExtraTimeIn(sc, absent, 15)
	noErr(t, err)
	if s.AdditionalTimeGiven != 15 {
		t.Fatalf("extra time: %d", s.AdditionalTimeGiven)
	}
	_, err = c.GrantExtraTimeIn(sc, absent, core.MaxExtraMinutes+1)
	wantCode(t, err, 400)
	_, err = c.GrantExtraTimeIn(sc, x.passedID, 5)
	wantCode(t, err, 409)
	_, err = c.GrantExtraTimeIn(core.TeamScope("Ops", 0), absent, 5)
	wantCode(t, err, 404)
}

func TestSyncCandidates(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	mkTeam(t, c, "Risk")
	mkTeam(t, c, "Ops")
	sc := core.TeamScope("Risk", 0)
	mkCategory(t, c, sc, "Risk cat")
	fill(t, c, sc, "Risk cat", 2, 1)
	e, err := c.SaveExam(sc, "", examIn("Risk exam", row("Risk cat", 2, 1)))
	noErr(t, err)
	s, err := c.SaveSchedule(sc, core.ScheduleInput{ScheduleName: "Risk term 1", Exam: e.ID, StartDateTime: sp(at(2))})
	noErr(t, err)

	mkUser(t, c, "old@example.com")
	mkUser(t, c, "prof@example.com", models.RoleEvaluator)
	off := mkUser(t, c, "gone@example.com")
	noErr(t, c.SetUserEnabled(off.ID, false))
	rows := []core.RosterRow{
		{Email: "Old@Example.com", FirstName: "Changed"},
		{Email: "new@example.com", FirstName: "Nia", LastName: "New"},
		{Email: "prof@example.com"},
		{Email: "gone@example.com"},
		{Email: "not an email"},
		{Email: "old@example.com"},
	}

	// Without leave to create accounts, unknown emails are refused.
	out, err := c.SyncCandidates(sc, s.ID, rows, false)
	noErr(t, err)
	want := []string{"registered", "refused", "refused", "refused", "refused", "refused"}
	for i, o := range out {
		if o.Outcome != want[i] {
			t.Fatalf("row %d: %+v", i, o)
		}
	}
	if out[1].Reason != "no account" || out[2].Reason != out[3].Reason || out[5].Reason != "listed twice" {
		t.Fatalf("reasons: %+v", out)
	}
	_, err = c.GetUserByEmail("new@example.com")
	wantCode(t, err, 404)

	// With it, the new one gets a candidate account; again changes nothing.
	out, err = c.SyncCandidates(sc, s.ID, rows, true)
	noErr(t, err)
	if out[0].Outcome != "already" || out[1].Outcome != "created" || out[2].Outcome != "refused" {
		t.Fatalf("with create: %+v", out)
	}
	nu, err := c.GetUserByEmail("new@example.com")
	noErr(t, err)
	if !nu.OnlyCandidate() || nu.FullName != "Nia New" || nu.PasswordHash != "" {
		t.Fatalf("new account: %+v", nu)
	}
	// The new account, and only it, is emailed a link to set its password,
	// first (it is urgent); everyone registered is told of the exam.
	var mails []models.OutboxMail
	_, _, err = c.ProcessOutbox(50, func(m models.OutboxMail) error { mails = append(mails, m); return nil })
	noErr(t, err)
	got := []string{}
	for _, m := range mails {
		kind := "registered"
		if strings.Contains(m.Body, "/set-password?token=") {
			kind = "invite"
		}
		got = append(got, kind+":"+m.Recipient)
	}
	if strings.Join(got, " ") != "invite:new@example.com registered:old@example.com registered:new@example.com" {
		t.Fatalf("mails: %v", got)
	}
	old, err := c.GetUserByEmail("old@example.com")
	noErr(t, err)
	if old.FirstName == "Changed" {
		t.Fatal("an existing account was changed")
	}
	out, err = c.SyncCandidates(sc, s.ID, rows[:2], true)
	noErr(t, err)
	if out[0].Outcome != "already" || out[1].Outcome != "already" {
		t.Fatalf("again: %+v", out)
	}
	if got := statuses(t, c, s.ID); len(got) != 2 {
		t.Fatalf("registered: %v", got)
	}

	// Allowed domains hold for new accounts.
	noErr(t, c.SaveSettings(models.Settings{AllowedEmailDomains: []string{"example.com"}}))
	out, err = c.SyncCandidates(sc, s.ID, []core.RosterRow{{Email: "x@elsewhere.org"}}, true)
	noErr(t, err)
	if out[0].Outcome != "refused" || !strings.Contains(out[0].Reason, "elsewhere.org") {
		t.Fatalf("domain: %+v", out)
	}

	// Not another team's schedule; only a token's scope may sync.
	_, err = c.SyncCandidates(core.TeamScope("Ops", 0), s.ID, rows, true)
	wantCode(t, err, 403)
	_, err = c.SyncCandidates(staff, s.ID, rows, true)
	wantCode(t, err, 403)
}
