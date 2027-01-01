package core

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// The audit log of changes.
//
// Every change people make (and the few things they read that matter, such
// as exports and recordings) is one row of audit_log, whatever they use: the
// web, a token, or the system. A row is one action, never one per touched
// row: adding 100 users to a batch is one row with the count and the ids.
//
// A change is recorded by snapshotting its entity as JSON before, and again
// after, in PostgreSQL (to_jsonb), and keeping only the fields that differ
// (audit_diff in schema.sql). A save that changes nothing writes no row.
// No personal data is copied in: people are user ids, a personal field is
// recorded as "changed" without its values, and secrets never leave their
// tables. The row keeps the team and partner its entity belonged to, so the
// log is shown with the same scope as everything else (QueryAuditLog).
//
// The row is written right after the change succeeds, outside its
// transaction: a crash between the two loses the row, never the change.
// A failure to record is logged, not returned, as the change has been made.

// Channels an actor works through. ChannelMCP and ChannelAPI are tokens'.
const (
	ChannelWeb    = "web"
	ChannelSystem = "system"
)

// Actor is who is acting: a signed-in user on the web, an API token (a
// personal one also has its user), or the system itself (background work).
type Actor struct {
	UserID  int64
	TokenID string
	// Team is a token's team.
	Team      string
	Channel   string
	IP        string
	RequestID string
}

// As returns the view of the Core that acts as a: what it changes is
// recorded as a's.
func (c *Core) As(a Actor) *Core {
	if a.Channel == "" {
		a.Channel = ChannelWeb
	}
	return &Core{engine: c.engine, actor: a}
}

// quiet returns a view that records nothing, for the steps of a bulk
// action, which records one row of its own.
func (c *Core) quiet() *Core {
	return &Core{engine: c.engine, actor: c.actor, mute: true}
}

// Actor is who this view of the Core acts as.
func (c *Core) Actor() Actor { return c.actor }

// NewRequestID returns an id for one request, so the rows it writes can be
// told apart and joined (a token call and the change it made).
func NewRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// maxAuditIDs is how many ids a bulk row lists; beyond it, only the count.
const maxAuditIDs = 1000

// entity is how one kind of entity is snapshotted. snap is a SELECT of one
// JSONB value from p (p.id, p.k: the entity's id and sub-key), or no row
// when it does not exist. Besides the entity's own fields it may give
// _team, _partner (where it belongs) and _label (what to call it), which
// are not compared. Secrets are left out here, so they are never read.
type entity struct {
	// as is the entity name the rows carry, when it is not the key (the
	// marks of one answer are a change to its attempt).
	as   string
	snap string
	// personal fields are recorded as "changed", without their values.
	personal []string
	// share is the kind of content a team may share ('questions',
	// 'results'): managers of a team it is shared with see the row too.
	share string
	// adminOnly rows are seen by admins, and by whoever acted.
	adminOnly bool
}

var settingsSecrets = []string{
	"email.smtp.password", "email.gmail.client_secret", "email.gmail.refresh_token",
	"email.microsoft.client_secret", "storage.access_key", "storage.secret_key", "storage.admin_token",
	"oidc.client_secret", "ai.api_key", "payments.key_secret",
}

