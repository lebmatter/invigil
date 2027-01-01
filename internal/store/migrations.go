package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"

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
var Migrations = []Migration{
	{ID: 1, Name: "team grants per channel; team API tokens", Up: teamGrantsPerChannel},
	{ID: 2, Name: "certificate templates are Typst: html_template becomes source", Up: certificateTemplateSource},
	{ID: 3, Name: "user_imports becomes bulk_imports, the history of every import", Up: bulkImports},
	{ID: 4, Name: "messages may be recording quality notes", Up: recordingQualityNotes},
	{ID: 5, Name: "exams choose which proctoring warnings end the exam", Up: proctorRules},
	{ID: 6, Name: "email_outbox becomes outbox, with a type for each channel", Up: outboxTypes},
	{ID: 7, Name: "outbox messages have a priority", Up: outboxPriority},
	{ID: 8, Name: "a paper never holds a question twice", Up: uniqueAnswerQuestions},
	{ID: 9, Name: "certificates may be a training's: exam, schedule and submission are optional", Up: trainingCertificates},
	{ID: 10, Name: "exams have no Training mode, and always refuse paste into written answers", Up: noTrainingMode},
}

// uniqueAnswerQuestions makes a question appear at most once in a paper.
// A paper that already holds one twice is not changed: the upgrade stops
// and names it, for someone to look at.
// noTrainingMode drops the exam mode and the paste setting only Training
// exams could turn off. Trainings are their own records now; an exam that
// was in Training mode stays an exam. Its proctoring tools were kept off
// while it was one, so it keeps running as it did, except that paste is
// refused like on every exam.
func noTrainingMode(tx *sqlx.Tx) error {
	_, err := tx.Exec(`ALTER TABLE exams DROP COLUMN IF EXISTS exam_mode, DROP COLUMN IF EXISTS disable_copy_paste`)
	return err
}

// trainingCertificates lets a certificate have no exam, schedule or
// submission: a training's has none. schema.sql then adds its training
// columns, after the trainings tables it refers to.
func trainingCertificates(tx *sqlx.Tx) error {
	_, err := tx.Exec(`ALTER TABLE certificates ALTER COLUMN exam_id DROP NOT NULL,
		ALTER COLUMN schedule_id DROP NOT NULL, ALTER COLUMN submission_id DROP NOT NULL`)
	return err
}

func uniqueAnswerQuestions(tx *sqlx.Tx) error {
	var subs []string
	if err := tx.Select(&subs, `SELECT DISTINCT submission_id FROM answers
		GROUP BY submission_id, question_id HAVING COUNT(*) > 1 ORDER BY submission_id LIMIT 20`); err != nil {
		return err
	}
	if len(subs) > 0 {
		return fmt.Errorf("these submissions hold a question more than once; fix them before upgrading: %s", strings.Join(subs, ", "))
	}
	_, err := tx.Exec(`CREATE UNIQUE INDEX IF NOT EXISTS idx_answers_submission_question ON answers (submission_id, question_id)`)
	return err
}

