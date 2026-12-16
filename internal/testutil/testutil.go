// Package testutil gives tests a real PostgreSQL database with the Invigil
// schema installed, plus a controllable clock.
//
// Each test package gets its own schema inside the test database, so packages
// can run in parallel. Set INVIGIL_TEST_DB to a DSN to override the default.
// When the database is unreachable tests are skipped, unless
// INVIGIL_TEST_DB_REQUIRED=1 (set in CI), in which case they fail.
package testutil

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/stuffbin"

	"github.com/lebmatter/invigil/internal/store"
)

// DefaultDSN points at the local throwaway test container.
const DefaultDSN = "postgres://invigil:invigil@127.0.0.1:5433/invigil_test?sslmode=disable"

// DB is a test database bound to a private schema.
type DB struct {
	*sqlx.DB
	Queries *store.Queries
	FS      stuffbin.FileSystem
	schema  string
	admin   *sqlx.DB
}

// RootDir returns the repository root.
func RootDir() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// FS returns a filesystem over the repository's embedded assets, the same
// paths the stuffed binary serves.
func FS(tb testing.TB) stuffbin.FileSystem {
	tb.Helper()
	root := RootDir()
	paths := []string{}
	for _, p := range []string{"schema.sql", "queries.sql", "config.sample.toml", "static", "templates"} {
		if _, err := os.Stat(filepath.Join(root, p)); err == nil {
			paths = append(paths, filepath.Join(root, p)+":/"+p)
		}
	}
	fs, err := stuffbin.NewLocalFS("/", paths...)
	if err != nil {
		tb.Fatalf("loading local fs: %v", err)
	}
	return fs
}

func dsn() string {
	if v := os.Getenv("INVIGIL_TEST_DB"); v != "" {
		return v
	}
	return DefaultDSN
}

func withSearchPath(dsn, schema string) (string, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return "", err
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// NewDB creates a fresh schema, installs the Invigil tables and prepares the
// queries. Call it once per package (from TestMain or a sync.Once) and use
// Reset between tests. Close drops the schema.
func NewDB(tb testing.TB) *DB {
	tb.Helper()
	admin, err := sqlx.Connect("postgres", dsn())
	if err != nil {
		if os.Getenv("INVIGIL_TEST_DB_REQUIRED") == "1" {
			tb.Fatalf("test database unreachable: %v", err)
		}
		tb.Skipf("test database unreachable (set INVIGIL_TEST_DB): %v", err)
	}

	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	schema := "t_" + hex.EncodeToString(b)
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		tb.Fatalf("creating schema: %v", err)
	}

	sdsn, err := withSearchPath(dsn(), schema)
	if err != nil {
		tb.Fatal(err)
	}
	db, err := store.Connect(sdsn, 8, 4)
	if err != nil {
		tb.Fatalf("connecting with schema: %v", err)
	}

	fs := FS(tb)
	if err := store.InstallSchema(db, fs); err != nil {
		tb.Fatal(err)
	}
	q, err := store.LoadQueries(db, fs)
	if err != nil {
		tb.Fatal(err)
	}
	return &DB{DB: db, Queries: q, FS: fs, schema: schema, admin: admin}
}

// Close drops the private schema and closes the connections.
func (d *DB) Close() {
	d.DB.Close()
	d.admin.Exec(`DROP SCHEMA IF EXISTS ` + d.schema + ` CASCADE`)
	d.admin.Close()
}

// Reset empties every table so a test starts from a clean database.
func (d *DB) Reset(tb testing.TB) {
	tb.Helper()
	var tables []string
	if err := d.Select(&tables, `SELECT tablename FROM pg_tables WHERE schemaname = $1`, d.schema); err != nil {
		tb.Fatalf("listing tables: %v", err)
	}
	if len(tables) == 0 {
		return
	}
	if _, err := d.Exec(`TRUNCATE ` + strings.Join(tables, ", ") + ` RESTART IDENTITY CASCADE`); err != nil {
		tb.Fatalf("truncating: %v", err)
	}
}

// Clock is a settable clock for deterministic time-based tests.
type Clock struct {
	mu sync.Mutex
	t  time.Time
}

// NewClock returns a clock fixed at t.
func NewClock(t time.Time) *Clock { return &Clock{t: t} }

// Now returns the current fake time.
func (c *Clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

// Set moves the clock to t.
func (c *Clock) Set(t time.Time) {
	c.mu.Lock()
	c.t = t
	c.mu.Unlock()
}

// Advance moves the clock forward by d.
func (c *Clock) Advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// Email returns a unique address for test users.
func Email(prefix string) string {
	b := make([]byte, 4)
	rand.Read(b)
	return fmt.Sprintf("%s-%s@example.com", prefix, hex.EncodeToString(b))
}

// Uploads is an in-memory upload store for tests.
type Uploads struct {
	mu    sync.Mutex
	Files map[string][]byte
	// FailPut makes Put fail, to test error paths.
	FailPut bool
}

// NewUploads returns an empty in-memory store.
func NewUploads() *Uploads { return &Uploads{Files: map[string][]byte{}} }

// Provider names the store.
func (u *Uploads) Provider() string { return "memory" }

// Put stores a file.
func (u *Uploads) Put(name string, data []byte, _ string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.FailPut {
		return fmt.Errorf("testutil: put failed")
	}
	u.Files[name] = append([]byte{}, data...)
	return nil
}

// Get returns a file.
func (u *Uploads) Get(name string) ([]byte, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	b, ok := u.Files[name]
	if !ok {
		return nil, os.ErrNotExist
	}
	return b, nil
}

// Delete removes a file.
func (u *Uploads) Delete(name string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.Files, name)
	return nil
}

// Len returns the number of stored files.
func (u *Uploads) Len() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.Files)
}

// PNG is a minimal byte sequence recognised as a PNG image.
var PNG = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR-test-image")
