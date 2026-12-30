package core_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// certified is a schedule of an exam that issues certificates (valid two
// years), with one candidate who passed, one who failed and one who never
// sat it.
type certified struct {
	c            *core.Core
	mgr, admin   *models.User
	s            *models.Schedule
	passed       *models.User
	passedID     string
	failed       *models.User
	failedID     string
	stranger     *models.User
	passedMarker string
}

func newCertified(t *testing.T) *certified {
	t.Helper()
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	noErr(t, c.InstallDefaultCertificateTemplate())
	x := &certified{c: c, mgr: boss(t, c), admin: mkUser(t, c, "root@example.com", models.RoleAdmin)}
	e := paper(t, c, "Certified", func(in *core.ExamInput) {
		in.EnableCertification, in.Expiry = fb(true), fi(2)
		in.CertificateTemplate = sp(core.DefaultCertificateTemplate)
		in.ShowResult = sp(models.ShowAfterSubmission)
	})
	x.s = mkSchedule(t, c, "certified", e.ID, 1)
	clock.Advance(61 * time.Minute)

	// One right answer of two is the 50% pass mark.
	x.passed, x.passedID = sit(t, c, x.s.ID, "pass@example.com")
	_, err := c.EndExam(x.passed, x.passedID)
	noErr(t, err)
	// A name with markup in it, to see it printed as text.
	noErr(t, c.UpdateUserProfile(x.passed.ID, "<b>pass</b>", "Person"))
	x.passed, err = c.GetUser(x.passed.ID)
	noErr(t, err)
	x.failed, x.failedID = enrol(t, c, x.s.ID, "fail@example.com")
	_, err = c.StartExam(x.failed, x.failedID)
	noErr(t, err)
	_, err = c.EndExam(x.failed, x.failedID)
	noErr(t, err)
	enrol(t, c, x.s.ID, "absent@example.com")
	x.stranger = mkUser(t, c, "stranger@example.com")
	if got := sub(t, c, x.passedID).ResultStatus; got != models.ResultPassed {
		t.Fatalf("fixture: %s", got)
	}
	return x
}

func (x *certified) certOf(t *testing.T, submission string) string {
	t.Helper()
	list, _, err := x.c.QueryCertificates(x.mgr, "", core.Sort{}, 0, 0)
	noErr(t, err)
	for _, ct := range list {
		if ct.SubmissionID == submission {
			return ct.ID
		}
	}
	return ""
}

func TestIssueCertificates(t *testing.T) {
	x := newCertified(t)
	c := x.c

	res, err := c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	if res.Issued != 1 || res.Emailed != 1 {
		t.Fatalf("issued: %+v", res)
	}
	// Running it again gives nobody a second certificate.
	res, err = c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	if res.Issued != 0 {
		t.Fatalf("issued twice: %+v", res)
	}

	list, total, err := c.QueryCertificates(x.mgr, "", core.Sort{}, 0, 0)
	noErr(t, err)
	if total != 1 || list[0].SubmissionID != x.passedID || !strings.HasPrefix(list[0].ID, "CERT-") || len(list[0].ID) != 17 ||
		list[0].ExamTitle != "Certified" || list[0].EmailSentAt == nil || list[0].ExpiryDate == nil {
		t.Fatalf("certificates: %d %+v", total, list)
	}
	id := list[0].ID
	if got := list[0].ExpiryDate.Format("2006-01-02"); got != "2028-01-15" {
		t.Fatalf("expiry: %s", got)
	}
	if x.certOf(t, x.failedID) != "" {
		t.Fatal("a failed paper got a certificate")
	}
	for _, q := range []string{id, "certified", "pass"} {
		if _, n, err := c.QueryCertificates(x.mgr, q, core.Sort{}, 0, 0); err != nil || n != 1 {
			t.Errorf("search %q: %d %v", q, n, err)
		}
	}
	if _, n, _ := c.QueryCertificates(x.mgr, "nothing-like-this", core.Sort{}, 0, 0); n != 0 {
		t.Errorf("search matched %d", n)
	}

	// The mail carries the link.
	var mails []models.OutboxMail
	_, _, err = c.ProcessOutbox(10, func(m models.OutboxMail) error { mails = append(mails, m); return nil })
	noErr(t, err)
	found := false
	for _, m := range mails {
		found = found || strings.Contains(m.Body, "http://invigil.test/certificate/"+id)
	}
	if !found {
		t.Fatalf("no certificate mail among %d", len(mails))
	}
	noErr(t, c.ResendCertificate(x.mgr, id))
	wantCode(t, c.ResendCertificate(x.passed, id), 403)
	wantCode(t, c.ResendCertificate(x.mgr, "CERT-NOPE"), 404)

	// The result page and the dashboard link to it.
	r, err := c.Result(x.passed, x.passedID)
	noErr(t, err)
	if r.Certificate != id {
		t.Fatalf("result certificate: %q", r.Certificate)
	}
	d, err := c.CandidateDashboard(x.passed)
	noErr(t, err)
	if len(d.Past) != 1 || d.Past[0].Certificate != id {
		t.Fatalf("dashboard: %+v", d.Past)
	}
	r, err = c.Result(x.failed, x.failedID)
	noErr(t, err)
	if r.Certificate != "" {
		t.Fatal("certificate on a failed result")
	}
}

