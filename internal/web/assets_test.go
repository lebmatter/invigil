package web

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/knadh/stuffbin"
)

// The asset version follows the contents of the static files, and nothing
// else: the same files give the same version, a changed file a new one.
func TestAssetVersion(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	version := func() string {
		t.Helper()
		fs, err := stuffbin.NewLocalFS("/", filepath.Join(dir, "static")+":/static", filepath.Join(dir, "templates")+":/templates")
		if err != nil {
			t.Fatal(err)
		}
		v, err := assetVersion(fs)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	write("static/js/a.js", "one")
	write("static/css/b.css", "two")
	write("templates/x.html", "page")
	v1 := version()
	if len(v1) != 12 || v1 != version() {
		t.Fatalf("version %q is not stable", v1)
	}
	write("templates/x.html", "another page")
	if version() != v1 {
		t.Fatal("a template change moved the asset version")
	}
	write("static/js/a.js", "one, changed")
	if version() == v1 {
		t.Fatal("a static file change kept the asset version")
	}
}