// outboxPriority adds the outbox's priority, normal for every message so
// far, and replaces the index of pending messages with one in the order
// they are now taken: by priority, then age.
func outboxPriority(tx *sqlx.Tx) error {
	for _, q := range []string{
		`ALTER TABLE outbox ADD COLUMN IF NOT EXISTS priority SMALLINT NOT NULL DEFAULT 1 CHECK (priority BETWEEN 0 AND 2)`,
		`DROP INDEX IF EXISTS idx_outbox_pending`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// outboxTypes renames email_outbox to outbox, with its sequence, indexes
// and constraints, and adds the type of each message: every one so far is
// an email.
func outboxTypes(tx *sqlx.Tx) error {
	var old bool
	if err := tx.QueryRowx(`SELECT to_regclass('email_outbox') IS NOT NULL`).Scan(&old); err != nil {
		return err
	}
	if !old {
		return nil
	}
	for _, q := range []string{
		`ALTER TABLE email_outbox RENAME TO outbox`,
		`ALTER SEQUENCE IF EXISTS email_outbox_id_seq RENAME TO outbox_id_seq`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	// Constraint names (the primary key's is its index's) keep the old
	// table's name until renamed.
	var names []string
	if err := tx.Select(&names, `SELECT conname FROM pg_constraint
		WHERE conrelid = 'outbox'::regclass AND conname LIKE 'email\_outbox\_%'`); err != nil {
		return err
	}
	for _, n := range names {
		if _, err := tx.Exec(`ALTER TABLE outbox RENAME CONSTRAINT ` + quoteIdent(n) + ` TO ` +
			quoteIdent(strings.TrimPrefix(n, "email_"))); err != nil {
			return err
		}
	}
	_, err := tx.Exec(`ALTER TABLE outbox ADD COLUMN IF NOT EXISTS type TEXT NOT NULL DEFAULT 'email' CHECK (type IN ('email'))`)
	return err
}

// quoteIdent quotes a name for SQL.
func quoteIdent(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// proctorRules adds the exam's auto-termination rules (models.ProctorRules)
// with their defaults: a lost webcam or face ends the exam after 60
// seconds, monitor changes and fullscreen exits only warn.
func proctorRules(tx *sqlx.Tx) error {
	_, err := tx.Exec(`ALTER TABLE exams
		ADD COLUMN IF NOT EXISTS monitor_change_terminate  BOOLEAN NOT NULL DEFAULT FALSE,
		ADD COLUMN IF NOT EXISTS max_monitor_changes       INT NOT NULL DEFAULT 3 CHECK (max_monitor_changes BETWEEN 1 AND 100),
		ADD COLUMN IF NOT EXISTS fullscreen_exit_terminate BOOLEAN NOT NULL DEFAULT FALSE,
		ADD COLUMN IF NOT EXISTS max_fullscreen_exits      INT NOT NULL DEFAULT 5 CHECK (max_fullscreen_exits BETWEEN 1 AND 100),
		ADD COLUMN IF NOT EXISTS no_webcam_terminate       BOOLEAN NOT NULL DEFAULT TRUE,
		ADD COLUMN IF NOT EXISTS no_webcam_seconds         INT NOT NULL DEFAULT 60 CHECK (no_webcam_seconds BETWEEN 10 AND 600),
		ADD COLUMN IF NOT EXISTS no_face_terminate         BOOLEAN NOT NULL DEFAULT TRUE,
		ADD COLUMN IF NOT EXISTS no_face_seconds           INT NOT NULL DEFAULT 60 CHECK (no_face_seconds BETWEEN 10 AND 600)`)
	return err
}

// recordingQualityNotes lets messages.warning_type be 'recordingquality':
// the proctor's note that a candidate's webcam recording changed quality.
func recordingQualityNotes(tx *sqlx.Tx) error {
	for _, q := range []string{
		`ALTER TABLE messages DROP CONSTRAINT IF EXISTS messages_warning_type_check`,
		`ALTER TABLE messages ADD CONSTRAINT messages_warning_type_check
			CHECK (warning_type IN ('tabchange', 'monitorchange', 'nowebcam', 'noface', 'nofacetimeout',
			                        'nowebcamtimeout', 'fullscreenexit', 'screencapturelost',
			                        'noscreencapturetimeout', 'recordingquality', 'other'))`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// bulkImports renames user_imports to bulk_imports and adds what the import
// history shows: the kind of file, what it went into and its name. Imports
// into a batch become kind batch_users.
func bulkImports(tx *sqlx.Tx) error {
	var old bool
	if err := tx.QueryRowx(`SELECT to_regclass('user_imports') IS NOT NULL`).Scan(&old); err != nil {
		return err
	}
	if !old {
		return nil
	}
	for _, q := range []string{
		`ALTER TABLE user_imports RENAME TO bulk_imports`,
		`ALTER SEQUENCE IF EXISTS user_imports_id_seq RENAME TO bulk_imports_id_seq`,
		`ALTER INDEX IF EXISTS user_imports_pkey RENAME TO bulk_imports_pkey`,
		`ALTER INDEX IF EXISTS idx_user_imports_open RENAME TO idx_bulk_imports_open`,
		`ALTER INDEX IF EXISTS idx_user_imports_batch RENAME TO idx_bulk_imports_batch`,
		`ALTER TABLE bulk_imports ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'users'
			CHECK (kind IN ('users', 'batch_users', 'questions', 'exam'))`,
		`ALTER TABLE bulk_imports ADD COLUMN IF NOT EXISTS target TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE bulk_imports ADD COLUMN IF NOT EXISTS filename TEXT NOT NULL DEFAULT ''`,
		`UPDATE bulk_imports SET kind = 'batch_users', target = batch_id WHERE batch_id IS NOT NULL`,
	} {
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// certificateTemplateSource renames certificate_templates.html_template to
// source. The HTML in it is turned into Typst by --install and --upgrade,
// which add the default templates (core.InstallDefaultCertificateTemplate).
func certificateTemplateSource(tx *sqlx.Tx) error {
	var old bool
	if err := tx.QueryRowx(`SELECT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'certificate_templates' AND column_name = 'html_template')`).Scan(&old); err != nil {
		return err
	}
	if !old {
		return nil
	}
	_, err := tx.Exec(`ALTER TABLE certificate_templates RENAME COLUMN html_template TO source`)
	return err
}

// teamGrantsPerChannel moves the MCP grants of mcp_team_grants to
// team_grants (channel 'mcp'), and lets api_tokens hold team tokens, which
// have no user. A database from before MCP access has neither table, and
// schema.sql makes them.
func teamGrantsPerChannel(tx *sqlx.Tx) error {
	var grants, tokens bool
	if err := tx.QueryRowx(`SELECT to_regclass('mcp_team_grants') IS NOT NULL, to_regclass('api_tokens') IS NOT NULL`).Scan(&grants, &tokens); err != nil {
		return err
	}
	if grants {
		for _, q := range []string{
			`CREATE TABLE IF NOT EXISTS team_grants (
				team_id      TEXT NOT NULL REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
				channel      TEXT NOT NULL CHECK (channel IN ('mcp', 'api')),
				permissions  TEXT[] NOT NULL DEFAULT '{}',
				enabled      BOOLEAN NOT NULL DEFAULT TRUE,
				max_ttl_days INT NOT NULL DEFAULT 30 CHECK (max_ttl_days IN (7, 30, 90, 180, 365)),
				updated_by   BIGINT REFERENCES users(id) ON DELETE SET NULL,
				updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
				PRIMARY KEY (team_id, channel))`,
			`INSERT INTO team_grants (team_id, channel, permissions, enabled, max_ttl_days, updated_by, updated_at)
			 SELECT team_id, 'mcp', permissions, enabled, max_ttl_days, updated_by, updated_at FROM mcp_team_grants
			 ON CONFLICT DO NOTHING`,
			`DROP TABLE mcp_team_grants`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
	}
	if tokens {
		for _, q := range []string{
			`ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS kind TEXT NOT NULL DEFAULT 'personal' CHECK (kind IN ('personal', 'team'))`,
			`ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS channel TEXT NOT NULL DEFAULT 'mcp' CHECK (channel IN ('mcp', 'api'))`,
			`ALTER TABLE api_tokens ADD COLUMN IF NOT EXISTS created_by BIGINT REFERENCES users(id) ON DELETE SET NULL`,
			`ALTER TABLE api_tokens ALTER COLUMN user_id DROP NOT NULL`,
			`UPDATE api_tokens SET created_by = user_id WHERE created_by IS NULL`,
			`ALTER TABLE api_tokens DROP CONSTRAINT IF EXISTS api_tokens_kind`,
			`ALTER TABLE api_tokens ADD CONSTRAINT api_tokens_kind CHECK (
				(kind = 'personal' AND user_id IS NOT NULL AND channel = 'mcp')
				OR (kind = 'team' AND user_id IS NULL AND channel = 'api'))`,
		} {
			if _, err := tx.Exec(q); err != nil {
				return err
			}
		}
	}
	return nil
}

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