func TestIssueCertificatesNeedsSetup(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultCertificateTemplate())
	plain := paper(t, c, "Plain", nil)
	s := mkSchedule(t, c, "plain", plain.ID, 1)
	_, err := c.IssueCertificates(staff, s.ID)
	wantCode(t, err, 400)

	noTpl := paper(t, c, "No template", func(in *core.ExamInput) { in.EnableCertification = fb(true) })
	s2 := mkSchedule(t, c, "no-template", noTpl.ID, 1)
	_, err = c.IssueCertificates(staff, s2.ID)
	wantCode(t, err, 400)

	_, err = c.IssueCertificates(staff, "nope")
	wantCode(t, err, 404)
	// A partner cannot issue for a schedule that is not theirs.
	acme := mkPartner(t, c, "Acme")
	_, err = c.IssueCertificates(acme, s.ID)
	if code := core.ErrCode(err); code != 403 && code != 404 {
		t.Fatalf("partner issued for a staff schedule: %v", err)
	}
}

func TestCertificatePage(t *testing.T) {
	useFakeTypst(t, echoTypst)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()
	_, err := c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	id := x.certOf(t, x.passedID)

	for name, u := range map[string]*models.User{"holder": x.passed, "manager": x.mgr} {
		ct, err := c.ViewCertificate(u, id)
		noErr(t, err)
		if ct.ID != id || ct.ExamTitle != "Certified" || ct.CandidateName != "<b>pass</b> Person" {
			t.Errorf("%s: %+v", name, ct)
		}
		svg, err := c.CertificateImage(ctx, u, id)
		noErr(t, err)
		for _, want := range []string{id, `"completion_date":"15 Jan 2026"`, `"score":"50"`, `"total_marks":"2"`, `"site_name":"Invigil"`} {
			if !strings.Contains(string(svg), want) {
				t.Errorf("%s: certificate lacks %q", name, want)
			}
		}
	}
	// Someone else is not told the certificate exists.
	_, err = c.ViewCertificate(x.stranger, id)
	wantCode(t, err, 404)
	_, err = c.ViewCertificate(x.failed, id)
	wantCode(t, err, 404)
	_, err = c.ViewCertificate(nil, id)
	wantCode(t, err, 403)
	_, err = c.ViewCertificate(x.mgr, "CERT-NOPE")
	wantCode(t, err, 404)

	// The certificate keeps the values it was issued with.
	in := examIn("Renamed exam", row("Cat for Certified", 2, 1))
	in.PassPercentage, in.EnableCertification = ff(50), fb(true)
	in.CertificateTemplate = sp(core.DefaultCertificateTemplate)
	_, err = c.SaveExam(staff, x.s.ExamID, in)
	noErr(t, err)
	svg, err := c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if !strings.Contains(string(svg), `"exam_title":"Certified"`) || strings.Contains(string(svg), "Renamed exam") {
		t.Fatal("an issued certificate changed with its exam")
	}
}

