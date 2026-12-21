package core_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// usePDFCommand makes the Cores set up in this test run a shell script as
// their PDF command.
func usePDFCommand(t *testing.T, script string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pdf.sh")
	noErr(t, os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o600))
	pdfCommand = []string{"/bin/sh", path}
	t.Cleanup(func() { pdfCommand = nil })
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

func TestCertificatePDF(t *testing.T) {
	// The command gets the page on standard input and none of the site's
	// settings in its environment.
	t.Setenv("INVIGIL_DB__PASSWORD", "not-for-the-renderer")
	usePDFCommand(t, `printf '%%PDF-1.4\n'; cat; printf '\nenv:'; env`)
	x := newCertified(t)
	c := x.c
	ctx := context.Background()
	if !c.PDFEnabled() {
		t.Fatal("the PDF command is not on")
	}
	id, mail := certificateMail(t, x)

	pdf, err := c.CertificatePDF(ctx, id)
	noErr(t, err)
	page, err := c.CertificatePage(x.passed, id)
	noErr(t, err)
	// The page gets a base URL, so that relative links such as a partner's
	// logo resolve against the site.
	want := strings.Replace(page, "<head>", `<head><base href="http://invigil.test/">`, 1)
	if want == page || !bytes.HasPrefix(pdf, []byte("%PDF-1.4\n")) || !bytes.Contains(pdf, []byte(want)) {
		t.Fatalf("the command was not given the certificate page: %.200s", pdf)
	}
	if bytes.Contains(pdf, []byte("INVIGIL_")) || bytes.Contains(pdf, []byte("not-for-the-renderer")) {
		t.Fatal("the PDF command was given the site's settings")
	}
	_, err = c.CertificatePDF(ctx, "CERT-NOPE")
	wantCode(t, err, 404)

	files, err := c.MailAttachments(ctx, mail)
	noErr(t, err)
	if len(files) != 1 || files[0].Name != "certificate-"+id+".pdf" || files[0].ContentType != "application/pdf" || !bytes.Equal(files[0].Data, pdf) {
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

func TestCertificatePDFFailures(t *testing.T) {
	for name, tc := range map[string]struct{ script, want string }{
		"fails":     {`echo "no fonts" >&2; exit 3`, "no fonts"},
		"not a pdf": {`cat`, "not a PDF"},
		"nothing":   {`cat > /dev/null`, "not a PDF"},
		"too large": {`printf '%%PDF-'; head -c 11000000 /dev/zero`, "more than 10 MB"},
	} {
		t.Run(name, func(t *testing.T) {
			usePDFCommand(t, tc.script)
			x := newCertified(t)
			id, mail := certificateMail(t, x)
			if _, err := x.c.CertificatePDF(context.Background(), id); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error %v, want one about %q", err, tc.want)
			}
			if files, err := x.c.MailAttachments(context.Background(), mail); err == nil || files != nil {
				t.Fatalf("attachments from a failing command: %v %v", files, err)
			}
		})
	}

	// A command that does not exist.
	pdfCommand = []string{filepath.Join(t.TempDir(), "no-such-renderer")}
	t.Cleanup(func() { pdfCommand = nil })
	x := newCertified(t)
	id, _ := certificateMail(t, x)
	if _, err := x.c.CertificatePDF(context.Background(), id); err == nil {
		t.Fatal("a missing command gave a PDF")
	}
}

// Without a command, certificates are mailed with the link alone.
func TestCertificatePDFOff(t *testing.T) {
	x := newCertified(t)
	if x.c.PDFEnabled() {
		t.Fatal("the PDF command is on by default")
	}
	id, mail := certificateMail(t, x)
	if _, err := x.c.CertificatePDF(context.Background(), id); !errors.Is(err, core.ErrNoPDFCommand) {
		t.Fatalf("without a command: %v", err)
	}
	if files, err := x.c.MailAttachments(context.Background(), mail); err != nil || files != nil {
		t.Fatalf("attachments without a command: %v %v", files, err)
	}
	// Deleting the certificate leaves its mail in the queue, as a plain one.
	_, err := tdb.DB.Exec(`DELETE FROM certificates WHERE id = $1`, id)
	noErr(t, err)
	got, err := x.c.GetOutboxMail(mail.ID)
	noErr(t, err)
	if got.CertificateID != nil {
		t.Fatal("a mail still points at a deleted certificate")
	}
}