var entities = map[string]entity{
	"exam": {snap: `SELECT to_jsonb(e) - '{short_uuid,created_by,demo_key}'::TEXT[] || jsonb_build_object(
		'categories', (SELECT COALESCE(jsonb_agg(jsonb_build_object('category', s.category_id,
			'questions', s.no_of_questions, 'mark', s.mark_per_question) ORDER BY s.idx, s.id), '[]')
			FROM exam_category_settings s WHERE s.exam_id = e.id),
		'_team', e.team_id, '_partner', e.partner_id, '_label', e.title)
		FROM exams e WHERE e.id = p.id`},
	"schedule": {snap: `SELECT to_jsonb(s) - '{short_uuid,created_by}'::TEXT[] || jsonb_build_object(
		'batches', (SELECT COALESCE(jsonb_agg(b.batch_id ORDER BY b.batch_id), '[]')
			FROM schedule_batches b WHERE b.schedule_id = s.id),
		'examiners', (SELECT COALESCE(jsonb_agg(jsonb_build_object('user', x.user_id, 'proctor', x.can_proctor,
			'evaluate', x.can_evaluate) ORDER BY x.user_id), '[]') FROM schedule_examiners x WHERE x.schedule_id = s.id),
		'candidates', (SELECT COUNT(*) FROM submissions c WHERE c.schedule_id = s.id),
		'_team', e.team_id, '_partner', e.partner_id, '_label', s.id)
		FROM schedules s JOIN exams e ON e.id = s.exam_id WHERE s.id = p.id`},
	"submission": {share: kindResults, snap: `SELECT jsonb_build_object('status', s.status,
		'extra_minutes', s.additional_time_given, 'total_marks', s.total_marks, 'result_status', s.result_status,
		'evaluation_status', s.evaluation_status, 'proctor', s.assigned_proctor_id,
		'evaluator', s.assigned_evaluator_id, 'schedule', s.schedule_id, 'submitted_at', s.exam_submitted_time,
		'_team', e.team_id, '_partner', e.partner_id, '_label', e.title)
		FROM submissions s JOIN exams e ON e.id = s.exam_id WHERE s.id = p.id`},
	"answer": {as: "submission", share: kindResults, snap: `SELECT jsonb_build_object('question', a.question_id,
		'mark', a.mark, 'feedback', a.evaluator_response, 'evaluation', a.evaluation_status, 'evaluator', a.evaluator_id,
		'_team', e.team_id, '_partner', e.partner_id, '_label', e.title)
		FROM answers a JOIN submissions s ON s.id = a.submission_id JOIN exams e ON e.id = s.exam_id
		WHERE a.submission_id = p.id AND a.question_id = p.k`},
	"question": {share: kindQuestions, snap: `SELECT to_jsonb(q) - 'created_by' || jsonb_build_object(
		'_team', c.team_id, '_partner', c.partner_id, '_label', LEFT(q.question, 80))
		FROM questions q JOIN question_categories c ON c.id = q.category_id WHERE q.id = p.id`},
	"category": {share: kindQuestions, snap: `SELECT to_jsonb(c) || jsonb_build_object(
		'questions', (SELECT COUNT(*) FROM questions q WHERE q.category_id = c.id),
		'_team', c.team_id, '_partner', c.partner_id, '_label', c.id)
		FROM question_categories c WHERE c.id = p.id`},
	"batch": {snap: `SELECT to_jsonb(b) || jsonb_build_object(
		'members', (SELECT COUNT(*) FROM batch_users u WHERE u.batch_id = b.id),
		'_partner', b.partner_id, '_label', b.id)
		FROM batches b WHERE b.id = p.id`},
	"quiz": {personal: []string{"pin_code"}, snap: `SELECT to_jsonb(q) - '{short_uuid,created_by,demo_key,live_question_idx,live_question_at}'::TEXT[]
		|| jsonb_build_object('_partner', q.partner_id, '_label', q.title)
		FROM quizzes q WHERE q.id = p.id`},
	"training": {snap: `SELECT to_jsonb(t) - '{short_uuid,created_by}'::TEXT[] || jsonb_build_object(
		'slides', (SELECT COALESCE(jsonb_agg(jsonb_build_object('id', s.id, 'kind', s.kind, 'title', s.title,
			'quiz', (SELECT COUNT(*) FROM training_slide_quiz q WHERE q.slide_id = s.id)) ORDER BY s.idx), '[]')
			FROM training_slides s WHERE s.training_id = t.id),
		'_team', t.team_id, '_label', t.title)
		FROM trainings t WHERE t.id = p.id`},
	"user": {adminOnly: true, personal: []string{"email", "first_name", "last_name", "full_name", "oidc_subject"},
		snap: `SELECT to_jsonb(u) - '{password_hash,last_login}'::TEXT[] || jsonb_build_object(
		'roles', (SELECT COALESCE(jsonb_agg(r.role ORDER BY r.role), '[]') FROM user_roles r WHERE r.user_id = u.id),
		'partner', (SELECT pu.partner_id FROM partner_users pu WHERE pu.user_id = u.id))
		FROM users u WHERE p.id ~ '^[0-9]{1,18}$' AND u.id = p.id::BIGINT`},
	"team": {adminOnly: true, snap: `SELECT to_jsonb(t) || jsonb_build_object(
		'managers', (SELECT COALESCE(jsonb_agg(m.user_id ORDER BY m.user_id), '[]') FROM exam_team_managers m WHERE m.team_id = t.id),
		'shares', (SELECT COALESCE(jsonb_agg(jsonb_build_object('kind', s.kind, 'team', s.viewer_team_id)
			ORDER BY s.kind, s.viewer_team_id), '[]') FROM exam_team_shares s WHERE s.team_id = t.id),
		'_team', t.id, '_label', t.id)
		FROM exam_teams t WHERE t.id = p.id`},
	"partner": {adminOnly: true, snap: `SELECT to_jsonb(x) || jsonb_build_object(
		'users', (SELECT COALESCE(jsonb_agg(pu.user_id ORDER BY pu.user_id), '[]') FROM partner_users pu WHERE pu.partner_id = x.id),
		'_partner', x.id, '_label', x.id)
		FROM partners x WHERE x.id = p.id`},
	"grant": {adminOnly: true, snap: `SELECT to_jsonb(g) - 'updated_by' || jsonb_build_object(
		'_team', g.team_id, '_label', g.team_id || ' (' || g.channel || ')')
		FROM team_grants g WHERE g.team_id = p.id AND g.channel = p.k`},
	"token": {adminOnly: true, snap: `SELECT to_jsonb(t) - '{token_hash,hint,last_used_at,last_used_ip}'::TEXT[]
		|| jsonb_build_object('_team', t.team_id, '_label', t.label)
		FROM api_tokens t WHERE t.id = p.id`},
	"settings": {adminOnly: true, snap: `SELECT audit_flatten(s.value) - '{` + strings.Join(settingsSecrets, ",") + `}'::TEXT[]
		|| jsonb_build_object('_label', 'Settings')
		FROM settings s WHERE s.key = p.id`},
	"email_template": {adminOnly: true, snap: `SELECT to_jsonb(t) || jsonb_build_object('_label', t.id)
		FROM email_templates t WHERE t.id = p.id`},
	"certificate_template": {adminOnly: true, snap: `SELECT to_jsonb(t) || jsonb_build_object('_label', t.id)
		FROM certificate_templates t WHERE t.id = p.id`},
	"certificate": {share: kindResults, snap: `SELECT jsonb_build_object('_team', e.team_id, '_partner', e.partner_id, '_label', e.title)
		FROM certificates x JOIN exams e ON e.id = x.exam_id WHERE x.id = p.id`},
	// Entities with nothing to snapshot: the row is about them, its meta
	// says what happened.
	"user_import": {adminOnly: true, snap: `SELECT NULL::JSONB`},
	"audit_log":   {adminOnly: true, snap: `SELECT NULL::JSONB`},
}