func TestCertificateTemplates(t *testing.T) {
	// Templates are compiled by a typst that fails a source with BROKEN in
	// it, and otherwise writes the source back.
	useFakeTypst(t, `if grep -q BROKEN "$root/main.typ"; then echo 'main.typ:1:1: error: broken' >&2; exit 1; fi
printf '<svg>'; cat "$root/main.typ"`)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()

	// The stock templates come first, in their order.
	_, stockNames := core.StockCertificates()
	list, err := c.CertificateTemplates(x.mgr)
	noErr(t, err)
	if len(list) != len(stockNames) || list[0].ID != core.DefaultCertificateTemplate || list[0].ExamCount != 1 || !strings.Contains(list[0].Source, "json(\"data.json\")") {
		t.Fatalf("templates: %+v", list)
	}
	for i, n := range stockNames {
		if list[i].ID != n || !list[i].Stock {
			t.Errorf("template %d: %s (stock %v), want stock %s", i, list[i].ID, list[i].Stock, n)
		}
	}
	_, err = c.CertificateTemplates(x.passed)
	wantCode(t, err, 403)

	// Writing templates is for staff: a candidate cannot.
	const mine = "#let d = json(\"data.json\")\n= #d.student_name\n#d.exam_title #d.certificate_id\n"
	_, err = c.SaveCertificateTemplate(ctx, x.passed, "Mine", mine, true)
	wantCode(t, err, 403)
	_, err = c.PreviewCertificateTemplate(ctx, x.passed, mine, nil, "")
	wantCode(t, err, 403)
	_, err = c.CertificateTemplateImage(ctx, x.passed, core.DefaultCertificateTemplate)
	wantCode(t, err, 403)
	wantCode(t, c.DeleteCertificateTemplate(x.passed, "Modern Landscape"), 403)

	for name, tc := range map[string][2]string{
		"no name":       {" ", mine},
		"slash in name": {"a/b", mine},
		"empty":         {"Mine", "  "},
		"broken":        {"Mine", "BROKEN"},
		"too long":      {"Mine", strings.Repeat("x", 200_001)},
	} {
		_, err = c.SaveCertificateTemplate(ctx, x.admin, tc[0], tc[1], true)
		if core.ErrCode(err) != 400 {
			t.Errorf("save with %s: %v", name, err)
		}
	}
	// A manager writes templates too; a new one may not take a name in use.
	saved, err := c.SaveCertificateTemplate(ctx, x.mgr, "Mine", mine, true)
	noErr(t, err)
	if saved.ID != "Mine" || saved.Source != mine || saved.Stock {
		t.Fatalf("saved: %+v", saved)
	}
	_, err = c.SaveCertificateTemplate(ctx, x.admin, "Mine", mine+"\n", true)
	wantCode(t, err, 409)
	_, err = c.SaveCertificateTemplate(ctx, x.admin, "Mine", mine, false)
	noErr(t, err)
	p, err := c.PreviewCertificateTemplate(ctx, x.mgr, mine, nil, "")
	noErr(t, err)
	if !strings.HasPrefix(p.Image, "data:image/svg+xml;base64,") || len(p.Errors) != 0 {
		t.Fatalf("preview: %+v", p)
	}

	// The gallery's drawing of a saved template.
	svg, err := c.CertificateTemplateImage(ctx, x.mgr, "Mine")
	noErr(t, err)
	if string(svg) != "<svg>"+mine {
		t.Fatalf("gallery image: %.200s", svg)
	}
	_, err = c.CertificateTemplateImage(ctx, x.mgr, "Nope")
	wantCode(t, err, 404)

	// A template in use stays, and so do the stock ones; an unused one goes.
	wantCode(t, c.DeleteCertificateTemplate(x.admin, core.DefaultCertificateTemplate), 409)
	wantCode(t, c.DeleteCertificateTemplate(x.mgr, "Modern Landscape"), 409)
	wantCode(t, c.DeleteCertificateTemplate(x.admin, "Nope"), 404)
	noErr(t, c.DeleteCertificateTemplate(x.admin, "Mine"))

	// Certificates issued from a template follow its edits, and survive a
	// template that was broken afterwards.
	_, err = c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	id := x.certOf(t, x.passedID)
	_, err = c.SaveCertificateTemplate(ctx, x.admin, core.DefaultCertificateTemplate, "edited #1", false)
	noErr(t, err)
	svg, err = c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if string(svg) != "<svg>edited #1" {
		t.Fatalf("edited template not used: %.200s", svg)
	}
	_, err = tdb.DB.Exec(`UPDATE certificate_templates SET source = 'BROKEN'`)
	noErr(t, err)
	svg, err = c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if string(svg) != "<svg>"+core.DefaultCertificateSource() {
		t.Fatalf("no fallback for a broken template: %.200s", svg)
	}
	// The gallery has no drawing for a broken template.
	_, err = c.CertificateTemplateImage(ctx, x.mgr, core.DefaultCertificateTemplate)
	wantCode(t, err, 400)
}

