package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Typst returns the typst program for tests: INVIGIL_TEST_TYPST, else typst
// on PATH, else bin/typst of the repository (`make typst` puts it there).
// It returns "" when there is none.
func Typst() string {
	if p := os.Getenv("INVIGIL_TEST_TYPST"); p != "" {
		return p
	}
	if p, err := exec.LookPath("typst"); err == nil {
		return p
	}
	if p := filepath.Join(RootDir(), "bin", "typst"); isExec(p) {
		return p
	}
	return ""
}

// NeedTypst skips a test that draws certificates when there is no typst,
// or fails it when INVIGIL_TEST_TYPST_REQUIRED=1 (set in CI).
func NeedTypst(tb testing.TB) {
	tb.Helper()
	if Typst() != "" {
		return
	}
	if os.Getenv("INVIGIL_TEST_TYPST_REQUIRED") == "1" {
		tb.Fatal("typst not found (run make typst, or set INVIGIL_TEST_TYPST)")
	}
	tb.Skip("typst not found (run make typst, or set INVIGIL_TEST_TYPST)")
}

func isExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}
