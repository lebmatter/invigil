// Package store opens the database, installs the schema and prepares the
// named queries from queries.sql.
package store

import (
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/goyesql/v2"
	goyesqlx "github.com/knadh/goyesql/v2/sqlx"
	"github.com/knadh/stuffbin"
	_ "github.com/lib/pq" // Postgres driver.
)

// Connect opens a connection pool and verifies it.
func Connect(dsn string, maxOpen, maxIdle int) (*sqlx.DB, error) {
	db, err := sqlx.Connect("postgres", dsn)
	if err != nil {
		return nil, fmt.Errorf("connecting to database: %w", err)
	}
	if maxOpen > 0 {
		db.SetMaxOpenConns(maxOpen)
	}
	if maxIdle > 0 {
		db.SetMaxIdleConns(maxIdle)
	}
	db.SetConnMaxLifetime(30 * time.Minute)
	return db, nil
}

// InstallSchema runs schema.sql. The file is idempotent (IF NOT EXISTS).
func InstallSchema(db *sqlx.DB, fs stuffbin.FileSystem) error {
	b, err := fs.Read("/schema.sql")
	if err != nil {
		return fmt.Errorf("reading schema.sql: %w", err)
	}
	if _, err := db.Exec(string(b)); err != nil {
		return fmt.Errorf("applying schema: %w", err)
	}
	return nil
}

// LoadQueries parses queries.sql and prepares every query against db. A query
// that does not compile fails here rather than at request time.
func LoadQueries(db *sqlx.DB, fs stuffbin.FileSystem) (*Queries, error) {
	b, err := fs.Read("/queries.sql")
	if err != nil {
		return nil, fmt.Errorf("reading queries.sql: %w", err)
	}
	qm, err := goyesql.ParseBytes(b)
	if err != nil {
		return nil, fmt.Errorf("parsing queries.sql: %w", err)
	}
	var q Queries
	if err := goyesqlx.ScanToStruct(&q, qm, db.Unsafe()); err != nil {
		return nil, fmt.Errorf("preparing queries: %w", err)
	}
	q.names = make(map[string]struct{}, len(qm))
	for name := range qm {
		q.names[string(name)] = struct{}{}
	}
	return &q, nil
}
