package store_test

import (
	"errors"
	"net/url"
	"os"
	"testing"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/internal/testutil"
)

// Every query in queries.sql must compile against the schema and be bound to
// a field, and installing the schema twice must be harmless.
func TestSchemaAndQueries(t *testing.T) {
	db := testutil.NewDB(t)
	defer db.Close()

	if unbound := db.Queries.Unbound(); len(unbound) > 0 {
		t.Fatalf("queries in queries.sql without a Queries field: %v", unbound)
	}
	if err := store.InstallSchema(db.DB, db.FS); err != nil {
		t.Fatalf("schema is not idempotent: %v", err)
	}

	var n int
	if err := db.Get(&n, `SELECT COUNT(*) FROM pg_tables WHERE schemaname = current_schema()`); err != nil {
		t.Fatal(err)
	}
	if n < 30 {
		t.Fatalf("expected the full schema, found %d tables", n)
	}
}

func TestConnectError(t *testing.T) {
	if _, err := store.Connect("postgres://nobody:x@127.0.0.1:1/none?sslmode=disable&connect_timeout=1", 1, 1); err == nil {
		t.Fatal("expected a connection error")
	}
}

// Session limits given as startup parameters in the DSN (config.AppDSN)
// reach Postgres, and a statement over the limit is cancelled.
func TestSessionTimeoutsFromDSN(t *testing.T) {
	dsn := os.Getenv("INVIGIL_TEST_DB")
	if dsn == "" {
		dsn = testutil.DefaultDSN
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("statement_timeout", "200")
	q.Set("idle_in_transaction_session_timeout", "60000")
	u.RawQuery = q.Encode()
	db, err := store.Connect(u.String(), 1, 1)
	if err != nil {
		if os.Getenv("INVIGIL_TEST_DB_REQUIRED") == "1" {
			t.Fatalf("test database unreachable: %v", err)
		}
		t.Skipf("test database unreachable: %v", err)
	}
	defer db.Close()

	var st, idle string
	if err := db.Get(&st, `SHOW statement_timeout`); err != nil {
		t.Fatal(err)
	}
	if err := db.Get(&idle, `SHOW idle_in_transaction_session_timeout`); err != nil {
		t.Fatal(err)
	}
	if st != "200ms" || idle != "1min" {
		t.Fatalf("session limits not applied: statement_timeout=%s idle=%s", st, idle)
	}
	_, err = db.Exec(`SELECT pg_sleep(2)`)
	var pe *pq.Error
	if !errors.As(err, &pe) || pe.Code != "57014" {
		t.Fatalf("slow statement not cancelled: %v", err)
	}
}
