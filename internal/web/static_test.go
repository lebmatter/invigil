package web_test

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var staticRef = regexp.MustCompile(`/static/[^"'\s)?]+(\?v=([0-9a-f]+))?`)

// Pages link static files with the release's asset version, the same for
// every file, and the page's boot data carries it for scripts.
func TestStaticLinksCarryTheAssetVersion(t *testing.T) {
	e := newEnv(t)
	r := e.browser().get("/login")
	if r.code != 200 {
		t.Fatalf("login page: %d", r.code)
	}
	ver := ""
	refs := staticRef.FindAllStringSubmatch(r.body, -1)
	if len(refs) == 0 {
		t.Fatal("no static links on the login page")
	}
	for _, m := range refs {
		if m[2] == "" {
			t.Errorf("unversioned static link %s", m[0])
			continue
		}
		if ver == "" {
			ver = m[2]
		} else if m[2] != ver {
			t.Errorf("link %s has version %s, others %s", m[0], m[2], ver)
		}
	}
	if !strings.Contains(r.body, `"assetVersion":"`+ver+`"`) {
		t.Fatalf("boot data lacks assetVersion %q", ver)
	}
}

// A request for the current version may be cached for good; without it,
// or with an old one, only for an hour.
func TestStaticCaching(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	ver := staticRef.FindStringSubmatch(b.get("/login").body)[2]
	const file = "/static/vendor/frappe-website.css"
	for _, tc := range []struct {
		url       string
		immutable bool
	}{
		{file + "?v=" + ver, true},
		{file, false},
		{file + "?v=0000000000", false},
	} {
		r := b.get(tc.url)
		cc := r.hdr.Get("Cache-Control")
		if r.code != 200 {
			t.Fatalf("%s: %d", tc.url, r.code)
		}
		if tc.immutable && cc != "public, max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control %q, want a year, immutable", tc.url, cc)
		}
		if !tc.immutable && cc != "public, max-age=3600" {
			t.Errorf("%s: Cache-Control %q, want an hour", tc.url, cc)
		}
	}
	// Revalidation still works.
	req, _ := http.NewRequest("GET", e.srv.URL+file, nil)
	req.Header.Set("If-Modified-Since", "Tue, 01 Jan 2030 00:00:00 GMT")
	if r := b.do(req); r.code != 304 {
		t.Fatalf("revalidation: %d", r.code)
	}
}

// Every static file a template names goes through asset, and exists.
func TestTemplatesVersionStaticLinks(t *testing.T) {
	root := filepath.Join("..", "..")
	viaAsset := regexp.MustCompile(`\{\{-?\s*asset\s+"(/static/[^"]+)"\s*-?\}\}`)
	err := filepath.WalkDir(filepath.Join(root, "templates"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".html") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		src := string(b)
		for _, m := range viaAsset.FindAllStringSubmatch(src, -1) {
			if _, err := os.Stat(filepath.Join(root, m[1])); err != nil {
				t.Errorf("%s: asset %s does not exist", p, m[1])
			}
		}
		rest := viaAsset.ReplaceAllString(src, "")
		if i := strings.Index(rest, "/static/"); i >= 0 {
			t.Errorf("%s: static link not through asset: %q", p, rest[i:min(len(rest), i+60)])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Third-party files come only from jsDelivr, at an exact version, and a
// script or stylesheet tag for one carries Subresource Integrity, so a
// changed file on the CDN is refused by the browser.
func TestExternalResourcesArePinned(t *testing.T) {
	root := filepath.Join("..", "..")
	external := regexp.MustCompile(`https://[^\s"'()\x60]+`)
	pinned := regexp.MustCompile(`^https://cdn\.jsdelivr\.net/(npm/(@[a-z0-9_-]+/)?[a-z0-9._-]+@\d+\.\d+\.\d+|gh/[a-z0-9-]+/[a-z0-9-]+@v\d+\.\d+(\.\d+)?)/`)
	tag := regexp.MustCompile(`<(script|link)\b[^>]*\b(src|href)="https://[^"]*"[^>]*>`)
	files := []string{}
	for _, glob := range []string{"templates/*.html", "templates/*/*.html", "templates/*/*/*.html", "static/js/*.js", "static/css/*.css", "static/vendor/frappe-website.css"} {
		m, _ := filepath.Glob(filepath.Join(root, glob))
		files = append(files, m...)
	}
	cdn := 0
	for _, p := range files {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, m := range tag.FindAllString(src, -1) {
			// Razorpay's checkout must load from Razorpay, unversioned.
			if strings.Contains(m, `src="https://checkout.razorpay.com/v1/checkout.js"`) {
				continue
			}
			if !strings.Contains(m, `integrity="sha384-`) || !strings.Contains(m, `crossorigin="anonymous"`) {
				t.Errorf("%s: external tag without integrity and crossorigin: %s", p, m)
			}
		}
		for _, u := range external.FindAllString(src, -1) {
			if !strings.Contains(u, "cdn.jsdelivr.net") {
				continue // links and text, not resources
			}
			cdn++
			if !pinned.MatchString(u) {
				t.Errorf("%s: CDN file without an exact version: %s", p, u)
			}
		}
	}
	if cdn == 0 {
		t.Fatal("no CDN files found; the test is looking in the wrong place")
	}
}
