package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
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

// PDF makes a PDF of the given number of pages with Typst, each page saying
// its number. It skips the test when there is no typst (NeedTypst).
func PDF(tb testing.TB, pages int) []byte {
	tb.Helper()
	NeedTypst(tb)
	dir := tb.TempDir()
	src := "#set page(width: 16cm, height: 9cm)\n#for i in range(1, " + strconv.Itoa(pages+1) +
		") { if i > 1 { pagebreak() }; [= Page #i] }\n"
	if err := os.WriteFile(filepath.Join(dir, "deck.typ"), []byte(src), 0o600); err != nil {
		tb.Fatal(err)
	}
	out := filepath.Join(dir, "deck.pdf")
	if b, err := exec.Command(Typst(), "compile", filepath.Join(dir, "deck.typ"), out).CombinedOutput(); err != nil {
		tb.Fatalf("typst: %v: %s", err, b)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		tb.Fatal(err)
	}
	return b
}
