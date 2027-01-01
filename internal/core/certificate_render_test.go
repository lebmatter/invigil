package core_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

// useFakeTypst makes the Cores set up in this test run a shell script in
// place of typst. The script gets typst's arguments; $root is the run's
// folder.
func useFakeTypst(t *testing.T, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "typst")
	body := "#!/bin/sh\nwhile [ $# -gt 0 ]; do case $1 in --root) root=$2; shift;; --format) format=$2; shift;; esac; shift; done\n" + script + "\n"
	noErr(t, os.WriteFile(path, []byte(body), 0o700))
	typst = path
	t.Cleanup(func() { typst = testutil.Typst() })
}

// echoTypst writes what it was given: the format, the files of the run and
// data.json, after a header that passes for the format asked for.
const echoTypst = `case $format in pdf) printf '%%PDF-1.7\n';; *) printf '<svg>';; esac
echo "format=$format"; ls "$root"; cat "$root/data.json"; env`

func TestCertificateInputs(t *testing.T) {
	t.Setenv("INVIGIL_DB__PASSWORD", "not-for-typst")
	useFakeTypst(t, echoTypst)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()
	id, _ := certificateMail(t, x)

	svg, err := c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	out := string(svg)
	for _, want := range []string{"<svg>", "format=svg", "main.typ", "data.json",
		`"certificate_id":"` + id + `"`, `"exam_title":"Certified"`, `"score":"50"`, `"marks_obtained":"1"`, `"total_marks":"2"`,
		`"student_name":"\u003cb\u003epass\u003c/b\u003e Person"`, `"site_name":"Invigil"`, `"partner_logo":""`, `"site_logo":""`,
		`"verify_url":"http://invigil.test/verify-certificate?id=` + id + `"`, "HTTPS_PROXY=http://127.0.0.1:9"} {
		if !strings.Contains(out, want) {
			t.Errorf("typst was not given %s:\n%s", want, out)
		}
	}
	// Typst gets none of the site's settings.
	if strings.Contains(out, "INVIGIL_") || strings.Contains(out, "not-for-typst") {
		t.Fatal("typst was given the site's settings")
	}
	pdf, err := c.CertificatePDF(ctx, x.mgr, id)
	noErr(t, err)
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) || !bytes.Contains(pdf, []byte("format=pdf")) {
		t.Fatalf("pdf: %.100s", pdf)
	}

	// Only those who may see the certificate get it drawn.
	_, err = c.CertificateImage(ctx, x.stranger, id)
	wantCode(t, err, 404)
	_, err = c.CertificatePDF(ctx, nil, id)
	wantCode(t, err, 403)
	_, err = c.CertificateImage(ctx, x.passed, "CERT-NOPE")
	wantCode(t, err, 404)

	// The site's logo goes in as a file next to the template.
	logo, err := c.SaveUpload(0, pngBytes)
	noErr(t, err)
	st, err := c.GetSettings()
	noErr(t, err)
	st.Site.Logo = logo
	noErr(t, c.SaveSettings(st))
	svg, err = c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if !strings.Contains(string(svg), "site-logo.png") || !strings.Contains(string(svg), `"site_logo":"site-logo.png"`) {
		t.Fatalf("no site logo: %s", svg)
	}
}

func TestCertificateMailAttachment(t *testing.T) {
	useFakeTypst(t, echoTypst)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()
	id, mail := certificateMail(t, x)

	files, err := c.MailAttachments(ctx, mail)
	noErr(t, err)
	if len(files) != 1 || files[0].Name != "certificate-"+id+".pdf" || files[0].ContentType != "application/pdf" ||
		!bytes.HasPrefix(files[0].Data, []byte("%PDF-")) {
		t.Fatalf("attachments: %+v", files)
	}
	// Other mail has nothing attached.
	if files, err := c.MailAttachments(ctx, models.OutboxMail{Recipient: "x@example.com"}); err != nil || files != nil {
		t.Fatalf("attachments of an ordinary mail: %v %v", files, err)
	}
	// A resent certificate is a certificate mail too.
	noErr(t, c.ResendCertificate(x.mgr, id))
	var again []models.OutboxMail
	_, _, err = c.ProcessOutbox(20, func(m models.OutboxMail) error { again = append(again, m); return nil })
	noErr(t, err)
	if len(again) != 1 || again[0].CertificateID == nil || *again[0].CertificateID != id {
		t.Fatalf("resent mail: %+v", again)
	}
}