// snapSQL selects the snapshot of an entity from $1 (id) and $2 (key).
func snapSQL(e entity) string {
	return `WITH p AS (SELECT $1::TEXT AS id, $2::TEXT AS k) SELECT (` + e.snap + `) FROM p`
}

// snapshot reads an entity as it is now, as JSON; nil when it does not
// exist or cannot be read.
func (c *Core) snapshot(name, id, key string) json.RawMessage {
	e, ok := entities[name]
	if !ok || id == "" || c.mute {
		return nil
	}
	var raw []byte
	if err := c.db.QueryRowx(snapSQL(e), id, key).Scan(&raw); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			c.logf("error: audit: snapshot %s %s: %v", name, id, err)
		}
		return nil
	}
	return raw
}

// change is one row to record.
type change struct {
	kind   string
	entity string
	id     string
	key    string
	action string
	// before is the snapshot from before the change; diff says whether to
	// compare it with now (and write nothing when they are the same).
	before json.RawMessage
	diff   bool
	meta   map[string]any
	// target overrides the label taken from the snapshot.
	target string
	// openTeam lets the managers of the entity's team see a row of an
	// admin-only entity (a team's own managers being changed).
	openTeam bool
}

// insertAuditSQL records a change of entity e: $1 id, $2 key, $3 before,
// $4 diff, $5 personal fields, $6 at, $7 user, $8 token, $9 token team,
// $10 channel, $11 kind, $12 action, $13 target, $14 ip, $15 entity name,
// $16 meta, $17 request, $18 share kind, $19 admin only.
func insertAuditSQL(e entity) string {
	return `WITH p AS (SELECT $1::TEXT AS id, $2::TEXT AS k),
	a AS (SELECT (` + e.snap + `) AS j FROM p),
	x AS (SELECT CASE WHEN $4::BOOLEAN THEN audit_diff($3::JSONB, a.j, $5::TEXT[]) END AS changes,
	             $3::JSONB AS b, a.j AS n FROM a)
	INSERT INTO audit_log (at, user_id, token_id, team_id, channel, kind, action, target, outcome, ip,
	                       entity, entity_id, changes, meta, request_id, owner_team, owner_partner, share_kind, admin_only)
	SELECT $6, $7, $8, $9, $10, $11, $12,
	       LEFT(COALESCE(NULLIF($13::TEXT, ''), n ->> '_label', b ->> '_label', ''), 200), 'ok', $14,
	       $15, $1, changes,
	       NULLIF(COALESCE($16::JSONB, '{}') || CASE WHEN b IS NOT NULL AND n IS NOT NULL
	              AND (b ->> '_team') IS DISTINCT FROM (n ->> '_team') AND b ->> '_team' IS NOT NULL
	              THEN jsonb_build_object('from_team', b ->> '_team') ELSE '{}' END, '{}'),
	       $17, COALESCE(n ->> '_team', b ->> '_team'), COALESCE(n ->> '_partner', b ->> '_partner'), $18, $19
	FROM x WHERE NOT $4::BOOLEAN OR changes IS NOT NULL`
}

