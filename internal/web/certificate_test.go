package web_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

// certEnv is a sitting whose exam issues certificates and whose candidate
// has passed.
type certEnv struct {
	*sitting
	admin *browser
}

func newCertEnv(t *testing.T) *certEnv {
	t.Helper()
	s := newSitting(t)
	if err := s.core.InstallDefaultCertificateTemplate(); err != nil {
		t.Fatal(err)
	}
	if _, err := tdb.DB.Exec(`UPDATE exams SET enable_certification = TRUE, expiry = 1, certificate_template_id = $1`,
		core.DefaultCertificateTemplate); err != nil {
		t.Fatal(err)
	}
	s.user("root@example.com", pw, models.RoleAdmin)
	clock.Advance(61 * time.Minute)
	me := map[string]any{"exam_submission": s.sub}
	must(t, s.cand.sub("start_exam", me))
	q := obj(t, must(t, s.cand.sub("get_question", map[string]any{"exam_submission": s.sub, "qsno": 1})))
	must(t, s.cand.sub("submit_question_response", map[string]any{
		"exam_submission": s.sub, "qs_name": q["name"], "answer": "1", "markdflater": 0}))
	must(t, s.cand.sub("end_exam", me))
	return &certEnv{sitting: s, admin: s.login("root@example.com", pw)}
}

func (e *certEnv) issue(t *testing.T) string {
	t.Helper()
	res := obj(t, must(t, e.adm().ad("send_certificates", map[string]any{"schedule": e.sched})))
	if res["issued"] != float64(1) || res["emailed"] != float64(1) {
		t.Fatalf("issued: %v", res)
	}
	list := obj(t, must(t, e.adm().ad("get_certificates", map[string]any{})))
	rows := arr(t, list["certificates"])
	if list["total"] != float64(1) || len(rows) != 1 {
		t.Fatalf("certificates: %v", list)
	}
	return rows[0].(map[string]any)["name"].(string)
}

