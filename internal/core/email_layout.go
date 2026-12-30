package core

import (
	"bytes"
	"html/template"
	"strings"
)

// emailAccent is the brand indigo, used when the site sets no accent colour.
const emailAccent = "#5b5bf0"

// emailBodyMarker stands for the body in the layout the admin preview fills.
const emailBodyMarker = "<!--email-body-->"

// emailLayout is the frame every email is sent in: the site's name over a
// white card on a soft background, with a footer naming the sender. Styles
// are inline where clients drop <style>; the <style> block styles what a
// template body writes: links, a.button, .details and .muted.
var emailLayout = template.Must(template.New("layout").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light">
<title>{{ .Subject }}</title>
<style>
body { margin: 0; padding: 0; background: #f1f1f8; }
.content p { margin: 0 0 16px; }
.content > :last-child { margin-bottom: 0; }
.content a { color: {{ .Accent }}; }
.content a.button { display: inline-block; padding: 10px 20px; background: {{ .Accent }}; color: #ffffff; text-decoration: none; font-weight: 600; border-radius: 8px; }
.content .details { margin: 0 0 16px; padding: 12px 16px; background: #eeeefd; border-radius: 8px; }
.content .muted { color: #5d5c7a; font-size: 13px; }
</style>
</head>
<body style="margin:0;padding:0;background:#f1f1f8;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:#f1f1f8;">
<tr><td align="center" style="padding:32px 16px;">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:560px;">
<tr><td style="padding:0 4px 16px;font-family:Inter,-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:16px;font-weight:600;line-height:1.4;color:#1b1a3a;">
<span style="display:inline-block;width:10px;height:10px;margin-right:8px;border-radius:3px;background:{{ .Accent }};"></span>{{ .SiteName }}
</td></tr>
<tr><td class="content" style="background:#ffffff;border:1px solid #e3e2f0;border-top:3px solid {{ .Accent }};border-radius:12px;padding:32px;font-family:Inter,-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:15px;line-height:1.6;color:#1b1a3a;">
{{ .Body }}
</td></tr>
<tr><td style="padding:16px 4px 0;font-family:Inter,-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:13px;line-height:1.5;color:#5d5c7a;">
Sent by {{ .SiteName }}.{{ if .ContactEmail }} Questions? Write to <a href="mailto:{{ .ContactEmail }}" style="color:#5d5c7a;">{{ .ContactEmail }}</a>.{{ end }}
</td></tr>
</table>
</td></tr>
</table>
</body>
</html>`))

// wrapEmail puts a rendered body in the site's email layout.
func (c *Core) wrapEmail(subject string, body template.HTML) (string, error) {
	site := c.Site()
	accent := strings.ToLower(site.AccentColor)
	if !accentColorRe.MatchString(accent) {
		accent = emailAccent
	}
	var b bytes.Buffer
	err := emailLayout.Execute(&b, map[string]any{
		"Subject":      subject,
		"SiteName":     site.Name,
		"ContactEmail": site.ContactEmail,
		// Checked against accentColorRe above, so it is safe as CSS.
		"Accent": template.CSS(accent),
		"Body":   body,
	})
	return b.String(), err
}

// EmailLayoutPreview is the email layout with emailBodyMarker where the
// body goes, for the admin page's preview.
func (c *Core) EmailLayoutPreview() (layout, marker string, err error) {
	layout, err = c.wrapEmail("Preview", template.HTML(emailBodyMarker))
	return layout, emailBodyMarker, err
}
