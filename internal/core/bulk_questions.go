package core

import (
	"time"

	"github.com/lib/pq"
)

// MaxBulkQuestions is the most questions one bulk action takes: a page of
// the admin page's list at its largest.
const MaxBulkQuestions = 100

// bulkQuestionIDs checks a bulk action's questions: a few, none twice, and
// every one in reach of the caller. One out of reach refuses them all.
func (c *Core) bulkQuestionIDs(sc Scope, ids []string) ([]string, error) {
	if len(ids) == 0 {
		return nil, Invalid("Choose the questions first")
	}
	if len(ids) > MaxBulkQuestions {
		return nil, Invalid("Choose at most %d questions at a time", MaxBulkQuestions)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if err := c.reach(sc, KindQuestion, id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, nil
}

// BulkImpact is what deleting several questions takes with it.
type BulkImpact struct {
	Questions int `db:"questions" json:"questions"`
	// Exams is how many exams have one of them in their question set.
	Exams int `db:"exams" json:"exams"`
	// Archived is how many of them are archived already.
	Archived int `db:"archived" json:"archived"`
}

// QuestionsImpact says what deleting the questions would take with them.
func (c *Core) QuestionsImpact(sc Scope, ids []string) (*BulkImpact, error) {
	ids, err := c.bulkQuestionIDs(sc, ids)
	if err != nil {
		return nil, err
	}
	var out BulkImpact
	err = c.db.Get(&out, `SELECT COUNT(*) AS questions,
		(SELECT COUNT(DISTINCT exam_id) FROM exam_questions WHERE question_id = ANY($1)) AS exams,
		COUNT(*) FILTER (WHERE q.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived
		FROM questions q JOIN question_categories c ON c.id = q.category_id WHERE q.id = ANY($1)`, pq.Array(ids))
	return &out, err
}

// ArchiveQuestions archives the questions, or brings them back, all
// together. A question archived with its category stays so until the
// category comes back. Each is recorded in the audit log.
func (c *Core) ArchiveQuestions(sc Scope, ids []string, archived bool) (int, error) {
	ids, err := c.bulkQuestionIDs(sc, ids)
	if err != nil {
		return 0, err
	}
	action := "archive_question"
	if !archived {
		action = "unarchive_question"
	}
	ts := make([]*tracker, len(ids))
	for i, id := range ids {
		ts[i] = c.track(KindQuestion, action, id)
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
	res, err := c.db.Exec(`UPDATE questions SET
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

// DeleteQuestions removes the questions, all together or none: with them
// go their help quizzes and their places in exams' question sets. Each is
// recorded in the audit log.
func (c *Core) DeleteQuestions(sc Scope, ids []string) (int, error) {
	ids, err := c.bulkQuestionIDs(sc, ids)
	if err != nil {
		return 0, err
	}
	ts := make([]*tracker, len(ids))
	for i, id := range ids {
		ts[i] = c.track(KindQuestion, "delete_question", id)
	}
	res, err := c.db.Exec(`DELETE FROM questions WHERE id = ANY($1)`, pq.Array(ids))
	if err != nil {
		return 0, err
	}
	for _, t := range ts {
		t.done(nil)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}
