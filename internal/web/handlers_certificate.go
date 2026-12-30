package web

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// drawingCSP locks down a certificate drawn by Typst (an SVG or a PDF),
// should someone open it by itself: it may style itself and show the
// images inside it, and nothing else. No script runs.
const drawingCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src data:; font-src data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox"

func (a *App) certificateRoutes(g *echo.Group) {
	login := auth.RequireLogin
	admin := auth.RequireRoles(models.RoleAdmin)

	g.GET("/certificate/:id", a.pageCertificate, login)
	g.GET("/certificate/:id/image.svg", a.certificateImage, login)
	g.GET("/certificate/:id/certificate.pdf", a.certificatePDF, login)
	g.GET("/verify-certificate", a.pageVerifyCertificate)
	g.POST("/api/certificate/verify_certificate", a.certVerify, login)

	// The certificates section of the admin page.
	o := g.Group("/api/admin", admin)
	o.POST("/get_certificate_templates", a.adCertTemplates)
	o.POST("/get_certificates", a.adCertificates)
	o.POST("/get_certificate", a.adCertificate)
	o.POST("/resend_certificate", a.adResendCertificate)
	o.POST("/get_certificate_verifications", a.adCertVerifications)
	o.POST("/send_certificates", a.adSendCertificates)
	o.POST("/save_certificate_template", a.adSaveCertTemplate)
	o.POST("/preview_certificate_template", a.adPreviewCertTemplate)
	o.POST("/get_certificate_sample", a.adCertSample)
	o.POST("/delete_certificate_template", a.adDeleteCertTemplate)

	// The certificates tab of the studio: the same templates, for staff
	// (admins and managers; core checks).
	st := g.Group("/api/studio", login)
	st.POST("/get_certificate_templates", a.adCertTemplates)
	st.POST("/save_certificate_template", a.adSaveCertTemplate)
	st.POST("/preview_certificate_template", a.adPreviewCertTemplate)
	st.POST("/get_certificate_sample", a.adCertSample)
	st.POST("/delete_certificate_template", a.adDeleteCertTemplate)
	g.GET("/studio/certificate-template.svg", a.certTemplateImage, login)
}

// certTemplateImage is a saved template drawn with sample values, for the
// studio's gallery. The gallery asks with the template's last change in
// the URL, so the browser may keep it.
func (a *App) certTemplateImage(c echo.Context) error {
	svg, err := a.core.CertificateTemplateImage(c.Request().Context(), auth.User(c), c.QueryParam("name"))
	if err != nil {
		return err
	}
	drawingHeaders(c)
	return c.Blob(http.StatusOK, "image/svg+xml", svg)
}