// record writes one row for this view's actor.
func (c *Core) record(ch change) {
	if c.mute {
		return
	}
	e, ok := entities[ch.entity]
	if !ok {
		c.logf("error: audit: unknown entity %q", ch.entity)
		return
	}
	name := ch.entity
	if e.as != "" {
		name = e.as
	}
	if ch.kind == "" {
		ch.kind = models.AuditChange
	}
	var meta []byte
	if len(ch.meta) > 0 {
		var err error
		if meta, err = json.Marshal(ch.meta); err != nil {
			c.logf("error: audit: %s %s: %v", ch.action, ch.id, err)
			return
		}
	}
	var before []byte
	if len(ch.before) > 0 {
		before = ch.before
	}
	personal := e.personal
	if personal == nil {
		personal = []string{}
	}
	a := c.actor
	var uid *int64
	if a.UserID != 0 {
		uid = &a.UserID
	}
	var tid *string
	if a.TokenID != "" {
		tid = &a.TokenID
	}
	adminOnly := e.adminOnly && !ch.openTeam
	_, err := c.db.Exec(insertAuditSQL(e), ch.id, ch.key, before, ch.diff, pq.StringArray(personal),
		c.now(), uid, tid, a.Team, a.Channel, ch.kind, ch.action, ch.target, a.IP,
		name, meta, a.RequestID, e.share, adminOnly)
	if err != nil {
		c.logf("error: audit: %s %s %s: %v", ch.action, ch.entity, ch.id, err)
	}
}

// tracker records one change: made before it, done after it.
type tracker struct {
	c   *Core
	ch  change
	off bool
}

// track snapshots an entity before a change. Call done with the change's
// error: a change that failed, or changed nothing, writes no row. Set id
// before done for an entity that is being created.
func (c *Core) track(entity, action, id string) *tracker {
	return c.trackKey(entity, action, id, "")
}

// trackKey is track for an entity with a sub-key (an answer of an attempt,
// a team's grant for a channel).
func (c *Core) trackKey(entity, action, id, key string) *tracker {
	return &tracker{c: c, ch: change{entity: entity, id: id, key: key, action: action, diff: true,
		before: c.snapshot(entity, id, key)}}
}

// setID names the entity, once it is made.
func (t *tracker) setID(id string) { t.ch.id = id }

// set adds to the row's meta.
func (t *tracker) set(k string, v any) {
	if t.ch.meta == nil {
		t.ch.meta = map[string]any{}
	}
	t.ch.meta[k] = v
}

// open lets the owners of an admin-only entity see the row: a team's
// managers see their team's managers change, a partner its members.
func (t *tracker) open() { t.ch.openTeam = true }

// always writes the row even when no field changed (an action whose
// effect is not in the snapshot).
func (t *tracker) always() { t.ch.diff = false }

// done records the change, unless err says it failed.
func (t *tracker) done(err error) {
	if err != nil || t.off || t.ch.id == "" {
		return
	}
	t.off = true
	if !t.ch.diff {
		t.ch.before = nil
	}
	t.c.record(t.ch)
}

