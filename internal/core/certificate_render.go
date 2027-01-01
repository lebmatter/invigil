package core

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// CertificateFields are the values a template reads from data.json, all of
// them text. The logos are the names of image files next to the template,
// or "" when there is none.
var CertificateFields = []string{
	"student_name", "exam_title", "score", "marks_obtained", "total_marks", "pass_percentage",
	"completion_date", "exam_duration", "certificate_id", "issue_date", "expiry_date",
	"site_name", "site_logo", "partner_name", "partner_logo", "verify_url", "kind",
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
	out, _, err := c.compileCertificate(ctx, source, values, files, format)
	var te *TemplateError
	if errors.As(err, &te) && source != defaultCertificateSource {
		out, _, err = c.compileCertificate(ctx, defaultCertificateSource, values, files, format)
	}
	return out, err
}

// compileCertificate runs a template. A logo Typst cannot read (an
// uploaded file it does not decode) would stop every certificate, so then
// the template runs again without the logos, with a warning that says so.
func (c *Core) compileCertificate(ctx context.Context, source string, values map[string]string, files map[string][]byte, format string) ([]byte, []Diagnostic, error) {
	out, warnings, err := c.runTypst(ctx, typstJob{source: source, data: values, files: files, format: format})
	var te *TemplateError
	if !errors.As(err, &te) || len(files) == 0 {
		return out, warnings, err
	}
	bad := ""
	for _, d := range te.Diagnostics {
		if d.Severity == "error" && strings.Contains(d.Message, "decode image") {
			bad = d.Message
			break
		}
	}
	if bad == "" {
		return out, warnings, err
	}
	plain := make(map[string]string, len(values))
	for k, v := range values {
		plain[k] = v
	}
	plain["site_logo"], plain["partner_logo"] = "", ""
	out, warnings, err = c.runTypst(ctx, typstJob{source: source, data: plain, format: format})
	warnings = append(warnings, Diagnostic{Severity: "warning",
		Message: "A logo could not be read, so it was left out. Upload it again, as PNG, JPEG or SVG (" + bad + ")"})
	return out, warnings, err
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

// CertificateSample is the data.json templates are previewed with: the
// sample values, with the site's logo if it has one. The editor shows it
// for staff to change.
func (c *Core) CertificateSample(u *models.User) (map[string]string, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	values, _ := c.certificateInputs(c.sampleCertificate())
	return values, nil
}

// maxSampleValue is how long a value given for a preview may be.
const maxSampleValue = 2000

// sampleInputs are the values and files a preview is drawn with: the
// sample, as a certificate of the given partner's exam when partner is set
// (its name and logo), with the values given in data in place of its own.
// data may only change values a certificate has, and the logos only to ""
// (none): they are files, which come from the site's settings and the
// partner.
func (c *Core) sampleInputs(data map[string]string, partner string) (map[string]string, map[string][]byte, error) {
	sample := c.sampleCertificate()
	if partner != "" {
		p, err := c.GetPartner(partner)
		if err != nil {
			return nil, nil, err
		}
		sample.PartnerName, sample.PartnerLogo = p.ID, p.Logo
	}
	values, files := c.certificateInputs(sample)
	for k, v := range data {
		old, ok := values[k]
		switch {
		case !ok:
			return nil, nil, Invalid("data.json has no value %q. Its values are: %s", k, strings.Join(CertificateFields, ", "))
		case (k == "site_logo" || k == "partner_logo") && v != "" && v != old:
			return nil, nil, Invalid("%s is the logo's file, from the site's settings or the partner: keep it, or make it \"\" for no logo", k)
		case len(v) > maxSampleValue:
			return nil, nil, Invalid("%s is too long", k)
		}
		values[k] = v
	}
	return values, files, nil
}

// PreviewCertificateTemplate compiles a template with sample values, or
// with a partner's and with data in place of some of them (sampleInputs).
// A template that does
// not compile is not an error here: the preview lists what Typst found,
// with lines and columns, for the editor to show. Staff write templates,
// so only they preview unsaved ones.
func (c *Core) PreviewCertificateTemplate(ctx context.Context, u *models.User, source string, data map[string]string, partner string) (*TemplatePreview, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	if len(source) > maxCertificateTemplateLen {
		return nil, Invalid("The template is too long")
	}
	values, files, err := c.sampleInputs(data, partner)
	if err != nil {
		return nil, err
	}
	s, err := c.sampleDrawing(ctx, source, values, files)
	if err != nil {
		return nil, err
	}
	p := &TemplatePreview{Errors: []Diagnostic{}, Warnings: s.warnings}
	if p.Warnings == nil {
		p.Warnings = []Diagnostic{}
	}
	if s.svg == nil {
		for _, d := range s.diagnostics {
			if d.Severity == "error" {
				p.Errors = append(p.Errors, d)
			}
		}
		return p, nil
	}
	p.Image = "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(s.svg)
	return p, nil
}

// CertificateTemplateImage draws a saved template with sample values, as
// an SVG image for the template gallery. One that does not compile is an
// error.
func (c *Core) CertificateTemplateImage(ctx context.Context, u *models.User, id string) ([]byte, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	var t CertificateTemplate
	if err := c.q.GetCertificateTemplate.Get(&t, id); err != nil {
		return nil, notFoundOr(err, "Certificate template")
	}
	values, files, err := c.sampleInputs(nil, "")
	if err != nil {
		return nil, err
	}
	s, err := c.sampleDrawing(ctx, t.Source, values, files)
	if err != nil {
		return nil, err
	}
	if s.svg == nil {
		return nil, Invalid("The template has errors")
	}
	return s.svg, nil
}

// sampleDrawing is a template drawn with sample values: the SVG, or the
// diagnostics that stopped it.
type sampleDrawing struct {
	svg         []byte
	warnings    []Diagnostic
	diagnostics []Diagnostic
}

// maxSampleDrawings is how many sample drawings are kept, so the gallery
// and the editor do not compile the same source again and again.
const maxSampleDrawings = 64

// sampleDrawing compiles a template with the given values, or finds it
// among the ones drawn before with the same source, values and files.
func (c *Core) sampleDrawing(ctx context.Context, source string, values map[string]string, files map[string][]byte) (*sampleDrawing, error) {
	h := sha256.New()
	raw, _ := json.Marshal(values)
	for _, part := range [][]byte{[]byte(source), raw} {
		fmt.Fprintf(h, "%d:", len(part))
		h.Write(part)
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		fmt.Fprintf(h, "%s:%d:", n, len(files[n]))
		h.Write(files[n])
	}
	key := hex.EncodeToString(h.Sum(nil))

	c.samplesMu.Lock()
	s, ok := c.samples[key]
	c.samplesMu.Unlock()
	if ok {
		return s, nil
	}
	svg, warnings, err := c.compileCertificate(ctx, source, values, files, "svg")
	s = &sampleDrawing{svg: svg, warnings: warnings}
	var te *TemplateError
	switch {
	case errors.As(err, &te):
		s.svg, s.diagnostics = nil, te.Diagnostics
	case err != nil:
		return nil, err
	}
	c.samplesMu.Lock()
	if c.samples == nil || len(c.samples) >= maxSampleDrawings {
		c.samples = map[string]*sampleDrawing{}
	}
	c.samples[key] = s
	c.samplesMu.Unlock()
	return s, nil
}