// drawingHeaders go with a certificate drawn by Typst. It may be kept a
// few minutes by the viewer's browser only: it changes when an admin edits
// its template.
func drawingHeaders(c echo.Context) {
	h := c.Response().Header()
	h.Set("Content-Security-Policy", drawingCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, max-age=300")
	h.Set("Referrer-Policy", "no-referrer")
}

// pageCertificate shows a certificate: its drawing, with links to the PDF
// and to print it.
func (a *App) pageCertificate(c echo.Context) error {
	ct, err := a.core.ViewCertificate(auth.User(c), c.Param("id"))
	if err != nil {
		return err
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	data := map[string]any{
		"ID": ct.ID, "CandidateName": ct.CandidateName, "ExamTitle": ct.ExamTitle,
		"IssueDate": ct.IssueDate.Format("02 Jan 2006"), "ExpiryDate": "", "Drawable": a.core.TypstEnabled(),
	}
	if ct.ExpiryDate != nil {
		data["ExpiryDate"] = ct.ExpiryDate.Format("02 Jan 2006")
	}
	return a.render(c, http.StatusOK, "certificate", data)
}

// certificateImage is a certificate drawn as SVG, for the certificate page.
func (a *App) certificateImage(c echo.Context) error {
	svg, err := a.core.CertificateImage(c.Request().Context(), auth.User(c), c.Param("id"))
	if err != nil {
		return err
	}
	drawingHeaders(c)
	return c.Blob(http.StatusOK, "image/svg+xml", svg)
}

// certificatePDF is a certificate as a PDF file to download.
func (a *App) certificatePDF(c echo.Context) error {
	pdf, err := a.core.CertificatePDF(c.Request().Context(), auth.User(c), c.Param("id"))
	if err != nil {
		return err
	}
	drawingHeaders(c)
	c.Response().Header().Set("Content-Disposition", `attachment; filename="certificate-`+c.Param("id")+`.pdf"`)
	return c.Blob(http.StatusOK, "application/pdf", pdf)
}

func (a *App) pageVerifyCertificate(c echo.Context) error {
	c.Response().Header().Set("Cache-Control", "no-store")
	id := c.QueryParam("id")
	if len(id) > 64 {
		id = ""
	}
	return a.render(c, http.StatusOK, "verify_certificate", map[string]string{"ID": id})
}

func (a *App) certVerify(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	v, err := a.co(c).VerifyCertificate(auth.User(c), in.str("cert_id"), clientIP(c))
	if err != nil {
		return err
	}
	return ok(c, v)
}

// --- admin and studio: certificate templates ---------------------------------

func (a *App) adCertTemplates(c echo.Context) error {
	list, err := a.co(c).CertificateTemplates(auth.User(c))
	if err != nil {
		return err
	}
	return ok(c, list)
}

func (a *App) adSaveCertTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	t, err := a.co(c).SaveCertificateTemplate(c.Request().Context(), auth.User(c), in.str("name"), in.str("template"), in.flag("new"))
	if err != nil {
		return err
	}
	return ok(c, t)
}

// adPreviewCertTemplate compiles a template with sample values. The reply
// has the first page as an SVG data URL, which the editor shows in an
// <img> (where no script in it could run), or Typst's errors with their
// lines and columns.
func (a *App) adPreviewCertTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	// data: values to draw it with in place of the sample's, all text.
	var data map[string]string
	if in.has("data") {
		if err := in.decode("data", &data); err != nil {
			return core.Invalid("data.json must be an object whose values are all text, in quotes")
		}
	}
	// partner: draw it as for that partner's exam, with its name and logo.
	p, err := a.core.PreviewCertificateTemplate(c.Request().Context(), auth.User(c), in.str("template"), data, in.str("partner"))
	if err != nil {
		return err
	}
	return ok(c, p)
}

// adCertSample is the data.json previews are drawn with, for the editor
// to show and change.
func (a *App) adCertSample(c echo.Context) error {
	v, err := a.core.CertificateSample(auth.User(c))
	if err != nil {
		return err
	}
	return ok(c, v)
}

func (a *App) adDeleteCertTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).DeleteCertificateTemplate(auth.User(c), in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) adCertificates(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	list, total, err := a.co(c).QueryCertificates(auth.User(c), in.str("search"), p.Sort, p.offset(), p.Size)
	if err != nil {
		return err
	}
	return p.reply(c, "certificates", list, total)
}

// adCertificate is one issued certificate, for its page.
func (a *App) adCertificate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	ct, err := a.co(c).GetCertificate(auth.User(c), in.str("certificate"))
	if err != nil {
		return err
	}
	return ok(c, ct)
}

func (a *App) adResendCertificate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.co(c).ResendCertificate(auth.User(c), in.str("certificate")); err != nil {
		return err
	}
	return ok(c, map[string]any{"sent": true})
}

func (a *App) adCertVerifications(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	p, err := readListPage(in)
	if err != nil {
		return err
	}
	f := core.VerificationFilter{Search: in.str("search"), Result: in.str("result"), Certificate: in.str("certificate"), Sort: p.Sort}
	list, total, err := a.co(c).CertificateVerifications(auth.User(c), f, p.offset(), p.Size)
	if err != nil {
		return err
	}
	return p.reply(c, "verifications", list, total)
}

func (a *App) adSendCertificates(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	sc, err := core.ScopeFor(auth.User(c))
	if err != nil {
		return err
	}
	res, err := a.co(c).IssueCertificates(sc, in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, res)
}