// created records an entity made by a whole action (an import, a copy),
// with all its fields.
func (c *Core) created(entity, action, id string, meta map[string]any) {
	if id == "" {
		return
	}
	c.record(change{entity: entity, id: id, action: action, diff: true, meta: meta})
}

// event records an action whose effect is in meta, not in fields of the
// entity: a bulk add, an email sent. The entity gives the row its owner.
func (c *Core) event(entity, action, id string, meta map[string]any) {
	c.record(change{entity: entity, id: id, action: action, meta: meta})
}

// access records a sensitive read (an export, a recording watched), at
// most once an hour for the same actor, action and entity.
func (c *Core) access(entity, action, id string, meta map[string]any) {
	a := c.actor
	key := "audit:access:" + a.Channel + ":" + a.TokenID + ":" + strconv.FormatInt(a.UserID, 10) + ":" + entity + ":" + id + ":" + action
	if allowed, _, _ := c.limit.Take(key, 1, time.Hour); !allowed {
		return
	}
	var seen bool
	err := c.db.QueryRowx(`SELECT EXISTS (SELECT 1 FROM audit_log WHERE entity = $1 AND entity_id = $2 AND action = $3
		AND kind = 'access' AND user_id IS NOT DISTINCT FROM $4 AND token_id IS NOT DISTINCT FROM $5 AND at > $6)`,
		entityName(entity), id, action, nullID(a.UserID), nullStr(a.TokenID), c.now().Add(-time.Hour)).Scan(&seen)
	if err != nil {
		c.logf("error: audit: access %s %s: %v", action, id, err)
		return
	}
	if seen {
		return
	}
	c.record(change{kind: models.AuditAccess, entity: entity, id: id, action: action, meta: meta})
}

// accessed records a sensitive read that succeeded.
func (c *Core) accessed(err error, entity, action, id string) {
	if err == nil && id != "" {
		c.access(entity, action, id, nil)
	}
}

func entityName(name string) string {
	if e, ok := entities[name]; ok && e.as != "" {
		return e.as
	}
	return name
}

// idList is ids for a bulk row's meta: all of them up to maxAuditIDs,
// else none (the count says how many).
func idList[T any](ids []T) []T {
	if len(ids) > maxAuditIDs {
		return nil
	}
	return ids
}

func nullID(id int64) *int64 {
	if id == 0 {
		return nil
	}
	return &id
}

func nullStr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (c *Core) logf(format string, args ...any) {
	if c.opt.Log != nil {
		c.opt.Log.Printf(format, args...)
		return
	}
	log.Printf(format, args...)
}

// --- reading the log ----------------------------------------------------------

// AuditLogFilter narrows the audit log.
type AuditLogFilter struct {
	Kind     string
	Entity   string
	EntityID string
	// ActorID is a user; TokenID a token.
	ActorID int64
	TokenID string
	Channel string
	Outcome string
	// Team narrows to one of the viewer's teams.
	Team     string
	From, To *time.Time
	// Search matches people's emails, the action, the entity and its label.
	Search string
	// Cursor is the last row seen (from the previous page's Next).
	Cursor string
	Limit  int
}

// AuditPage is one page of the audit log, newest first.
type AuditPage struct {
	Rows []models.AuditRow `json:"rows"`
	// Next is the cursor of the next page; empty on the last.
	Next string `json:"next"`
}

// Audit log kinds and channels a filter may name.
var (
	auditKinds    = map[string]bool{models.AuditCall: true, models.AuditChange: true, models.AuditAccess: true}
	auditChannels = map[string]bool{ChannelWeb: true, ChannelSystem: true, ChannelMCP: true, ChannelAPI: true}
)

