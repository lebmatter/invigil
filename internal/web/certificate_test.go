package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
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

	// The certificate page: the holder and staff see it, locked down.
	path := "/certificate/" + id
	if r := e.guest.get(path); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest: %d", r.code)
	}
	for name, b := range map[string]*browser{"holder": e.cand, "manager": e.mgr} {
		r := b.get(path)
		wantPage(t, name, r, "Certificate of Achievement", id, "Finals")
		csp := r.hdr.Get("Content-Security-Policy")
		for _, want := range []string{"default-src 'none'", "sandbox", "form-action 'none'"} {
			if !strings.Contains(csp, want) {
				t.Errorf("%s: certificate CSP lacks %q: %s", name, want, csp)
			}
		}
		if strings.Contains(csp, "script-src") || strings.Contains(csp, "allow-scripts") {
			t.Errorf("%s: certificate page may run scripts: %s", name, csp)
		}
		if r.hdr.Get("Cache-Control") != "no-store" || r.hdr.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: certificate headers: %v", name, r.hdr)
		}
	}
	for name, b := range map[string]*browser{"another candidate": e.other, "partner": e.acme} {
		if r := b.get(path); r.code != 404 {
			t.Errorf("%s opens the certificate: %d", name, r.code)
		}
	}
	if r := e.cand.get("/certificate/CERT-NOPE"); r.code != 404 {
		t.Fatalf("unknown certificate: %d", r.code)
	}

	// Linked from the candidate's dashboard, and from the result page once
	// the score is published.
	wantPage(t, "dashboard", e.cand.get("/dashboard?tab=completed"), path)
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
	if len(tpls) != 1 || tpls[0].(map[string]any)["name"] != core.DefaultCertificateTemplate {
		t.Fatalf("templates: %v", tpls)
	}
	// Templates, like the rest of the admin API, are for admins only.
	body := map[string]any{"name": "Mine", "html_template": `<h1>{{ .StudentName }}</h1><script>alert(1)</script>`}
	for _, fn := range []string{"get_certificate_templates", "save_certificate_template", "preview_certificate_template", "delete_certificate_template"} {
		if r := e.mgr.ad(fn, body); r.code != 403 {
			t.Errorf("manager calls admin.%s: %d", fn, r.code)
		}
	}
	p := obj(t, must(t, e.admin.ad("preview_certificate_template", body)))
	if !strings.Contains(p["html"].(string), "<h1>Asha Example</h1>") {
		t.Fatalf("preview: %v", p)
	}
	if r := e.admin.ad("preview_certificate_template", map[string]any{"html_template": "{{ .Nope }}"}); r.code != 400 {
		t.Fatalf("preview of a broken template: %d", r.code)
	}
	saved := obj(t, must(t, e.admin.ad("save_certificate_template", body)))
	if saved["name"] != "Mine" {
		t.Fatalf("saved: %v", saved)
	}
	if r := e.admin.ad("delete_certificate_template", map[string]any{"name": core.DefaultCertificateTemplate}); r.code != 409 {
		t.Fatalf("deleting a template in use: %d", r.code)
	}

	// A template may carry a script tag; the page it makes cannot run it.
	if _, err := tdb.DB.Exec(`UPDATE exams SET certificate_template_id = 'Mine'`); err != nil {
		t.Fatal(err)
	}
	id := e.issue(t)
	r := e.cand.get("/certificate/" + id)
	wantPage(t, "scripted certificate", r, "<script>alert(1)</script>")
	if csp := r.hdr.Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'none'") || !strings.Contains(csp, "sandbox") ||
		strings.Contains(csp, "script-src") {
		t.Fatalf("a scripted certificate is not locked down: %s", csp)
	}
	must(t, e.admin.ad("delete_certificate_template", map[string]any{"name": core.DefaultCertificateTemplate}))

	// The admin page has the section; a manager is sent away from it.
	wantPage(t, "admin section", e.admin.get("/admin/certificates"), "Verification log", "Save template")
	if r := e.mgr.get("/admin/certificates"); r.code != 302 || r.hdr.Get("Location") != "/dashboard" {
		t.Errorf("manager opens the certificates section: %d", r.code)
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