// certificateMail issues the certificates and returns the passed candidate's
// certificate and the mail that carries it.
func certificateMail(t *testing.T, x *certified) (string, models.OutboxMail) {
	t.Helper()
	_, err := x.c.IssueCertificates(staff, x.s.ID)
	noErr(t, err)
	id := x.certOf(t, x.passedID)
	var mails []models.OutboxMail
	_, _, err = x.c.ProcessOutbox(20, func(m models.OutboxMail) error { mails = append(mails, m); return nil })
	noErr(t, err)
	for _, m := range mails {
		if m.CertificateID != nil && *m.CertificateID == id {
			return id, m
		}
	}
	t.Fatalf("no mail for certificate %s among %d", id, len(mails))
	return "", models.OutboxMail{}
}

func TestTypstFailures(t *testing.T) {
	for name, tc := range map[string]struct{ script, want string }{
		"crashes":   {`echo "segfault" >&2; exit 139`, "segfault"},
		"too large": {`head -c 11000000 /dev/zero`, "larger than 10 MB"},
	} {
		t.Run(name, func(t *testing.T) {
			useFakeTypst(t, tc.script)
			x := newCertified(t)
			id, mail := certificateMail(t, x)
			if _, err := x.c.CertificateImage(context.Background(), x.passed, id); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want one about %q", err, tc.want)
			}
			if files, err := x.c.MailAttachments(context.Background(), mail); err == nil || files != nil {
				t.Fatalf("attachments from a failing typst: %v %v", files, err)
			}
		})
	}

	// A typst that is not there.
	typst = filepath.Join(t.TempDir(), "no-such-typst")
	t.Cleanup(func() { typst = testutil.Typst() })
	x := newCertified(t)
	id, _ := certificateMail(t, x)
	if _, err := x.c.CertificatePDF(context.Background(), x.passed, id); err == nil {
		t.Fatal("a missing typst drew a certificate")
	}
}

// Diagnostics in Typst's short format become errors and warnings with
// places in the template; places elsewhere are named in the message.
func TestTypstDiagnostics(t *testing.T) {
	useFakeTypst(t, `cat >&2 <<'EOF'
main.typ:3:12: warning: unknown font family: georgia
main.typ:7:4: error: unclosed delimiter
hint: add a closing parenthesis
data.json:1:1: error: failed to parse JSON
error: failed to load file
EOF
exit 1`)
	x := newCertified(t)
	p, err := x.c.PreviewCertificateTemplate(context.Background(), x.admin, "#foo(", nil, "")
	noErr(t, err)
	if p.Image != "" || len(p.Errors) != 3 || len(p.Warnings) != 1 {
		t.Fatalf("preview: %+v", p)
	}
	want := []core.Diagnostic{
		{Severity: "error", Line: 7, Column: 4, Message: "unclosed delimiter (add a closing parenthesis)"},
		{Severity: "error", Message: "data.json: failed to parse JSON"},
		{Severity: "error", Message: "failed to load file"},
	}
	for i, d := range want {
		if p.Errors[i] != d {
			t.Errorf("error %d: %+v, want %+v", i, p.Errors[i], d)
		}
	}
	if w := p.Warnings[0]; w.Line != 3 || w.Column != 12 || w.Message != "unknown font family: georgia" {
		t.Errorf("warning: %+v", w)
	}
	_, err = x.c.SaveCertificateTemplate(context.Background(), x.admin, "Broken", "#foo(", true)
	if core.ErrCode(err) != 400 || !strings.Contains(err.Error(), "Line 7, column 4: unclosed delimiter") {
		t.Fatalf("save of a broken template: %v", err)
	}
}

// Without typst, certificates are issued and mailed as a link alone.
func TestTypstOff(t *testing.T) {
	typst = ""
	t.Cleanup(func() { typst = testutil.Typst() })
	x := newCertified(t)
	if x.c.TypstEnabled() {
		t.Fatal("typst is on")
	}
	id, mail := certificateMail(t, x)
	_, err := x.c.CertificateImage(context.Background(), x.passed, id)
	wantCode(t, err, 503)
	_, err = x.c.PreviewCertificateTemplate(context.Background(), x.admin, "hi", nil, "")
	wantCode(t, err, 503)
	if files, err := x.c.MailAttachments(context.Background(), mail); err != nil || files != nil {
		t.Fatalf("attachments without typst: %v %v", files, err)
	}
	// Deleting the certificate leaves its mail in the queue, as a plain one.
	_, err = tdb.DB.Exec(`DELETE FROM certificates WHERE id = $1`, id)
	noErr(t, err)
	got, err := x.c.GetOutboxMail(mail.ID)
	noErr(t, err)
	if got.CertificateID != nil {
		t.Fatal("a mail still points at a deleted certificate")
	}
}