// A template is drawn with sample values once; the gallery and the editor
// then get the same drawing until the source or the values change.
func TestSampleDrawingsAreKept(t *testing.T) {
	runs := filepath.Join(t.TempDir(), "runs")
	useFakeTypst(t, "echo run >> "+runs+"\nprintf '<svg>'; cat \"$root/main.typ\"")
	x := newCertified(t)
	ctx := context.Background()
	count := func() int {
		b, _ := os.ReadFile(runs)
		return strings.Count(string(b), "run")
	}
	for range 3 {
		p, err := x.c.PreviewCertificateTemplate(ctx, x.admin, "one", nil, "")
		noErr(t, err)
		if p.Image == "" {
			t.Fatalf("preview: %+v", p)
		}
	}
	_, err := x.c.CertificateTemplateImage(ctx, x.mgr, "Modern Landscape")
	noErr(t, err)
	_, err = x.c.CertificateTemplateImage(ctx, x.mgr, "Modern Landscape")
	noErr(t, err)
	if n := count(); n != 2 {
		t.Fatalf("typst ran %d times, want 2", n)
	}
	// A new site name is a new drawing.
	st, err := x.c.GetSettings()
	noErr(t, err)
	st.Site.Name = "Renamed"
	noErr(t, x.c.SaveSettings(st))
	_, err = x.c.PreviewCertificateTemplate(ctx, x.admin, "one", nil, "")
	noErr(t, err)
	if n := count(); n != 3 {
		t.Fatalf("typst ran %d times, want 3", n)
	}
}

func TestVerifyCertificate(t *testing.T) {
	x := newCertified(t)
	c := x.c
	_, err := c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	id := x.certOf(t, x.passedID)

	_, err = c.VerifyCertificate(nil, id, "10.0.0.1")
	wantCode(t, err, 403)
	for _, bad := range []string{"", "  ", strings.Repeat("A", 65)} {
		_, err = c.VerifyCertificate(x.stranger, bad, "10.0.0.1")
		wantCode(t, err, 400)
	}

	// Anyone signed in can verify; case and spaces do not matter.
	v, err := c.VerifyCertificate(x.stranger, " "+strings.ToLower(id)+" ", "10.0.0.1")
	noErr(t, err)
	if !v.Found || v.ID != id || v.CandidateName != x.passed.FullName || v.ExamTitle != "Certified" ||
		v.IssueDate != "15 Jan 2026" || v.ExpiryDate != "15 Jan 2028" || v.IsExpired {
		t.Fatalf("valid: %+v", v)
	}
	v, err = c.VerifyCertificate(x.stranger, "CERT-NOPE", "10.0.0.1")
	noErr(t, err)
	if v.Found || v.Error == "" || v.CandidateName != "" {
		t.Fatalf("unknown: %+v", v)
	}
	// Two years and a day on, it has expired.
	clock.Advance(2*366*24*time.Hour + 24*time.Hour)
	v, err = c.VerifyCertificate(x.stranger, id, "10.0.0.2")
	noErr(t, err)
	if !v.Found || !v.IsExpired {
		t.Fatalf("expired: %+v", v)
	}

	logs, total, err := c.CertificateVerifications(x.mgr, core.VerificationFilter{}, 0, 0)
	noErr(t, err)
	if total != 3 || logs[0].Result != core.VerifyExpired || logs[0].IPAddress != "10.0.0.2" ||
		logs[0].VerifiedBy != "stranger@example.com" || logs[1].Result != core.VerifyNotFound || logs[2].Result != core.VerifyValid {
		t.Fatalf("log: %d %+v", total, logs)
	}
	// One certificate's checks, by its id exactly.
	logs, total, err = c.CertificateVerifications(x.mgr, core.VerificationFilter{Certificate: id}, 0, 0)
	noErr(t, err)
	if total != 2 || logs[0].CertificateID != id || logs[1].CertificateID != id {
		t.Fatalf("one certificate's log: %d %+v", total, logs)
	}
	ct, err := c.GetCertificate(x.mgr, id)
	noErr(t, err)
	if ct.ID != id {
		t.Fatalf("get: %+v", ct)
	}
	_, err = c.GetCertificate(x.mgr, "CERT-NOPE")
	wantCode(t, err, 404)
	_, err = c.GetCertificate(x.stranger, id)
	wantCode(t, err, 403)
	_, _, err = c.CertificateVerifications(x.stranger, core.VerificationFilter{}, 0, 0)
	wantCode(t, err, 403)
	_, _, err = c.QueryCertificates(x.stranger, "", core.Sort{}, 0, 0)
	wantCode(t, err, 403)

	// Guessing ids in bulk is cut off.
	var last error
	for i := 0; i < 25; i++ {
		_, last = c.VerifyCertificate(x.failed, "CERT-GUESS", "10.0.0.3")
	}
	wantCode(t, last, 429)
}

