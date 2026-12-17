package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"

	"github.com/jmoiron/sqlx"
	"github.com/knadh/stuffbin"
)

// Upgrades.
//
// schema.sql always describes the current database, and --install runs it
// on an empty one. It only creates what is missing, so a release that
// changes something that already exists (renames or drops a column, changes
// a type, rewrites rows) adds a Migration to Migrations. --upgrade runs the
// migrations a database has not had yet, oldest first and each in its own
// transaction, then schema.sql for whatever is new. Which migrations a
// database has had is kept in schema_migrations. A database made by
// --install starts with all of them marked, as schema.sql already has their
// result.

// Migration is one change to a database made by an earlier release.
type Migration struct {
	// ID orders the migrations. It is never reused or changed once a
	// release has carried it.
	ID int
	// Name says what it does, for the log.
	Name string
	// Up makes the change. It must leave alone a database that already
	// has it where it can, as the last step of an upgrade is schema.sql.
	Up func(tx *sqlx.Tx) error
}

// Migrations are the migrations of this release, in order. Add new ones at
// the end, with the next ID.
var Migrations = []Migration{}

// migrationLock is the advisory lock held while upgrading, so that two
// upgrades started at once do not run the same migration.
const migrationLock = 0x696e7669 // "invi"

const migrationsTable = `CREATE TABLE IF NOT EXISTS schema_migrations (
    id         INT PRIMARY KEY,
    name       TEXT NOT NULL,
    applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
)`

// execer is what a migration step needs of a connection or a transaction.
type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryRowxContext(ctx context.Context, query string, args ...any) *sqlx.Row
	SelectContext(ctx context.Context, dest any, query string, args ...any) error
}

func checkMigrations(list []Migration) error {
	for i, m := range list {
		if m.ID <= 0 || m.Name == "" || m.Up == nil {
			return fmt.Errorf("migration %d is incomplete", m.ID)
		}
		if i > 0 && m.ID <= list[i-1].ID {
			return fmt.Errorf("migration %d (%s) is out of order", m.ID, m.Name)
		}
	}
	return nil
}

// installed reports whether the database has Invigil's tables.
func installed(ctx context.Context, db execer) (bool, error) {
	var ok bool
	err := db.QueryRowxContext(ctx, `SELECT to_regclass('users') IS NOT NULL`).Scan(&ok)
	return ok, err
}

// Installed reports whether the database has Invigil's tables.
func Installed(db *sqlx.DB) (bool, error) {
	return installed(context.Background(), db)
}

// applied returns the ids of the migrations the database has had.
func applied(ctx context.Context, db execer) (map[int]bool, error) {
	var exists bool
	if err := db.QueryRowxContext(ctx, `SELECT to_regclass('schema_migrations') IS NOT NULL`).Scan(&exists); err != nil {
		return nil, err
	}
	out := map[int]bool{}
	if !exists {
		// A database from before there were migrations has had none.
		return out, nil
	}
	var ids []int
	if err := db.SelectContext(ctx, &ids, `SELECT id FROM schema_migrations`); err != nil {
		return nil, err
	}
	for _, id := range ids {
		out[id] = true
	}
	return out, nil
}

// pending returns the migrations of list the database has not had. It is an
// error for the database to have had one that list does not know: it was
// upgraded by a newer release than this one.
func pending(ctx context.Context, db execer, list []Migration) ([]Migration, error) {
	if err := checkMigrations(list); err != nil {
		return nil, err
	}
	done, err := applied(ctx, db)
	if err != nil {
		return nil, err
	}
	var out []Migration
	for _, m := range list {
		if !done[m.ID] {
			out = append(out, m)
		}
		delete(done, m.ID)
	}
	if len(done) > 0 {
		unknown := make([]int, 0, len(done))
		for id := range done {
			unknown = append(unknown, id)
		}
		sort.Ints(unknown)
		return nil, fmt.Errorf("the database has had migrations this version does not know (%v): it was upgraded by a newer release", unknown)
	}
	return out, nil
}

// Pending returns the migrations of list that the database still needs.
func Pending(db *sqlx.DB, list []Migration) ([]Migration, error) {
	return pending(context.Background(), db, list)
}

// Install runs schema.sql, which creates what is missing. On a database
// that had no tables, every migration of list is marked as had: schema.sql
// already holds their result. It reports whether the database was empty.
func Install(db *sqlx.DB, fs stuffbin.FileSystem, list []Migration) (bool, error) {
	if err := checkMigrations(list); err != nil {
		return false, err
	}
	ctx := context.Background()
	had, err := installed(ctx, db)
	if err != nil {
		return false, err
	}
	if err := InstallSchema(db, fs); err != nil {
		return false, err
	}
	if _, err := db.ExecContext(ctx, migrationsTable); err != nil {
		return false, err
	}
	if had {
		return false, nil
	}
	for _, m := range list {
		if _, err := db.ExecContext(ctx, `INSERT INTO schema_migrations (id, name) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`, m.ID, m.Name); err != nil {
			return true, err
		}
	}
	return true, nil
}

// ErrNotInstalled is returned by Upgrade for a database without tables.
var ErrNotInstalled = errors.New("the database has no Invigil tables: run with --install")

// Upgrade brings an installed database up to this release: the migrations
// of list it has not had, in order, then schema.sql. Each migration is
// committed together with the note that it was run, so an upgrade that
// fails part-way carries on from the migration that failed when it is run
// again. It returns the migrations that were run.
func Upgrade(ctx context.Context, db *sqlx.DB, fs stuffbin.FileSystem, list []Migration, logf func(format string, args ...any)) ([]Migration, error) {
	// One connection throughout: the advisory lock belongs to it.
	conn, err := db.Connx(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if ok, err := installed(ctx, conn); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrNotInstalled
	}
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, migrationLock); err != nil {
		return nil, err
	}
	defer conn.ExecContext(context.WithoutCancel(ctx), `SELECT pg_advisory_unlock($1)`, migrationLock)

	if _, err := conn.ExecContext(ctx, migrationsTable); err != nil {
		return nil, err
	}
	todo, err := pending(ctx, conn, list)
	if err != nil {
		return nil, err
	}
	var ran []Migration
	for _, m := range todo {
		logf("upgrade: migration %d: %s", m.ID, m.Name)
		tx, err := conn.BeginTxx(ctx, nil)
		if err != nil {
			return ran, err
		}
		if err := m.Up(tx); err != nil {
			tx.Rollback()
			return ran, fmt.Errorf("migration %d (%s): %w", m.ID, m.Name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations (id, name) VALUES ($1, $2)`, m.ID, m.Name); err != nil {
			tx.Rollback()
			return ran, fmt.Errorf("migration %d (%s): %w", m.ID, m.Name, err)
		}
		if err := tx.Commit(); err != nil {
			return ran, fmt.Errorf("migration %d (%s): %w", m.ID, m.Name, err)
		}
		ran = append(ran, m)
	}

	b, err := fs.Read("/schema.sql")
	if err != nil {
		return ran, fmt.Errorf("reading schema.sql: %w", err)
	}
	if _, err := conn.ExecContext(ctx, string(b)); err != nil {
		return ran, fmt.Errorf("applying schema: %w", err)
	}
	return ran, nil
}