// With the real typst: the stock template draws, broken templates report
// where, and a template can reach neither the network nor other files.
func TestTypstCompiles(t *testing.T) {
	testutil.NeedTypst(t)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()

	id, mail := certificateMail(t, x)
	svg, err := c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if !bytes.HasPrefix(svg, []byte("<svg")) {
		t.Fatalf("not an SVG: %.100s", svg)
	}
	files, err := c.MailAttachments(ctx, mail)
	noErr(t, err)
	if len(files) != 1 || !bytes.HasPrefix(files[0].Data, []byte("%PDF-")) {
		t.Fatalf("attachment: %+v", files)
	}

	// Every stock template compiles cleanly, with logos and a partner too,
	// and for a training, which has no score: that is not printed.
	stock, _ := core.StockCertificates()
	for name, src := range stock {
		p, err := c.PreviewCertificateTemplate(ctx, x.admin, src, nil, "")
		noErr(t, err)
		if p.Image == "" || len(p.Errors) != 0 || len(p.Warnings) != 0 {
			t.Errorf("preview of %s: %+v", name, p)
		}
		tp, err := c.PreviewCertificateTemplate(ctx, x.admin, src, map[string]string{"kind": "training", "score": "",
			"marks_obtained": "", "total_marks": "", "exam_duration": ""}, "")
		noErr(t, err)
		if tp.Image == "" || len(tp.Errors) != 0 || len(tp.Warnings) != 0 || tp.Image == p.Image {
			t.Errorf("preview of %s for a training: %+v", name, tp.Errors)
		}
	}
	var good bytes.Buffer
	noErr(t, png.Encode(&good, image.NewRGBA(image.Rect(0, 0, 40, 20))))
	logo, err := c.SaveUpload(0, good.Bytes())
	noErr(t, err)
	st, err := c.GetSettings()
	noErr(t, err)
	st.Site.Logo = logo
	noErr(t, c.SaveSettings(st))
	for name, src := range stock {
		p, err := c.PreviewCertificateTemplate(ctx, x.admin, src, nil, "")
		noErr(t, err)
		if p.Image == "" || len(p.Errors) != 0 || len(p.Warnings) != 0 {
			t.Errorf("preview of %s with a logo: %+v", name, p)
		}
	}

	// A logo Typst cannot read is left out, with a warning, and the
	// certificate is still drawn.
	bad, err := c.SaveUpload(0, pngBytes)
	noErr(t, err)
	st.Site.Logo = bad
	noErr(t, c.SaveSettings(st))
	p, err := c.PreviewCertificateTemplate(ctx, x.admin, core.DefaultCertificateSource(), nil, "")
	noErr(t, err)
	if p.Image == "" || len(p.Errors) != 0 || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0].Message, "A logo could not be read") {
		t.Fatalf("preview with a damaged logo: %+v", p)
	}
	svg, err = c.CertificateImage(ctx, x.passed, id)
	noErr(t, err)
	if !bytes.HasPrefix(svg, []byte("<svg")) {
		t.Fatalf("certificate with a damaged logo: %.100s", svg)
	}
	st.Site.Logo = logo
	noErr(t, c.SaveSettings(st))

	p, err = c.PreviewCertificateTemplate(ctx, x.admin, core.DefaultCertificateSource(), nil, "")
	noErr(t, err)
	img, ok := strings.CutPrefix(p.Image, "data:image/svg+xml;base64,")
	if !ok || len(p.Errors) != 0 || len(p.Warnings) != 0 {
		t.Fatalf("preview of the stock template: %+v", p)
	}
	if b, err := base64.StdEncoding.DecodeString(img); err != nil || !bytes.HasPrefix(b, []byte("<svg")) {
		t.Fatalf("preview image: %v", err)
	}

	for name, tc := range map[string]struct {
		source string
		line   int
		want   string
	}{
		"syntax":         {"#let d = json(\"data.json\")\n\n#text(d.student_name", 3, "unclosed delimiter"},
		"unknown field":  {"#let d = json(\"data.json\")\n#d.password", 2, "dictionary does not contain key"},
		"package":        {"#import \"@preview/tablex:0.0.9\": tablex\n", 1, "failed to download package"},
		"file elsewhere": {"#read(\"/etc/passwd\")", 1, "file not found"},
		"file above":     {"#read(\"../../etc/passwd\")", 1, "would escape the project root"},
	} {
		p, err := c.PreviewCertificateTemplate(ctx, x.admin, tc.source, nil, "")
		noErr(t, err)
		if p.Image != "" || len(p.Errors) == 0 || p.Errors[0].Line != tc.line || !strings.Contains(p.Errors[0].Message, tc.want) {
			t.Errorf("%s: %+v", name, p)
		}
	}
	p, err = c.PreviewCertificateTemplate(ctx, x.admin, "#text(font: \"No Such Font\")[x]", nil, "")
	noErr(t, err)
	if p.Image == "" || len(p.Warnings) != 1 || !strings.Contains(p.Warnings[0].Message, "unknown font family") {
		t.Errorf("font warning: %+v", p)
	}
}

