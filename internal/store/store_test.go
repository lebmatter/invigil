package store_test

import (
	"testing"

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
