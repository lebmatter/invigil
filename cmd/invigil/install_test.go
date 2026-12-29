package main

import (
	"io"
	"log"
	"testing"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/config"
	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
)

// --install mints a set-password link while the admin has no password, and
// none once they have one: every upgrade runs --install, and a fresh link in
// its log would reset the admin's password for whoever reads it.
func TestInstallAdminLink(t *testing.T) {
	tdb := testutil.NewDB(t)
	defer tdb.Close()
	co := core.New(tdb.DB, tdb.Queries, core.Opt{BcryptCost: bcrypt.MinCost})
	cfg := &config.Config{}
	lo := log.New(io.Discard, "", 0)
	tokens := func() (n int) {
		if err := tdb.Get(&n, `SELECT COUNT(*) FROM password_tokens`); err != nil {
			t.Fatal(err)
		}
		return n
	}

	if err := runInstall(co, cfg, "admin@example.com", lo); err != nil {
		t.Fatal(err)
	}
	if tokens() != 1 {
		t.Fatalf("%d links for a new admin, want 1", tokens())
	}
	// Run again before they chose a password: they get another link.
	if err := runInstall(co, cfg, "admin@example.com", lo); err != nil {
		t.Fatal(err)
	}
	if tokens() != 2 {
		t.Fatalf("%d links, want 2", tokens())
	}
	u, err := co.GetUserByEmail("admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := co.SetPassword(u.ID, "a-good-password-1"); err != nil {
		t.Fatal(err)
	}
	before := tokens()
	if err := runInstall(co, cfg, "admin@example.com", lo); err != nil {
		t.Fatal(err)
	}
	if tokens() != before {
		t.Fatal("an upgrade minted a set-password link for an admin who has a password")
	}
}