func TestCertificateIssueAndView(t *testing.T) {
	e := newCertEnv(t)

	// Issuing and the lists are for admins.
	for name, b := range map[string]*browser{"candidate": e.cand, "partner": e.acme, "proctor": e.proctor, "manager": e.mgr} {
		for _, fn := range []string{"send_certificates", "get_certificates", "resend_certificate", "get_certificate_verifications",
			"get_certificate_templates", "save_certificate_template", "preview_certificate_template", "delete_certificate_template"} {
			if r := b.ad(fn, map[string]any{"schedule": e.sched}); r.code != 403 {
				t.Errorf("%s calls admin.%s: %d", name, fn, r.code)
			}
		}
	}
	id := e.issue(t)
	if again := obj(t, must(t, e.adm().ad("send_certificates", map[string]any{"schedule": e.sched}))); again["issued"] != float64(0) {
		t.Fatalf("issued twice: %v", again)
	}
	if r := e.adm().ad("send_certificates", map[string]any{"schedule": "nope"}); r.code != 404 {
		t.Fatalf("unknown schedule: %d", r.code)
	}

	// The certificate page: the holder and staff see it, with its drawing
	// and the PDF, both locked down.
	path := "/certificate/" + id
	for _, p := range []string{path, path + "/image.svg", path + "/certificate.pdf"} {
		if r := e.guest.get(p); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
			t.Fatalf("guest opens %s: %d", p, r.code)
		}
	}
	for name, b := range map[string]*browser{"holder": e.cand, "manager": e.mgr} {
		wantPage(t, name, b.get(path), id, "Finals", path+"/image.svg", path+"/certificate.pdf", "Download PDF")
		if testutil.Typst() == "" {
			continue
		}
		for p, typ := range map[string]string{path + "/image.svg": "image/svg+xml", path + "/certificate.pdf": "application/pdf"} {
			r := b.get(p)
			if r.code != 200 || r.hdr.Get("Content-Type") != typ {
				t.Fatalf("%s: %s: %d %s", name, p, r.code, r.hdr.Get("Content-Type"))
			}
			csp := r.hdr.Get("Content-Security-Policy")
			for _, want := range []string{"default-src 'none'", "sandbox"} {
				if !strings.Contains(csp, want) {
					t.Errorf("%s: %s CSP lacks %q: %s", name, p, want, csp)
				}
			}
			if strings.Contains(csp, "script-src") || r.hdr.Get("X-Content-Type-Options") != "nosniff" ||
				r.hdr.Get("Cache-Control") != "private, max-age=300" {
				t.Errorf("%s: %s headers: %v", name, p, r.hdr)
			}
		}
		if cd := b.get(path + "/certificate.pdf").hdr.Get("Content-Disposition"); cd != `attachment; filename="certificate-`+id+`.pdf"` {
			t.Errorf("%s: pdf disposition: %s", name, cd)
		}
	}
	for name, b := range map[string]*browser{"another candidate": e.other, "partner": e.acme} {
		for _, p := range []string{path, path + "/image.svg", path + "/certificate.pdf"} {
			if r := b.get(p); r.code != 404 {
				t.Errorf("%s opens %s: %d", name, p, r.code)
			}
		}
	}
	if r := e.cand.get("/certificate/CERT-NOPE"); r.code != 404 {
		t.Fatalf("unknown certificate: %d", r.code)
	}

	// Linked from the candidate's dashboard, and from the result page once
	// the score is published.
	wantPage(t, "dashboard", e.cand.get("/my-exams"), path)
	clock.Advance(2 * time.Hour)
	wantPage(t, "result", e.cand.get("/exam/"+e.sub), "Score Card", path)

	must(t, e.adm().ad("resend_certificate", map[string]any{"certificate": id}))
	if r := e.adm().ad("resend_certificate", map[string]any{"certificate": "CERT-NOPE"}); r.code != 404 {
		t.Fatalf("resend of an unknown certificate: %d", r.code)
	}
	var mails int
	if err := tdb.Get(&mails, `SELECT COUNT(*) FROM email_outbox WHERE recipient = 'cand@example.com' AND body LIKE '%/certificate/%'`); err != nil || mails != 2 {
		t.Fatalf("certificate mails: %d %v", mails, err)
	}
}

