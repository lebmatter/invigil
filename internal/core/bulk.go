package core

import (
	"time"

	"github.com/lib/pq"
)

// MaxBulk is the most records one bulk action takes: a page of the admin
// page's lists at its largest.
const MaxBulk = 100

// bulkKinds are the kinds that archive and delete many at a time, with
// their table (a constant, never input) and what a delete counts.
var bulkKinds = map[string]struct {
	table, impact string
}{
	KindQuestion: {"questions", `SELECT COUNT(*) AS count, COUNT(*) AS questions,
		(SELECT COUNT(DISTINCT exam_id) FROM exam_questions WHERE question_id = ANY($1)) AS exams,
		COUNT(*) FILTER (WHERE q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived
		FROM questions q JOIN question_categories c ON c.id = q.category_id WHERE q.id = ANY($1)`},
	KindCategory: {"question_categories", `SELECT COUNT(*) AS count,
		(SELECT COUNT(*) FROM questions WHERE category_id = ANY($1)) AS questions,
		(SELECT COUNT(DISTINCT exam_id) FROM exam_category_settings WHERE category_id = ANY($1)) AS exams,
		COUNT(*) FILTER (WHERE c.archived_at IS NOT NULL) AS archived
		FROM question_categories c WHERE c.id = ANY($1)`},
}

// bulkIDs checks a bulk action's records: of a kind that takes one, a few,
// none twice, and every one in reach of the caller. One out of reach
// refuses them all.
func (c *Core) bulkIDs(sc Scope, kind string, ids []string) ([]string, error) {
	if _, ok := bulkKinds[kind]; !ok {
		return nil, Invalid("Only questions and question categories archive and delete many at a time, not %q", kind)
	}
	if len(ids) == 0 {
		return nil, Invalid("Choose what to change first")
	}
	if len(ids) > MaxBulk {
		return nil, Invalid("Choose at most %d at a time", MaxBulk)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if err := c.reach(sc, kind, id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// BulkImpact is what deleting several records takes with them.
type BulkImpact struct {
	// Count is how many records were named.
	Count int `db:"count" json:"count"`
	// Questions is how many questions go: the records themselves, or the
	// categories' questions.
	Questions int `db:"questions" json:"questions"`
	// Exams is how many exams have one of the questions in their set, or
	// draw from one of the categories.
	Exams int `db:"exams" json:"exams"`
	// Archived is how many of the records are archived already.
	Archived int `db:"archived" json:"archived"`
}

// BulkDeleteImpact says what deleting the records would take with them.
func (c *Core) BulkDeleteImpact(sc Scope, kind string, ids []string) (*BulkImpact, error) {
	ids, err := c.bulkIDs(sc, kind, ids)
	if err != nil {
		return nil, err
	}
	var out BulkImpact
	err = c.db.Get(&out, bulkKinds[kind].impact, pq.Array(ids))
	return &out, err
}

// BulkArchive archives the records, or brings them back, all together. A
// question archived with its category stays so until the category comes
// back. Each is recorded in the audit log.
func (c *Core) BulkArchive(sc Scope, kind string, ids []string, archived bool) (int, error) {
	ids, err := c.bulkIDs(sc, kind, ids)
	if err != nil {
		return 0, err
	}
	action := "archive_" + kind
	if !archived {
		action = "unarchive_" + kind
	}
	ts := make([]*tracker, len(ids))
	for i, id := range ids {
		ts[i] = c.track(kind, action, id)
		ts[i].always()
	}
	var at *time.Time
	var by *int64
	if archived {
		now := c.now()
		at = &now
		if sc.UserID != 0 {
			uid := sc.UserID
			by = &uid
		}
	}
	res, err := c.db.Exec(`UPDATE `+bulkKinds[kind].table+` SET
		archived_at = CASE WHEN $2::TIMESTAMPTZ IS NULL THEN NULL ELSE COALESCE(archived_at, $2) END,
		archived_by = CASE WHEN $2::TIMESTAMPTZ IS NULL THEN NULL WHEN archived_at IS NULL THEN $3 ELSE archived_by END
		WHERE id = ANY($1)`, pq.Array(ids), at, by)
	if err != nil {
		return 0, err
	}
	for _, t := range ts {
		t.done(nil)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// BulkDelete removes the records, all together or none. A question takes
// its help quiz and its places in exams' question sets with it; a category
// its questions and its rows in the exams that draw from it. Each record
// is recorded in the audit log.
func (c *Core) BulkDelete(sc Scope, kind string, ids []string) (int, error) {
	ids, err := c.bulkIDs(sc, kind, ids)
	if err != nil {
		return 0, err
	}
	ts := make([]*tracker, len(ids))
	for i, id := range ids {
		ts[i] = c.track(kind, "delete_"+kind, id)
	}
	res, err := c.db.Exec(`DELETE FROM `+bulkKinds[kind].table+` WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return 0, err
	}
	for _, t := range ts {
		t.done(nil)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
