package core

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// CertificateFields are the values a template reads from data.json, all of
// them text. The logos are the names of image files next to the template,
// or "" when there is none.
var CertificateFields = []string{
	"student_name", "exam_title", "score", "marks_obtained", "total_marks", "pass_percentage",
	"completion_date", "exam_duration", "certificate_id", "issue_date", "expiry_date",
	"site_name", "site_logo", "partner_name", "partner_logo", "verify_url",
}

// certificateInputs returns the values and image files a certificate is
// drawn with.
func (c *Core) certificateInputs(data CertificateData) (map[string]string, map[string][]byte) {
	values := map[string]string{}
	raw, _ := json.Marshal(data)
	_ = json.Unmarshal(raw, &values)
	files := map[string][]byte{}
	values["partner_logo"] = c.addLogo(files, "partner-logo", data.PartnerLogo)
	values["site_logo"] = c.addLogo(files, "site-logo", c.Site().Logo)
	values["verify_url"] = c.opt.RootURL + "/verify-certificate?id=" + data.CertificateID
	return values, files
}

// addLogo puts an uploaded image among a run's files and returns its name
// there, or "" when there is none or it cannot be read.
func (c *Core) addLogo(files map[string][]byte, base, ref string) string {
	store := c.uploadStore()
	if ref == "" || !ValidImageRef(ref) || store == nil {
		return ""
	}
	name := strings.TrimPrefix(ref, UploadPrefix)
	b, err := store.Get(name)
	if err != nil || DetectImage(b) == "" {
		return ""
	}
	file := base + path.Ext(name)
	files[file] = b
	return file
}

// drawCertificate draws an issued certificate as "svg" or "pdf". One whose
// template no longer compiles (edited or deleted after issue) is drawn
// from the stock template, so certificates never go missing.
func (c *Core) drawCertificate(ctx context.Context, ct *Certificate, format string) ([]byte, error) {
	var data CertificateData
	if err := json.Unmarshal(ct.SavedParams, &data); err != nil {
		return nil, err
	}
	values, files := c.certificateInputs(data)
	source := defaultCertificateSource
	if ct.TemplateID != nil {
		var t CertificateTemplate
		if err := c.q.GetCertificateTemplate.Get(&t, *ct.TemplateID); err == nil {
			source = t.Source
		}
	}
	out, _, err := c.runTypst(ctx, typstJob{source: source, data: values, files: files, format: format})
	var te *TemplateError
	if errors.As(err, &te) && source != defaultCertificateSource {
		out, _, err = c.runTypst(ctx, typstJob{source: defaultCertificateSource, data: values, files: files, format: format})
	}
	return out, err
}

// CertificateImage draws a certificate as an SVG image, for whoever may see
// it (ViewCertificate).
func (c *Core) CertificateImage(ctx context.Context, u *models.User, id string) ([]byte, error) {
	ct, err := c.ViewCertificate(u, id)
	if err != nil {
		return nil, err
	}
	return c.drawCertificate(ctx, ct, "svg")
}

// CertificatePDF draws a certificate as a PDF file, for whoever may see it.
func (c *Core) CertificatePDF(ctx context.Context, u *models.User, id string) ([]byte, error) {
	ct, err := c.ViewCertificate(u, id)
	if err != nil {
		return nil, err
	}
	return c.drawCertificate(ctx, ct, "pdf")
}

// MailAttachments returns the files to send with a queued mail: the
// certificate as a PDF, for the mail that carries a certificate's link.
// The mail's link works without the file, so the caller sends the mail
// without it when this fails.
func (c *Core) MailAttachments(ctx context.Context, m models.OutboxMail) ([]models.Attachment, error) {
	if m.CertificateID == nil || !c.TypstEnabled() {
		return nil, nil
	}
	ct, err := c.getCertificate(*m.CertificateID)
	if err != nil {
		return nil, fmt.Errorf("certificate %s: %w", *m.CertificateID, err)
	}
	pdf, err := c.drawCertificate(ctx, ct, "pdf")
	if err != nil {
		return nil, fmt.Errorf("certificate %s: %w", *m.CertificateID, err)
	}
	return []models.Attachment{{Name: "certificate-" + ct.ID + ".pdf", ContentType: "application/pdf", Data: pdf}}, nil
}

// TemplatePreview is a template drawn with sample values, or why it could
// not be.
type TemplatePreview struct {
	// Image is the first page as an SVG data URL; empty when there are
	// errors.
	Image    string       `json:"image"`
	Errors   []Diagnostic `json:"errors"`
	Warnings []Diagnostic `json:"warnings"`
}

// PreviewCertificateTemplate compiles a template with sample values. A
// template that does not compile is not an error here: the preview lists
// what Typst found, with lines and columns, for the editor to show. Only
// admins write templates, so only they preview unsaved ones.
func (c *Core) PreviewCertificateTemplate(ctx context.Context, u *models.User, source string) (*TemplatePreview, error) {
	if err := adminOnly(u); err != nil {
		return nil, err
	}
	if len(source) > maxCertificateTemplateLen {
		return nil, Invalid("The template is too long")
	}
	values, files := c.certificateInputs(c.sampleCertificate())
	svg, warnings, err := c.runTypst(ctx, typstJob{source: source, data: values, files: files, format: "svg"})
	p := &TemplatePreview{Errors: []Diagnostic{}, Warnings: warnings}
	if p.Warnings == nil {
		p.Warnings = []Diagnostic{}
	}
	var te *TemplateError
	if errors.As(err, &te) {
		for _, d := range te.Diagnostics {
			if d.Severity == "error" {
				p.Errors = append(p.Errors, d)
			}
		}
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	p.Image = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svg)
	return p, nil
}