func TestCertificateTemplatesAPI(t *testing.T) {
	e := newCertEnv(t)

	tpls := arr(t, must(t, e.adm().ad("get_certificate_templates", map[string]any{})))
	if len(tpls) != 3 || tpls[0].(map[string]any)["name"] != core.DefaultCertificateTemplate || tpls[0].(map[string]any)["stock"] != true {
		t.Fatalf("templates: %v", tpls)
	}
	// The admin API is for admins only; managers have the same calls in
	// the studio, and partners and candidates have neither.
	body := map[string]any{"name": "Mine", "template": "#let d = json(\"data.json\")\n= #d.student_name\n", "new": true}
	for _, fn := range []string{"get_certificate_templates", "save_certificate_template", "preview_certificate_template", "delete_certificate_template"} {
		if r := e.mgr.ad(fn, body); r.code != 403 {
			t.Errorf("manager calls admin.%s: %d", fn, r.code)
		}
		for name, b := range map[string]*browser{"partner": e.acme, "candidate": e.cand} {
			if r := b.st(fn, body); r.code != 403 {
				t.Errorf("%s calls studio.%s: %d", name, fn, r.code)
			}
		}
	}
	if got := arr(t, must(t, e.mgr.st("get_certificate_templates", map[string]any{}))); len(got) != 3 {
		t.Fatalf("studio templates: %v", got)
	}
	// The sample data.json, for the editor and the viewer.
	if s := obj(t, must(t, e.mgr.st("get_certificate_sample", map[string]any{}))); s["student_name"] != "Asha Example" {
		t.Fatalf("sample: %v", s)
	}
	for name, b := range map[string]*browser{"partner": e.acme, "candidate": e.cand} {
		if r := b.st("get_certificate_sample", map[string]any{}); r.code != 403 {
			t.Errorf("%s gets the sample: %d", name, r.code)
		}
	}
	// Values for a preview must be text.
	for _, bad := range []any{map[string]any{"score": 85}, []string{"x"}, "nope"} {
		if r := e.mgr.st("preview_certificate_template", map[string]any{"template": "x", "data": bad}); r.code != 400 {
			t.Errorf("preview with data %v: %d %s", bad, r.code, r.body)
		}
	}
	for name, b := range map[string]*browser{"partner": e.acme, "candidate": e.cand} {
		if r := b.get("/studio/certificate-template.svg?name=" + url.QueryEscape(core.DefaultCertificateTemplate)); r.code != 403 && r.code != 302 {
			t.Errorf("%s gets a template drawing: %d", name, r.code)
		}
	}
	if testutil.Typst() != "" {
		p := obj(t, must(t, e.admin.ad("preview_certificate_template", body)))
		if !strings.HasPrefix(p["image"].(string), "data:image/svg+xml;base64,") || len(arr(t, p["errors"])) != 0 {
			t.Fatalf("preview: %v", p)
		}
		// A broken template is a preview with errors in it, not a failure.
		p = obj(t, must(t, e.admin.ad("preview_certificate_template", map[string]any{"template": "#let d = json(\"data.json\")\n#d.nope"})))
		errs := arr(t, p["errors"])
		if p["image"] != "" || len(errs) != 1 || errs[0].(map[string]any)["line"] != float64(2) {
			t.Fatalf("preview of a broken template: %v", p)
		}
		if r := e.admin.ad("save_certificate_template", map[string]any{"name": "Broken", "template": "#foo("}); r.code != 400 {
			t.Fatalf("save of a broken template: %d", r.code)
		}
		// A manager saves one from the studio; a second new one by that
		// name is refused.
		saved := obj(t, must(t, e.mgr.st("save_certificate_template", body)))
		if saved["name"] != "Mine" || saved["template"] != strings.TrimSpace(body["template"].(string)) || saved["stock"] != false {
			t.Fatalf("saved: %v", saved)
		}
		if r := e.admin.ad("save_certificate_template", body); r.code != 409 {
			t.Fatalf("a second new template by one name: %d", r.code)
		}
		// The gallery's drawing.
		r := e.mgr.get("/studio/certificate-template.svg?name=Mine&v=1")
		if r.code != 200 || !strings.HasPrefix(r.body, "<svg") || r.hdr.Get("Content-Type") != "image/svg+xml" ||
			!strings.Contains(r.hdr.Get("Content-Security-Policy"), "sandbox") {
			t.Fatalf("template drawing: %d %s %.80s", r.code, r.hdr, r.body)
		}
		if r := e.mgr.get("/studio/certificate-template.svg?name=Nope"); r.code != 404 {
			t.Fatalf("drawing of no template: %d", r.code)
		}
		must(t, e.mgr.st("delete_certificate_template", map[string]any{"name": "Mine"}))
	}
	if r := e.admin.ad("delete_certificate_template", map[string]any{"name": core.DefaultCertificateTemplate}); r.code != 409 {
		t.Fatalf("deleting a template in use: %d", r.code)
	}
	if _, err := tdb.DB.Exec(`UPDATE exams SET certificate_template_id = NULL`); err != nil {
		t.Fatal(err)
	}
	// The stock templates stay even when no exam uses them.
	if r := e.admin.ad("delete_certificate_template", map[string]any{"name": core.DefaultCertificateTemplate}); r.code != 409 {
		t.Fatalf("deleting a stock template: %d", r.code)
	}

	// The admin page has the sections; a manager is sent away from them.
	wantPage(t, "admin section", e.admin.get("/admin/certificates"), "Verification log", "/admin/certificate-templates")
	wantPage(t, "admin templates", e.admin.get("/admin/certificate-templates"), "Certificate templates", "data-record-save", "Make a copy")
	for _, path := range []string{"/admin/certificates", "/admin/certificate-templates"} {
		if r := e.mgr.get(path); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
			t.Errorf("manager opens %s: %d", path, r.code)
		}
	}
	// The studio has a certificates tab for staff; a partner is sent to
	// the overview.
	wantPage(t, "studio certificates", e.mgr.get("/studio/certificates"), "certStudioApp()", "cert-editor.js", "/studio/certificates")
	if r := e.mgr.get("/studio/exams"); !strings.Contains(r.body, "/studio/certificates") {
		t.Error("the studio's tabs have no Certificates for a manager")
	}
	if r := e.acme.get("/studio/certificates"); r.code != 302 || r.hdr.Get("Location") != "/studio" {
		t.Errorf("partner opens the studio's certificates: %d %s", r.code, r.hdr.Get("Location"))
	}
	if r := e.acme.get("/studio/exams"); strings.Contains(r.body, "/studio/certificates") || strings.Contains(r.body, "cert-studio.js") {
		t.Error("a partner sees the studio's Certificates")
	}
	// The overview has a Certificates card for staff, with the count.
	wantPage(t, "overview", e.mgr.get("/studio"), `class="feature-card tint-sky" href="/studio/certificates"`, "3 templates")
	if r := e.acme.get("/studio"); strings.Contains(r.body, `href="/studio/certificates"`) {
		t.Error("a partner's overview has the Certificates card")
	}
}