// An unedited earlier version of the stock template is brought up to date
// on install; an edited one is left alone.
func TestInstallDefaultCertificateTemplateUpgrades(t *testing.T) {
	c := setup(t)
	stored := func(id string) string {
		var src string
		noErr(t, tdb.DB.Get(&src, `SELECT source FROM certificate_templates WHERE id = $1`, id))
		return src
	}
	set := func(id, src string) {
		_, err := tdb.DB.Exec(`INSERT INTO certificate_templates (id, source) VALUES ($1, $2)
			ON CONFLICT (id) DO UPDATE SET source = EXCLUDED.source`, id, src)
		noErr(t, err)
	}
	old := "// old stock"
	sum := sha256.Sum256([]byte(old))
	t.Cleanup(core.SetOldDefaultCertificates([]string{hex.EncodeToString(sum[:])}))

	noErr(t, c.InstallDefaultCertificateTemplate())
	stock, _ := core.StockCertificates()
	for name, src := range stock {
		if stored(name) != src {
			t.Fatalf("the stock template %s was not installed", name)
		}
	}
	set(core.DefaultCertificateTemplate, old)
	noErr(t, c.InstallDefaultCertificateTemplate())
	if stored(core.DefaultCertificateTemplate) != core.DefaultCertificateSource() {
		t.Fatal("an unedited earlier stock template was not replaced")
	}
	set(core.DefaultCertificateTemplate, "// edited")
	noErr(t, c.InstallDefaultCertificateTemplate())
	if stored(core.DefaultCertificateTemplate) != "// edited" {
		t.Fatal("an edited template was replaced")
	}

	// An HTML template, from before Typst, becomes the stock template with
	// the HTML kept below it as a comment; a second run leaves it so.
	set("Old HTML", "\n  <html><body>\n<h1>{{ .StudentName }}</h1>\n</body></html>\n")
	noErr(t, c.InstallDefaultCertificateTemplate())
	got := stored("Old HTML")
	if !strings.HasPrefix(got, "// This template was HTML") || !strings.Contains(got, core.DefaultCertificateSource()) ||
		!strings.HasSuffix(got, "// The old HTML template:\n// \n//   <html><body>\n// <h1>{{ .StudentName }}</h1>\n// </body></html>\n") {
		t.Fatalf("converted: %q", got)
	}
	noErr(t, c.InstallDefaultCertificateTemplate())
	if stored("Old HTML") != got {
		t.Fatal("a converted template was converted again")
	}
}
