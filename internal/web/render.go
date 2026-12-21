package web

import (
	"bytes"
	"fmt"
	"html/template"
	"path"
	"strings"
	"time"

	"github.com/knadh/stuffbin"
	"github.com/labstack/echo/v4"
)

// renderer holds one parsed template set per page. Each set is the
// layouts plus the shared partials plus that page's block definitions.
//
// A page is drawn in the "base" layout unless it names another one:
//
//	{{ define "layout" }}console{{ end }} (or public)
type renderer struct {
	pages   map[string]*template.Template
	layouts map[string]string
}

var funcs = template.FuncMap{
	// json passes a value through unchanged. Inside <script>, html/template
	// already encodes values as JSON; the name just documents the intent.
	"json": func(v any) any { return v },
	// safe marks trusted, already-sanitised HTML.
	"safe": func(s string) template.HTML { return template.HTML(s) },
	// card bundles an open exam with whether the viewer is logged in, for
	// the open_exam_card partial.
	"card": func(exam any, loggedIn bool) map[string]any {
		return map[string]any{"Exam": exam, "LoggedIn": loggedIn}
	},
	// dict builds a map from key, value pairs, to pass several values to a
	// partial.
	"dict": func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	},
	"lower": strings.ToLower,
	"upper": strings.ToUpper,
	"add":   func(a, b int) int { return a + b },
	// year is the current year, for the footer.
	"year": func() int { return time.Now().Year() },
	"sub":  func(a, b int) int { return a - b },
	// seq returns from..to inclusive, for pagination loops.
	"seq": func(from, to int) []int {
		out := []int{}
		for i := from; i <= to; i++ {
			out = append(out, i)
		}
		return out
	},
	// initials returns up to two uppercase initials of a name.
	"initials": func(name string) string {
		out := ""
		for _, p := range strings.Fields(name) {
			if len(out) >= 2 {
				break
			}
			out += strings.ToUpper(string([]rune(p)[:1]))
		}
		return out
	},
	// num prints a float without trailing zeros (Python's %g).
	"num": func(f float64) string {
		return strings.TrimRight(strings.TrimRight(fmt.Sprintf("%.2f", f), "0"), ".")
	},
}

// newRenderer parses the templates. version is the asset version that the
// asset function appends to static links; loc gives the site's time zone,
// which fmtDate writes times in.
func newRenderer(fs stuffbin.FileSystem, version string, loc func() *time.Location) (*renderer, error) {
	fm := template.FuncMap{}
	for k, v := range funcs {
		fm[k] = v
	}
	// fmtDate formats a time with a Go layout in the site's time zone; a
	// nil or zero time is empty.
	fm["fmtDate"] = func(layout string, t any) string {
		switch v := t.(type) {
		case time.Time:
			if v.IsZero() {
				return ""
			}
			return v.In(loc()).Format(layout)
		case *time.Time:
			if v == nil || v.IsZero() {
				return ""
			}
			return v.In(loc()).Format(layout)
		}
		return ""
	}
	// asset links a static file with the release's version, so it can be
	// cached for good: {{ asset "/static/js/x.js" }}.
	fm["asset"] = func(p string) string { return p + "?v=" + version }
	base, err := fs.Read("/templates/base.html")
	if err != nil {
		return nil, fmt.Errorf("reading base template: %w", err)
	}
	// The layouts besides base. console also defines the pieces public uses.
	layouts := map[string][]byte{}
	for _, l := range []string{"console", "public"} {
		b, err := fs.Read("/templates/" + l + ".html")
		if err != nil {
			return nil, fmt.Errorf("reading %s template: %w", l, err)
		}
		layouts[l] = b
	}
	partials, err := fs.Glob("/templates/partials/*.html")
	if err != nil {
		return nil, err
	}
	pages, err := fs.Glob("/templates/pages/*.html")
	if err != nil {
		return nil, err
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("no page templates found")
	}

	r := &renderer{pages: map[string]*template.Template{}, layouts: map[string]string{}}
	for _, p := range pages {
		name := strings.TrimSuffix(path.Base(p), ".html")
		t, err := template.New("base").Funcs(fm).Parse(string(base))
		if err != nil {
			return nil, fmt.Errorf("parsing base template: %w", err)
		}
		for l, b := range layouts {
			if _, err := t.New(l).Parse(string(b)); err != nil {
				return nil, fmt.Errorf("parsing %s template: %w", l, err)
			}
		}
		// A page's own partials live in /templates/partials/<page>/ and are
		// parsed only for that page, under their full path as the name.
		own, err := fs.Glob("/templates/partials/" + name + "/*.html")
		if err != nil {
			return nil, err
		}
		files := append(append(append([]string{}, partials...), own...), p)
		for _, f := range files {
			b, err := fs.Read(f)
			if err != nil {
				return nil, err
			}
			if _, err := t.New(f).Parse(string(b)); err != nil {
				return nil, fmt.Errorf("parsing %s: %w", f, err)
			}
		}
		r.pages[name] = t
		r.layouts[name] = "base"
		if l := t.Lookup("layout"); l != nil {
			var b bytes.Buffer
			if err := l.Execute(&b, nil); err != nil {
				return nil, fmt.Errorf("reading the layout of %s: %w", p, err)
			}
			layout := strings.TrimSpace(b.String())
			if t.Lookup(layout) == nil {
				return nil, fmt.Errorf("%s asks for unknown layout %q", p, layout)
			}
			r.layouts[name] = layout
		}
	}
	return r, nil
}

// render executes a page into a buffer first, so a template error never
// produces a half-written response.
func (r *renderer) render(c echo.Context, code int, page string, data any) error {
	t, found := r.pages[page]
	if !found {
		return fmt.Errorf("unknown page template %q", page)
	}
	var buf bytes.Buffer
	if err := t.ExecuteTemplate(&buf, r.layouts[page], data); err != nil {
		return fmt.Errorf("rendering %s: %w", page, err)
	}
	c.Response().Header().Set("Cache-Control", "no-store")
	return c.HTMLBlob(code, buf.Bytes())
}

// has reports whether a page template exists.
func (r *renderer) has(page string) bool {
	_, found := r.pages[page]
	return found
}