func TestVerifyCertificatePage(t *testing.T) {
	e := newCertEnv(t)
	id := e.issue(t)

	// A guest gets the invitation to log in, and no form.
	r := e.guest.get("/verify-certificate")
	wantPage(t, "guest", r, "Log in to Verify", "/login?redirect-to=/verify-certificate")
	wantNot(t, "guest", r, "verify-form", "verify-certificate.js")
	if r := e.guest.post("/api/certificate/verify_certificate", map[string]any{"cert_id": id}); r.code != 401 {
		t.Fatalf("guest verifies: %d", r.code)
	}

	r = e.other.get("/verify-certificate?id=" + id)
	wantPage(t, "signed in", r, "verify-form", "/static/js/verify-certificate.js", `value="`+id+`"`)
	// The id from the link is text in the page.
	r = e.other.get(`/verify-certificate?id="><script>alert(1)</script>`)
	wantNot(t, "hostile id", r, "<script>alert(1)</script>")

	v := obj(t, must(t, e.other.post("/api/certificate/verify_certificate", map[string]any{"cert_id": strings.ToLower(id)})))
	if v["found"] != true || v["id"] != id || v["exam_title"] != "Finals" || v["is_expired"] != false || v["candidate_name"] == "" {
		t.Fatalf("valid: %v", v)
	}
	// Only what the certificate itself shows: no email address.
	if strings.Contains(e.other.post("/api/certificate/verify_certificate", map[string]any{"cert_id": id}).body, "cand@example.com") {
		t.Fatal("verification gives away the holder's email")
	}
	v = obj(t, must(t, e.other.post("/api/certificate/verify_certificate", map[string]any{"cert_id": "CERT-NOPE"})))
	if v["found"] != false || v["error"] == "" {
		t.Fatalf("unknown: %v", v)
	}
	if r := e.other.post("/api/certificate/verify_certificate", map[string]any{"cert_id": " "}); r.code != 400 {
		t.Fatalf("empty id: %d", r.code)
	}

	log := obj(t, must(t, e.adm().ad("get_certificate_verifications", map[string]any{})))
	rows := arr(t, log["verifications"])
	if log["total"] != float64(3) || rows[0].(map[string]any)["result"] != "Not Found" ||
		rows[0].(map[string]any)["verified_by"] != "other@example.com" {
		t.Fatalf("log: %v", log)
	}

	js := e.guest.get("/static/js/verify-certificate.js").body
	if !strings.Contains(js, "certificate.verify_certificate") || strings.Contains(js, "/api/method/") {
		t.Fatal("verify-certificate.js calls the wrong API")
	}
}
