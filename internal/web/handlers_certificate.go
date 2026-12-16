package web

import (
	"net/http"

	"github.com/labstack/echo/v4"

	"github.com/lebmatter/invigil/internal/auth"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// certificateCSP locks a certificate page down. Its HTML comes from a
// template an admin wrote: it may style itself and show images from this
// site, and nothing else. No script runs, and the page cannot reach the
// rest of the site as the person viewing it.
const certificateCSP = "default-src 'none'; style-src 'unsafe-inline'; img-src 'self' data:; font-src 'self' data:; " +
	"base-uri 'none'; form-action 'none'; frame-ancestors 'self'; sandbox"

func (a *App) certificateRoutes(g *echo.Group) {
	login := auth.RequireLogin
	staff := auth.RequireRoles(models.RoleAdmin, models.RoleManager)
	admin := auth.RequireRoles(models.RoleAdmin)

	g.GET("/certificate/:id", a.pageCertificate, login)
	g.GET("/verify-certificate", a.pageVerifyCertificate)
	g.POST("/api/certificate/verify_certificate", a.certVerify, login)

	s := g.Group("/api/admin", staff)
	s.POST("/get_certificate_templates", a.adCertTemplates)
	s.POST("/get_certificates", a.adCertificates)
	s.POST("/resend_certificate", a.adResendCertificate)
	s.POST("/get_certificate_verifications", a.adCertVerifications)
	s.POST("/send_certificates", a.adSendCertificates)

	o := g.Group("/api/admin", admin)
	o.POST("/save_certificate_template", a.adSaveCertTemplate)
	o.POST("/preview_certificate_template", a.adPreviewCertTemplate)
	o.POST("/delete_certificate_template", a.adDeleteCertTemplate)
}

func certificateHeaders(c echo.Context) {
	h := c.Response().Header()
	h.Set("Content-Security-Policy", certificateCSP)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "no-store")
	h.Set("Referrer-Policy", "no-referrer")
}

// pageCertificate shows a certificate as a printable page. "Save as PDF"
// in the browser's print dialog gives the file.
func (a *App) pageCertificate(c echo.Context) error {
	html, err := a.core.CertificatePage(auth.User(c), c.Param("id"))
	if err != nil {
		return err
	}
	certificateHeaders(c)
	return c.HTML(http.StatusOK, html)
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
	v, err := a.core.VerifyCertificate(auth.User(c), in.str("cert_id"), clientIP(c))
	if err != nil {
		return err
	}
	return ok(c, v)
}

// --- admin: certificates tab -----------------------------------------------

func (a *App) adCertTemplates(c echo.Context) error {
	list, err := a.core.CertificateTemplates(auth.User(c))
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
	t, err := a.core.SaveCertificateTemplate(auth.User(c), in.str("name"), in.str("html_template"))
	if err != nil {
		return err
	}
	return ok(c, t)
}

// adPreviewCertTemplate returns the rendered sample as JSON. The page shows
// it in a sandboxed frame, so the template's markup never runs in the
// admin page itself.
func (a *App) adPreviewCertTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	html, err := a.core.PreviewCertificateTemplate(auth.User(c), in.str("html_template"))
	if err != nil {
		return err
	}
	return ok(c, map[string]string{"html": html})
}

func (a *App) adDeleteCertTemplate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.core.DeleteCertificateTemplate(auth.User(c), in.str("name")); err != nil {
		return err
	}
	return ok(c, map[string]any{"deleted": true})
}

func (a *App) adCertificates(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	page, err := in.int("page", 1)
	if err != nil {
		return err
	}
	page = max(page, 1)
	list, total, err := a.core.QueryCertificates(auth.User(c), in.str("search"), (page-1)*adminPageSize, adminPageSize)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"certificates": list, "total": total, "page": page, "page_size": adminPageSize})
}

func (a *App) adResendCertificate(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	if err := a.core.ResendCertificate(auth.User(c), in.str("certificate")); err != nil {
		return err
	}
	return ok(c, map[string]any{"sent": true})
}

func (a *App) adCertVerifications(c echo.Context) error {
	in, err := readArgs(c)
	if err != nil {
		return err
	}
	page, err := in.int("page", 1)
	if err != nil {
		return err
	}
	page = max(page, 1)
	list, total, err := a.core.CertificateVerifications(auth.User(c), (page-1)*adminPageSize, adminPageSize)
	if err != nil {
		return err
	}
	return ok(c, map[string]any{"verifications": list, "total": total, "page": page, "page_size": adminPageSize})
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
	res, err := a.core.IssueCertificates(sc, in.str("schedule"))
	if err != nil {
		return err
	}
	return ok(c, res)
}
