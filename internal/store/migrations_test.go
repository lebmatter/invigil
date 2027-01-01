package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jmoiron/sqlx"

	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/internal/testutil"
)

// emptyDB returns a test database with no tables in it.
func emptyDB(t *testing.T) *testutil.DB {
	t.Helper()
	db := testutil.NewDB(t)
	t.Cleanup(db.Close)
	var schema string
	if err := db.Get(&schema, `SELECT current_schema()`); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(schema, "t_") {
		t.Fatalf("not a test schema: %q", schema)
	}
	if _, err := db.Exec(`DROP SCHEMA ` + schema + ` CASCADE; CREATE SCHEMA ` + schema); err != nil {
		t.Fatal(err)
	}
	return db
}

func appliedIDs(t *testing.T, db *testutil.DB) []int {
	t.Helper()
	var ids []int
	if err := db.Select(&ids, `SELECT id FROM schema_migrations ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	return ids
}

func sql(stmt string) func(*sqlx.Tx) error {
	return func(tx *sqlx.Tx) error {
		_, err := tx.Exec(stmt)
		return err
	}
}

func TestMigrationsOfThisRelease(t *testing.T) {
	seen := 0
	for _, m := range store.Migrations {
		if m.ID <= seen || m.Name == "" || m.Up == nil {
			t.Fatalf("migration %d (%q) is out of order or incomplete", m.ID, m.Name)
		}
		seen = m.ID
	}
}

func TestInstallAndUpgrade(t *testing.T) {
	db := emptyDB(t)
	ctx := context.Background()
	var log []string
	logf := func(format string, args ...any) { log = append(log, format) }

	if ok, err := store.Installed(db.DB); ok || err != nil {
		t.Fatalf("an empty database counts as installed: %v %v", ok, err)
	}
	// There is nothing to upgrade, and nothing waiting, in an empty database.
	if _, err := store.Upgrade(ctx, db.DB, db.FS, nil, logf); !errors.Is(err, store.ErrNotInstalled) {
		t.Fatalf("upgrading an empty database: %v", err)
	}

	ran := 0
	one := store.Migration{ID: 1, Name: "note", Up: func(tx *sqlx.Tx) error {
		ran++
		_, err := tx.Exec(`ALTER TABLE batches ADD COLUMN note TEXT NOT NULL DEFAULT ''`)
		return err
	}}

	// A new database starts with every migration marked: they are not run.
	fresh, err := store.Install(db.DB, db.FS, []store.Migration{one})
	if err != nil || !fresh {
		t.Fatalf("install: fresh=%v %v", fresh, err)
	}
	if ok, _ := store.Installed(db.DB); !ok {
		t.Fatal("not installed after install")
	}
	if ids := appliedIDs(t, db); len(ids) != 1 || ids[0] != 1 || ran != 0 {
		t.Fatalf("after install: applied %v, ran %d", ids, ran)
	}
	if todo, err := store.Pending(db.DB, []store.Migration{one}); err != nil || len(todo) != 0 {
		t.Fatalf("waiting after install: %v %v", todo, err)
	}

	// The next release brings two more. Installing again does not mark them.
	two := store.Migration{ID: 2, Name: "note on batches", Up: one.Up}
	three := store.Migration{ID: 3, Name: "fill note", Up: sql(`UPDATE batches SET note = 'migrated'`)}
	list := []store.Migration{one, two, three}
	if _, err := db.Exec(`INSERT INTO batches (id) VALUES ('Old batch')`); err != nil {
		t.Fatal(err)
	}
	if fresh, err := store.Install(db.DB, db.FS, list); err != nil || fresh {
		t.Fatalf("second install: fresh=%v %v", fresh, err)
	}
	todo, err := store.Pending(db.DB, list)
	if err != nil || len(todo) != 2 || todo[0].ID != 2 || todo[1].ID != 3 {
		t.Fatalf("waiting: %v %v", todo, err)
	}

	done, err := store.Upgrade(ctx, db.DB, db.FS, list, logf)
	if err != nil || len(done) != 2 || ran != 1 || len(log) != 2 {
		t.Fatalf("upgrade: %v, ran %d, log %v, %v", done, ran, log, err)
	}
	var note string
	if err := db.Get(&note, `SELECT note FROM batches WHERE id = 'Old batch'`); err != nil || note != "migrated" {
		t.Fatalf("migrations were not run in order: %q %v", note, err)
	}
	if ids := appliedIDs(t, db); len(ids) != 3 {
		t.Fatalf("applied: %v", ids)
	}
	// Once more changes nothing.
	if done, err := store.Upgrade(ctx, db.DB, db.FS, list, logf); err != nil || len(done) != 0 || ran != 1 {
		t.Fatalf("second upgrade: %v %v", done, err)
	}

	// An older binary does not run on a database a newer one has upgraded.
	if _, err := store.Pending(db.DB, []store.Migration{one}); err == nil || !strings.Contains(err.Error(), "newer release") {
		t.Fatalf("a database from a newer release: %v", err)
	}
	if _, err := store.Upgrade(ctx, db.DB, db.FS, []store.Migration{one}, logf); err == nil {
		t.Fatal("upgraded a database from a newer release")
	}
}

// A migration that fails changes nothing, and the upgrade carries on from it
// the next time.
func TestUpgradeFailure(t *testing.T) {
	db := emptyDB(t)
	ctx := context.Background()
	logf := func(string, ...any) {}
	if _, err := store.Install(db.DB, db.FS, nil); err != nil {
		t.Fatal(err)
	}
	broken := true
	list := []store.Migration{
		{ID: 1, Name: "first", Up: sql(`ALTER TABLE batches ADD COLUMN one INT`)},
		{ID: 2, Name: "second", Up: func(tx *sqlx.Tx) error {
			if _, err := tx.Exec(`ALTER TABLE batches ADD COLUMN two INT`); err != nil {
				return err
			}
			if broken {
				return errors.New("boom")
			}
			return nil
		}},
		{ID: 3, Name: "third", Up: sql(`ALTER TABLE batches ADD COLUMN three INT`)},
	}
	done, err := store.Upgrade(ctx, db.DB, db.FS, list, logf)
	if err == nil || !strings.Contains(err.Error(), "migration 2 (second): boom") || len(done) != 1 {
		t.Fatalf("failing upgrade: %v %v", done, err)
	}
	var cols []string
	q := `SELECT column_name::TEXT FROM information_schema.columns
	      WHERE table_schema = current_schema() AND table_name = 'batches' AND column_name IN ('one', 'two', 'three') ORDER BY 1`
	if err := db.Select(&cols, q); err != nil || len(cols) != 1 || cols[0] != "one" {
		t.Fatalf("columns after the failure: %v %v", cols, err)
	}
	if todo, _ := store.Pending(db.DB, list); len(todo) != 2 {
		t.Fatalf("waiting after the failure: %v", todo)
	}

	broken = false
	if done, err := store.Upgrade(ctx, db.DB, db.FS, list, logf); err != nil || len(done) != 2 {
		t.Fatalf("second try: %v %v", done, err)
	}
	if err := db.Select(&cols, q); err != nil || len(cols) != 3 {
		t.Fatalf("columns after the second try: %v %v", cols, err)
	}

	// A list that is out of order or incomplete is refused outright.
	for name, bad := range map[string][]store.Migration{
		"out of order": {list[1], list[0]},
		"repeated":     {list[0], list[0]},
		"no name":      {{ID: 9, Up: list[0].Up}},
		"no change":    {{ID: 9, Name: "x"}},
		"no id":        {{Name: "x", Up: list[0].Up}},
	} {
		if _, err := store.Pending(db.DB, bad); err == nil {
			t.Errorf("%s: accepted", name)
		}
		if _, err := store.Install(db.DB, db.FS, bad); err == nil {
			t.Errorf("%s: installed", name)
		}
	}
}

// A database from before there were migrations has had none of them.
func TestUpgradeFromBeforeMigrations(t *testing.T) {
	db := emptyDB(t)
	if err := store.InstallSchema(db.DB, db.FS); err != nil {
		t.Fatal(err)
	}
	list := []store.Migration{{ID: 1, Name: "first", Up: sql(`ALTER TABLE batches ADD COLUMN one INT`)}}
	if todo, err := store.Pending(db.DB, list); err != nil || len(todo) != 1 {
		t.Fatalf("waiting: %v %v", todo, err)
	}
	if todo, err := store.Pending(db.DB, nil); err != nil || len(todo) != 0 {
		t.Fatalf("waiting with no migrations: %v %v", todo, err)
	}
	if done, err := store.Upgrade(context.Background(), db.DB, db.FS, list, func(string, ...any) {}); err != nil || len(done) != 1 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	if ids := appliedIDs(t, db); len(ids) != 1 {
		t.Fatalf("applied: %v", ids)
	}
}

// Migration 1 moves the MCP grants of a database from before channels to
// team_grants, and keeps its tokens as personal MCP tokens.
func TestTeamGrantsPerChannel(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	// Back to the shape of the release before.
	for _, q := range []string{
		`DELETE FROM schema_migrations`,
		`DROP TABLE team_grants`,
		`CREATE TABLE mcp_team_grants (
			team_id TEXT PRIMARY KEY REFERENCES exam_teams(id) ON DELETE CASCADE ON UPDATE CASCADE,
			permissions TEXT[] NOT NULL DEFAULT '{}', enabled BOOLEAN NOT NULL DEFAULT TRUE,
			max_ttl_days INT NOT NULL DEFAULT 30 CHECK (max_ttl_days IN (7, 30, 90)),
			updated_by BIGINT REFERENCES users(id) ON DELETE SET NULL, updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`,
		`DELETE FROM api_tokens`,
		`ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_kind`,
		`ALTER TABLE api_tokens DROP COLUMN kind, DROP COLUMN channel, DROP COLUMN created_by`,
		`ALTER TABLE api_tokens ALTER COLUMN user_id SET NOT NULL`,
		`INSERT INTO exam_teams (id) VALUES ('Risk')`,
		`INSERT INTO users (id, email) VALUES (7, 'm@example.com')`,
		`INSERT INTO mcp_team_grants (team_id, permissions, enabled, max_ttl_days) VALUES ('Risk', '{exams:read}', TRUE, 90)`,
		`INSERT INTO api_tokens (id, user_id, team_id, label, token_hash, hint, permissions, expires_at)
		 VALUES ('t1', 7, 'Risk', 'agent', 'h', 'abcd', '{exams:read}', NOW() + INTERVAL '1 day')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations) {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var g struct {
		Channel string `db:"channel"`
		Perms   string `db:"permissions"`
		TTL     int    `db:"max_ttl_days"`
	}
	if err := db.Get(&g, `SELECT channel, permissions::TEXT AS permissions, max_ttl_days FROM team_grants WHERE team_id = 'Risk'`); err != nil ||
		g.Channel != "mcp" || g.Perms != "{exams:read}" || g.TTL != 90 {
		t.Fatalf("grant: %+v %v", g, err)
	}
	var gone bool
	if err := db.Get(&gone, `SELECT to_regclass('mcp_team_grants') IS NULL`); err != nil || !gone {
		t.Fatalf("old table stays: %v", err)
	}
	var tok struct {
		Kind    string `db:"kind"`
		Channel string `db:"channel"`
		By      int64  `db:"created_by"`
	}
	if err := db.Get(&tok, `SELECT kind, channel, created_by FROM api_tokens WHERE id = 't1'`); err != nil ||
		tok.Kind != "personal" || tok.Channel != "mcp" || tok.By != 7 {
		t.Fatalf("token: %+v %v", tok, err)
	}
	// A team token without a user is allowed now; a personal one is not.
	if _, err := db.Exec(`INSERT INTO api_tokens (id, kind, channel, team_id, label, token_hash, hint, expires_at)
		VALUES ('t2', 'team', 'api', 'Risk', 'lms', 'h2', 'efgh', NOW())`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO api_tokens (id, team_id, label, token_hash, hint, expires_at)
		VALUES ('t3', 'Risk', 'x', 'h3', 'ijkl', NOW())`); err == nil {
		t.Fatal("a personal token without a user")
	}
}

// Migration 2 renames certificate_templates.html_template to source and
// keeps what is in it.
func TestCertificateTemplateSource(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 2`,
		`ALTER TABLE certificate_templates RENAME COLUMN source TO html_template`,
		`INSERT INTO certificate_templates (id, html_template) VALUES ('Old', '<p>{{ .StudentName }}</p>')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-1 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var src string
	if err := db.Get(&src, `SELECT source FROM certificate_templates WHERE id = 'Old'`); err != nil || src != "<p>{{ .StudentName }}</p>" {
		t.Fatalf("source: %q %v", src, err)
	}
	// Run again on a database that has it, it changes nothing.
	tx, err := db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, m := range store.Migrations {
		if m.ID == 2 {
			if err := m.Up(tx); err != nil {
				t.Fatalf("second run: %v", err)
			}
		}
	}
}

// Migration 3 renames user_imports to bulk_imports, keeping its rows, and
// marks the imports into a batch as such.
func TestBulkImports(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	// Back to the shape of the release before.
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 3`,
		`DROP INDEX idx_bulk_imports_by`,
		`ALTER TABLE bulk_imports DROP COLUMN kind, DROP COLUMN target, DROP COLUMN filename`,
		`ALTER TABLE bulk_imports RENAME TO user_imports`,
		`ALTER SEQUENCE bulk_imports_id_seq RENAME TO user_imports_id_seq`,
		`ALTER INDEX bulk_imports_pkey RENAME TO user_imports_pkey`,
		`ALTER INDEX idx_bulk_imports_open RENAME TO idx_user_imports_open`,
		`ALTER INDEX idx_bulk_imports_batch RENAME TO idx_user_imports_batch`,
		`INSERT INTO batches (id) VALUES ('Cohort')`,
		`INSERT INTO user_imports (status, csv, total) VALUES ('Done', '', 3)`,
		`INSERT INTO user_imports (status, csv, total, batch_id) VALUES ('Running', 'email', 1, 'Cohort')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-2 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var rows []struct {
		ID     int64  `db:"id"`
		Kind   string `db:"kind"`
		Target string `db:"target"`
		Total  int    `db:"total"`
	}
	if err := db.Select(&rows, `SELECT id, kind, target, total FROM bulk_imports ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Kind != "users" || rows[0].Total != 3 || rows[1].Kind != "batch_users" || rows[1].Target != "Cohort" {
		t.Fatalf("rows: %+v", rows)
	}
	// The sequence carries on after the rows that were there.
	var next int64
	if err := db.Get(&next, `INSERT INTO bulk_imports (csv, total) VALUES ('', 0) RETURNING id`); err != nil || next != 3 {
		t.Fatalf("next id: %d %v", next, err)
	}
	var old bool
	if err := db.Get(&old, `SELECT to_regclass('user_imports') IS NOT NULL`); err != nil || old {
		t.Fatalf("user_imports is still there: %v", err)
	}
	// Run again on a database that has it, it changes nothing.
	tx, err := db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := store.Migrations[2].Up(tx); err != nil {
		t.Fatalf("second run: %v", err)
	}
}

// Migration 4 lets a message be a recording quality note. Postgres checks
// a row's CHECK constraints before its foreign keys, so a message for no
// submission says which it failed: the warning type, or (taken) the
// submission.
func TestRecordingQualityNotes(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	takes := func(warningType string) bool {
		t.Helper()
		_, err := db.Exec(`INSERT INTO messages (submission_id, sender, message, warning_type) VALUES ('none', 'System', 'x', $1)`, warningType)
		switch {
		case err == nil:
			t.Fatal("a message for no submission was stored")
		case strings.Contains(err.Error(), "messages_warning_type_check"):
			return false
		case strings.Contains(err.Error(), "foreign key"):
			return true
		}
		t.Fatalf("insert: %v", err)
		return false
	}
	if !takes("recordingquality") || takes("hacked") {
		t.Fatal("a new database's messages do not take recording quality notes, or take anything")
	}
	// Back to the shape of the release before.
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id = 4`,
		`ALTER TABLE messages DROP CONSTRAINT messages_warning_type_check`,
		`ALTER TABLE messages ADD CONSTRAINT messages_warning_type_check
			CHECK (warning_type IN ('tabchange', 'monitorchange', 'nowebcam', 'noface', 'nofacetimeout',
			                        'nowebcamtimeout', 'fullscreenexit', 'screencapturelost',
			                        'noscreencapturetimeout', 'other'))`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if takes("recordingquality") || !takes("tabchange") {
		t.Fatal("not the release before")
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != 1 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	if !takes("recordingquality") || !takes("tabchange") || takes("hacked") {
		t.Fatal("after the upgrade")
	}
}

// Migration 5 gives the exams of a database from before it the default
// proctoring rules.
func TestProctorRulesMigration(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	cols := []string{"monitor_change_terminate", "max_monitor_changes", "fullscreen_exit_terminate", "max_fullscreen_exits",
		"no_webcam_terminate", "no_webcam_seconds", "no_face_terminate", "no_face_seconds"}
	// Back to the shape of the release before, with an exam in it.
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE id = 5`); err != nil {
		t.Fatal(err)
	}
	for _, c := range cols {
		if _, err := db.Exec(`ALTER TABLE exams DROP COLUMN ` + c); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO exams (id, title, short_uuid, duration) VALUES ('old', 'Old', 'oldoldol', 30)`); err != nil {
		t.Fatal(err)
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != 1 || done[0].ID != 5 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var r struct {
		MonitorChangeTerminate, FullscreenExitTerminate, NoWebcamTerminate, NoFaceTerminate bool
		MaxMonitorChanges, MaxFullscreenExits, NoWebcamSeconds, NoFaceSeconds               int
	}
	err = db.QueryRow(`SELECT monitor_change_terminate, max_monitor_changes, fullscreen_exit_terminate, max_fullscreen_exits,
		no_webcam_terminate, no_webcam_seconds, no_face_terminate, no_face_seconds FROM exams WHERE id = 'old'`).Scan(
		&r.MonitorChangeTerminate, &r.MaxMonitorChanges, &r.FullscreenExitTerminate, &r.MaxFullscreenExits,
		&r.NoWebcamTerminate, &r.NoWebcamSeconds, &r.NoFaceTerminate, &r.NoFaceSeconds)
	if err != nil {
		t.Fatal(err)
	}
	if r.MonitorChangeTerminate || r.MaxMonitorChanges != 3 || r.FullscreenExitTerminate || r.MaxFullscreenExits != 5 ||
		!r.NoWebcamTerminate || r.NoWebcamSeconds != 60 || !r.NoFaceTerminate || r.NoFaceSeconds != 60 {
		t.Fatalf("an old exam's rules: %+v", r)
	}
	// The thresholds are bounded in the database too.
	if _, err := db.Exec(`UPDATE exams SET no_face_seconds = 1 WHERE id = 'old'`); err == nil {
		t.Fatal("no_face_seconds took 1")
	}
}

// Migration 6 renames email_outbox to outbox, keeping its rows, its
// sequence and its constraints, and makes every row an email.
func TestOutboxTypes(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	// Back to the shape of the release before.
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 6`,
		`ALTER TABLE outbox DROP COLUMN type`,
		`ALTER TABLE outbox RENAME TO email_outbox`,
		`ALTER SEQUENCE outbox_id_seq RENAME TO email_outbox_id_seq`,
		`ALTER TABLE email_outbox RENAME CONSTRAINT outbox_pkey TO email_outbox_pkey`,
		`ALTER TABLE email_outbox RENAME CONSTRAINT outbox_status_check TO email_outbox_status_check`,
		`ALTER TABLE email_outbox RENAME CONSTRAINT outbox_certificate_id_fkey TO email_outbox_certificate_id_fkey`,
		`INSERT INTO email_outbox (recipient, subject, body, status) VALUES ('a@example.com', 'One', '<p>1</p>', 'Sent')`,
		`INSERT INTO email_outbox (recipient, subject, body) VALUES ('b@example.com', 'Two', '<p>2</p>')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-5 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var rows []struct {
		ID     int64  `db:"id"`
		Type   string `db:"type"`
		Status string `db:"status"`
	}
	if err := db.Select(&rows, `SELECT id, type, status FROM outbox ORDER BY id`); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 || rows[0].Type != "email" || rows[0].Status != "Sent" || rows[1].Type != "email" || rows[1].Status != "Pending" {
		t.Fatalf("rows: %+v", rows)
	}
	var next int64
	if err := db.Get(&next, `INSERT INTO outbox (recipient, subject, body) VALUES ('c@example.com', '', '') RETURNING id`); err != nil || next != 3 {
		t.Fatalf("next id: %d %v", next, err)
	}
	// Nothing keeps the old name, and only the types the site sends are taken.
	var left int
	if err := db.Get(&left, `SELECT (SELECT COUNT(*) FROM pg_class WHERE relname LIKE 'email\_outbox%' AND relnamespace = current_schema()::regnamespace)
		+ (SELECT COUNT(*) FROM pg_constraint WHERE conname LIKE 'email\_outbox%' AND connamespace = current_schema()::regnamespace)`); err != nil || left != 0 {
		t.Fatalf("names left from email_outbox: %d %v", left, err)
	}
	if _, err := db.Exec(`INSERT INTO outbox (type, recipient, subject, body) VALUES ('whatsapp', '+910000000000', '', 'x')`); err == nil {
		t.Fatal("a whatsapp message was taken")
	}
	// Run again on a database that has it, it changes nothing.
	tx, err := db.Beginx()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err := store.Migrations[5].Up(tx); err != nil {
		t.Fatalf("second run: %v", err)
	}
}

// Migration 7 gives every outbox message so far normal priority and drops
// the index the new one replaces.
func TestOutboxPriority(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 7`,
		`ALTER TABLE outbox DROP COLUMN priority`,
		`CREATE INDEX idx_outbox_pending ON outbox (id) WHERE status = 'Pending'`,
		`INSERT INTO outbox (recipient, subject, body) VALUES ('a@example.com', 's', 'b')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-6 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var priority int
	if err := db.Get(&priority, `SELECT priority FROM outbox`); err != nil || priority != 1 {
		t.Fatalf("priority: %d %v", priority, err)
	}
	var old, due bool
	if err := db.Get(&old, `SELECT to_regclass('idx_outbox_pending') IS NOT NULL`); err != nil || old {
		t.Fatalf("the old index is still there: %v", err)
	}
	if err := db.Get(&due, `SELECT to_regclass('idx_outbox_due') IS NOT NULL`); err != nil || !due {
		t.Fatalf("the new index is missing: %v", err)
	}
}

func TestTrainingCertificatesMigration(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	// Back to the shape of the release before: every certificate an exam's.
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 9`,
		`ALTER TABLE certificates DROP COLUMN training_enrolment_id, DROP COLUMN training_id`,
		`ALTER TABLE certificates ALTER COLUMN exam_id SET NOT NULL, ALTER COLUMN schedule_id SET NOT NULL,
			ALTER COLUMN submission_id SET NOT NULL`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-8 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var cols []struct {
		Name     string `db:"column_name"`
		Nullable string `db:"is_nullable"`
	}
	if err := db.Select(&cols, `SELECT column_name, is_nullable FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'certificates'
		  AND column_name IN ('exam_id', 'schedule_id', 'submission_id', 'training_id', 'training_enrolment_id')
		ORDER BY column_name`); err != nil {
		t.Fatal(err)
	}
	if len(cols) != 5 {
		t.Fatalf("columns: %+v", cols)
	}
	for _, c := range cols {
		if c.Nullable != "YES" {
			t.Fatalf("%s is not optional", c.Name)
		}
	}
	// A certificate is an exam's or a training's: one with neither is refused.
	if _, err := db.Exec(`INSERT INTO users (email, full_name) VALUES ('a@example.com', 'A')`); err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO certificates (id, candidate_id, issue_date)
		VALUES ('CERT-X', (SELECT id FROM users WHERE email = 'a@example.com'), CURRENT_DATE)`)
	if err == nil || !strings.Contains(err.Error(), "check") {
		t.Fatalf("a certificate of nothing: %v", err)
	}
}

func TestNoTrainingModeMigration(t *testing.T) {
	db := emptyDB(t)
	if _, err := store.Install(db.DB, db.FS, store.Migrations); err != nil {
		t.Fatal(err)
	}
	// Back to the release before: exams had a mode and a paste setting.
	for _, q := range []string{
		`DELETE FROM schema_migrations WHERE id >= 10`,
		`ALTER TABLE exams ADD COLUMN exam_mode TEXT NOT NULL DEFAULT 'Exam' CHECK (exam_mode IN ('Exam', 'Training')),
			ADD COLUMN disable_copy_paste BOOLEAN NOT NULL DEFAULT TRUE`,
		`INSERT INTO exams (id, title, short_uuid, duration, exam_mode, disable_copy_paste) VALUES ('practice', 'Practice', 'abcd1234', 30, 'Training', FALSE)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	done, err := store.Upgrade(context.Background(), db.DB, db.FS, store.Migrations, func(string, ...any) {})
	if err != nil || len(done) != len(store.Migrations)-9 {
		t.Fatalf("upgrade: %v %v", done, err)
	}
	var left int
	if err := db.Get(&left, `SELECT COUNT(*) FROM information_schema.columns WHERE table_schema = current_schema()
		AND table_name = 'exams' AND column_name IN ('exam_mode', 'disable_copy_paste')`); err != nil || left != 0 {
		t.Fatalf("columns left: %d %v", left, err)
	}
	// The Training exam stays, as an exam.
	var title string
	if err := db.Get(&title, `SELECT title FROM exams WHERE id = 'practice'`); err != nil || title != "Practice" {
		t.Fatalf("exam: %q %v", title, err)
	}
}