// QueryAuditLog lists the audit log rows the scope may see: an admin all of
// them; a manager those of the teams they manage (and of no team, unless
// strict), and of the teams sharing that kind of content with them; a
// partner user those of their partner; anyone the rows they acted in.
// Admin-only rows (users, roles, teams, partners, tokens, settings) are for
// admins. Addresses are shown to admins only.
func (c *Core) QueryAuditLog(sc Scope, f AuditLogFilter) (*AuditPage, error) {
	if !sc.Staff() && sc.Partner == "" {
		return nil, Forbidden("")
	}
	if f.Kind != "" && !auditKinds[f.Kind] {
		return nil, Invalid("Unknown kind")
	}
	if f.Channel != "" && !auditChannels[f.Channel] {
		return nil, Invalid("Unknown channel")
	}
	if f.Outcome != "" && f.Outcome != models.AuditOK && f.Outcome != models.AuditDenied && f.Outcome != models.AuditError {
		return nil, Invalid("Unknown outcome")
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	var curAt *time.Time
	var curID int64
	if f.Cursor != "" {
		t, id, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, err
		}
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return nil, Invalid("The cursor is not one this page gave")
		}
		curAt, curID = &t, n
	}
	own, teams := sc.teamFilter("")
	_, qteams := sc.teamFilter(kindQuestions)
	_, rteams := sc.teamFilter(kindResults)
	rows := []models.AuditRow{}
	err := c.q.QueryAuditLog.Select(&rows,
		sc.All, own, teams, qteams, rteams, sc.Partner, sc.UserID,
		f.Kind, f.Entity, f.EntityID, f.ActorID, f.TokenID, f.Channel, f.Outcome, f.Team,
		f.From, f.To, strings.TrimSpace(f.Search), curAt, curID, f.Limit+1)
	if err != nil {
		return nil, err
	}
	page := &AuditPage{Rows: rows}
	if len(rows) > f.Limit {
		page.Rows = rows[:f.Limit]
		last := page.Rows[f.Limit-1]
		page.Next = encodeCursor(last.At, strconv.FormatInt(last.ID, 10))
	}
	if !sc.All {
		for i := range page.Rows {
			page.Rows[i].IP = ""
		}
	}
	return page, nil
}

// AuditEntry returns one row the scope may see.
func (c *Core) AuditEntry(sc Scope, id int64) (*models.AuditRow, error) {
	if !sc.Staff() && sc.Partner == "" {
		return nil, Forbidden("")
	}
	own, teams := sc.teamFilter("")
	_, qteams := sc.teamFilter(kindQuestions)
	_, rteams := sc.teamFilter(kindResults)
	var r models.AuditRow
	if err := c.q.GetAuditLogRow.Get(&r, sc.All, own, teams, qteams, rteams, sc.Partner, sc.UserID, id); err != nil {
		return nil, notFoundOr(err, "Audit log entry")
	}
	if !sc.All {
		r.IP = ""
	}
	return &r, nil
}

// MaxAuditExport is the most rows one audit log download holds.
const MaxAuditExport = 50000

// ExportAuditLog returns the rows the filter matches, newest first and at
// most MaxAuditExport, as CSV rows with a header, shown as QueryAuditLog
// shows them. The download itself is recorded.
func (c *Core) ExportAuditLog(sc Scope, f AuditLogFilter) ([][]string, error) {
	out := [][]string{{"When", "Kind", "Channel", "Who", "Token", "Action", "Entity", "Entity id", "Label",
		"About", "Team", "Partner", "Outcome", "Address", "Changes", "Details", "Request"}}
	f.Limit, f.Cursor = 200, ""
	n := 0
	for n < MaxAuditExport {
		p, err := c.QueryAuditLog(sc, f)
		if err != nil {
			return nil, err
		}
		for _, r := range p.Rows {
			who := r.ActorEmail
			if who == "" && r.TokenID == "" {
				who = "system"
			}
			out = append(out, []string{r.At.UTC().Format(time.RFC3339), r.Kind, r.Channel, csvCell(who),
				csvCell(r.TokenLabel), r.Action, r.Entity, csvCell(r.EntityID), csvCell(r.Target), csvCell(r.SubjectEmail),
				csvCell(r.Team), csvCell(r.Partner), r.Outcome, r.IP, csvCell(jsonText(r.Changes)), csvCell(jsonText(r.Meta)),
				r.RequestID})
			n++
		}
		if p.Next == "" {
			break
		}
		f.Cursor = p.Next
	}
	c.record(change{kind: models.AuditAccess, entity: "audit_log", id: "audit_log", action: "export_audit_log",
		target: "Audit log", meta: map[string]any{"rows": n}})
	return out, nil
}

func jsonText(b json.RawMessage) string {
	if len(b) == 0 || string(b) == "null" {
		return ""
	}
	return string(b)
}

// PruneAuditLog deletes change rows older than changeDays and access and
// call rows older than accessDays, and reports how many went.
func (c *Core) PruneAuditLog(changeDays, accessDays int) (int64, error) {
	now := c.now()
	res, err := c.q.PruneAuditLog.Exec(now.AddDate(0, 0, -changeDays), now.AddDate(0, 0, -accessDays))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
