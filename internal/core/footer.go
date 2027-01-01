package core

import (
	"bytes"
	"html/template"
	"strings"
	"time"
	"unicode/utf8"
)

// DefaultFooterHTML is the footer of the public pages of a site that has
// none saved (Admin > Settings > App). A saved footer is written the same
// way: HTML with the fields of FooterData ({{ .SiteName }}, {{ .Year }},
// {{ .ContactEmail }}, {{ if .LoggedIn }}...{{ end }}).
const DefaultFooterHTML = `<span>&copy; {{ .Year }} {{ .SiteName }}</span>
<nav aria-label="Footer">
  <a href="/open-exams">Open exams</a>
  {{- if .LoggedIn }}
  <a href="/my-exams">My exams</a>
  {{- end }}
  <a href="/verify-certificate">Verify a certificate</a>
  {{- if .ContactEmail }}
  <a href="mailto:{{ .ContactEmail }}">Contact: {{ .ContactEmail }}</a>
  {{- end }}
  <a href="https://invigil.app" target="_blank" rel="noopener">invigil.app</a>
  <a href="https://github.com/lebmatter/invigil" target="_blank" rel="noopener"><svg class="icon" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true"><path d="M12 .5a11.5 11.5 0 0 0-3.64 22.41c.58.1.79-.25.79-.56v-2c-3.2.7-3.88-1.37-3.88-1.37-.52-1.33-1.28-1.69-1.28-1.69-1.05-.71.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.77 2.7 1.26 3.36.96.1-.75.4-1.26.73-1.55-2.55-.29-5.24-1.28-5.24-5.68 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.05 0 0 .97-.31 3.17 1.18a11 11 0 0 1 5.77 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.59.23 2.76.11 3.05.74.81 1.19 1.83 1.19 3.09 0 4.41-2.69 5.38-5.25 5.67.41.36.78 1.06.78 2.14v3.17c0 .31.21.67.8.56A11.5 11.5 0 0 0 12 .5Z"/></svg> GitHub</a>
</nav>`

// maxFooterLen bounds a saved footer.
const maxFooterLen = 20000

// FooterData is what a footer template is given. It is a plain struct with
// no methods, so a footer can show these values and nothing else.
type FooterData struct {
	Year         int
	SiteName     string
	ContactEmail string
	// LoggedIn is true when the visitor is logged in.
	LoggedIn bool
}

var defaultFooter = template.Must(parseFooter(DefaultFooterHTML))

func parseFooter(src string) (*template.Template, error) {
	return template.New("footer").Option("missingkey=error").Parse(src)
}

// checkFooter reports a footer that cannot be parsed or drawn.
func checkFooter(src string) error {
	if utf8.RuneCountInString(src) > maxFooterLen {
		return Invalid("The footer can be at most %d characters", maxFooterLen)
	}
	t, err := parseFooter(src)
	if err != nil {
		return Invalid("The footer is not a valid template: %s", footerErr(err))
	}
	for _, in := range []bool{false, true} {
		var b bytes.Buffer
		if err := t.Execute(&b, FooterData{Year: 2000, SiteName: "x", ContactEmail: "x@example.com", LoggedIn: in}); err != nil {
			return Invalid("The footer is not a valid template: %s", footerErr(err))
		}
	}
	return nil
}

// footerErr drops the template's name from a template error.
func footerErr(err error) string {
	return strings.TrimPrefix(strings.TrimPrefix(err.Error(), "template: "), "footer:")
}

// Footer draws the site's footer for a visitor: the saved one, or the
// default when none is saved or the saved one fails.
func (s Site) Footer(loggedIn bool) template.HTML {
	d := FooterData{Year: time.Now().Year(), SiteName: s.Name, ContactEmail: s.ContactEmail, LoggedIn: loggedIn}
	if s.footer != nil {
		var b bytes.Buffer
		if err := s.footer.Execute(&b, d); err == nil {
			return template.HTML(b.String())
		}
	}
	var b bytes.Buffer
	if err := defaultFooter.Execute(&b, d); err != nil {
		return ""
	}
	return template.HTML(b.String())
}