// pngBytes passes for a PNG by its header, but its data is damaged:
// Typst cannot decode it.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89" +
	"\x00\x00\x00\rIDATx\x9cc\xf8\x0f\x00\x00\x01\x01\x00\x05\x18\xd8N\x00\x00\x00\x00IEND\xaeB`\x82")

// A preview may be drawn with other values in place of the sample's, so a
// template can be tried with a long name, a partner or no expiry.
func TestPreviewWithData(t *testing.T) {
	useFakeTypst(t, echoTypst)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()

	sample, err := c.CertificateSample(x.mgr)
	noErr(t, err)
	for _, f := range core.CertificateFields {
		if _, ok := sample[f]; !ok {
			t.Errorf("the sample has no %s", f)
		}
	}
	if sample["student_name"] != "Asha Example" || sample["site_logo"] != "" {
		t.Fatalf("sample: %v", sample)
	}
	_, err = c.CertificateSample(x.passed)
	wantCode(t, err, 403)

	drawn := func(data map[string]string) string {
		t.Helper()
		p, err := c.PreviewCertificateTemplate(ctx, x.admin, "x", data, "")
		noErr(t, err)
		b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Image, "data:image/svg+xml;base64,"))
		noErr(t, err)
		return string(b)
	}
	got := drawn(map[string]string{"student_name": "Zed <Long> Name", "partner_name": "Acme", "expiry_date": ""})
	for _, want := range []string{`"student_name":"Zed \u003cLong\u003e Name"`, `"partner_name":"Acme"`, `"expiry_date":""`,
		`"exam_title":"Sample Examination"`} {
		if !strings.Contains(got, want) {
			t.Errorf("drawn without %s:\n%s", want, got)
		}
	}

	for name, data := range map[string]map[string]string{
		"unknown value": {"password": "x"},
		"another logo":  {"site_logo": "../../etc/passwd"},
		"too long":      {"student_name": strings.Repeat("x", 2001)},
	} {
		_, err := c.PreviewCertificateTemplate(ctx, x.admin, "x", data, "")
		if core.ErrCode(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A logo may be left out.
	if got := drawn(map[string]string{"partner_logo": ""}); !strings.Contains(got, `"partner_logo":""`) {
		t.Errorf("no logo: %s", got)
	}

	// Drawn for a partner's exam: its name, and its logo next to the
	// template. A value given still wins over the partner's.
	logo, err := c.SaveUpload(0, pngBytes)
	noErr(t, err)
	_, err = c.CreatePartner(core.PartnerInput{Name: "Acme", Logo: logo})
	noErr(t, err)
	p, err := c.PreviewCertificateTemplate(ctx, x.mgr, "x", map[string]string{"exam_title": "Mine"}, "Acme")
	noErr(t, err)
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(p.Image, "data:image/svg+xml;base64,"))
	noErr(t, err)
	for _, want := range []string{`"partner_name":"Acme"`, `"partner_logo":"partner-logo.png"`, "partner-logo.png\n", `"exam_title":"Mine"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("partner's preview without %q:\n%s", want, b)
		}
	}
	_, err = c.PreviewCertificateTemplate(ctx, x.mgr, "x", nil, "Nobody")
	wantCode(t, err, 404)
}
