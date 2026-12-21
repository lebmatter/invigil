package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

const (
	// pdfTimeout bounds one run of the PDF command.
	pdfTimeout = 60 * time.Second
	// maxPDFBytes bounds what the PDF command may write. A certificate is
	// one page; mail providers refuse much larger attachments anyway.
	maxPDFBytes = 10 << 20
)

// ErrNoPDFCommand is returned when no PDF command is configured.
var ErrNoPDFCommand = errors.New("no pdf command is configured")

// PDFEnabled reports whether certificates can be made into PDF files.
func (c *Core) PDFEnabled() bool { return len(c.opt.PDFCommand) > 0 }

// capWriter keeps the first max bytes written to it and notes whether more
// came.
type capWriter struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (w *capWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); len(p) > room {
		w.over = true
		w.buf.Write(p[:max(room, 0)])
		return len(p), nil
	}
	return w.buf.Write(p)
}

// pdfEnv is the environment of the PDF command: what a renderer needs to
// find its files and fonts, and none of the site's own settings, which hold
// credentials.
func pdfEnv() []string {
	var env []string
	for _, k := range []string{"PATH", "HOME", "LANG", "LC_ALL", "TMPDIR", "FONTCONFIG_PATH", "FONTCONFIG_FILE", "XDG_CACHE_HOME"} {
		if v, ok := os.LookupEnv(k); ok {
			env = append(env, k+"="+v)
		}
	}
	return env
}

// htmlToPDF runs the PDF command over a page. The command is started
// directly, never through a shell, and is given the page on standard input.
func (c *Core) htmlToPDF(ctx context.Context, html string) ([]byte, error) {
	if !c.PDFEnabled() {
		return nil, ErrNoPDFCommand
	}
	ctx, cancel := context.WithTimeout(ctx, pdfTimeout)
	defer cancel()
	argv := c.opt.PDFCommand
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	out, errOut := &capWriter{max: maxPDFBytes}, &capWriter{max: 2000}
	cmd.Stdin = strings.NewReader(html)
	cmd.Stdout = out
	cmd.Stderr = errOut
	cmd.Env = pdfEnv()
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("pdf command: gave no answer within %s", pdfTimeout)
		}
		return nil, fmt.Errorf("pdf command: %w: %s", err, strings.TrimSpace(errOut.buf.String()))
	}
	if out.over {
		return nil, fmt.Errorf("pdf command: wrote more than %d MB", maxPDFBytes>>20)
	}
	pdf := out.buf.Bytes()
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return nil, errors.New("pdf command: what it wrote is not a PDF")
	}
	return pdf, nil
}

// CertificatePDF renders a certificate as a PDF file with the configured
// command. It checks no permission: it is for the mailer, which sends the
// file to the certificate's holder.
func (c *Core) CertificatePDF(ctx context.Context, id string) ([]byte, error) {
	if !c.PDFEnabled() {
		return nil, ErrNoPDFCommand
	}
	ct, err := c.getCertificate(id)
	if err != nil {
		return nil, err
	}
	page, err := c.certificateHTML(ct)
	if err != nil {
		return nil, err
	}
	return c.htmlToPDF(ctx, withBaseURL(page, c.opt.RootURL))
}

// withBaseURL gives a page a <base> element, so that the renderer, which
// reads the page from standard input, resolves links such as a partner's
// logo ("/uploads/<name>") against the site. It goes at the start of <head>,
// or of the page when there is none, so it comes before any link.
func withBaseURL(page, root string) string {
	if root == "" {
		return page
	}
	tag := `<base href="` + html.EscapeString(root+"/") + `">`
	if i := strings.Index(strings.ToLower(page), "<head>"); i >= 0 {
		i += len("<head>")
		return page[:i] + tag + page[i:]
	}
	return tag + page
}

// MailAttachments returns the files to send with a queued mail: the
// certificate as a PDF, for the mail that carries a certificate's link,
// when a PDF command is configured. The mail's link works without the file,
// so the caller sends the mail without it when this fails.
func (c *Core) MailAttachments(ctx context.Context, m models.OutboxMail) ([]models.Attachment, error) {
	if m.CertificateID == nil || !c.PDFEnabled() {
		return nil, nil
	}
	pdf, err := c.CertificatePDF(ctx, *m.CertificateID)
	if err != nil {
		return nil, fmt.Errorf("certificate %s: %w", *m.CertificateID, err)
	}
	return []models.Attachment{{Name: "certificate-" + *m.CertificateID + ".pdf", ContentType: "application/pdf", Data: pdf}}, nil
}
