package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
)

// Archive and delete.
//
// Archiving takes a record out of the lists and out of use, and keeps it
// whole, so it can be brought back as it was. Only the record's own row is
// flagged: a schedule or submission of an archived exam, a submission of an
// archived schedule and a question of an archived category count as
// archived through their parent when they are read (models.Archive), so
// un-archiving a parent never brings back a child archived on its own.
//
// Deleting removes a record and, through the database's cascades, what
// hangs off it: an exam its schedules, submissions, certificates and
// payments, a schedule its submissions. The recordings of every attempt
// that goes are queued in the same transaction and deleted from the bucket
// after it, and the retention job retries any it could not delete, so no
// file outlives its attempt.

// ArchiveFilter says which records a list holds.
type ArchiveFilter string

const (
	// Live leaves archived records out; it is every list's default.
	Live ArchiveFilter = "live"
	// OnlyArchived lists the archived records alone.
	OnlyArchived ArchiveFilter = "archived"
	// WithArchived lists both, each with its archived flag.
	WithArchived ArchiveFilter = "all"
)

// ArchiveFilterOf reads a list's archived argument: true for the archived
// records, "all" for both, anything else for the live ones.
func ArchiveFilterOf(v string) ArchiveFilter {
	switch v {
	case "1", "true", "archived":
		return OnlyArchived
	case "all":
		return WithArchived
	}
	return Live
}

// The kinds of record that archive and delete.
const (
	KindExam                = "exam"
	KindSchedule            = "schedule"
	KindSubmission          = "submission"
	KindPartner             = "partner"
	KindTeam                = "team"
	KindCertificateTemplate = "certificate_template"
	KindCategory            = "category"
	KindQuestion            = "question"
	KindQuiz                = "quiz"
	KindTraining            = "training"
)

// archiveTables are the tables of the kinds archived by their own flag.
// Quizzes archive by their status. The names are constants, never input.
var archiveTables = map[string]string{
	KindExam:                "exams",
	KindSchedule:            "schedules",
	KindSubmission:          "submissions",
	KindPartner:             "partners",
	KindTeam:                "exam_teams",
	KindCertificateTemplate: "certificate_templates",
	KindCategory:            "question_categories",
	KindQuestion:            "questions",
	KindTraining:            "trainings",
}

// kindNames are how a kind is named in a message.
var kindNames = map[string]string{
	KindExam:                "Exam",
	KindSchedule:            "Schedule",
	KindSubmission:          "Submission",
	KindPartner:             "Partner",
	KindTeam:                "Team",
	KindCertificateTemplate: "Certificate template",
	KindCategory:            "Category",
	KindQuestion:            "Question",
	KindQuiz:                "Quiz",
	KindTraining:            "Training",
}

// ValidKind reports whether kind archives and deletes.
func ValidKind(kind string) bool { _, ok := kindNames[kind]; return ok }

// reach checks that the caller may archive and delete a record, and that
// it exists. Exams, schedules and submissions are for staff with charge of
// the exam; partners, teams and certificate templates for admins;
// categories, questions and quizzes for whoever may edit them.
func (c *Core) reach(sc Scope, kind, id string) error {
	switch kind {
	case KindExam:
		if err := sc.requireStaff(); err != nil {
			return err
		}
		_, err := c.GetExam(sc, id)
		return err
	case KindSchedule:
		if err := sc.requireStaff(); err != nil {
			return err
		}
		_, err := c.GetSchedule(sc, id)
		return err
	case KindSubmission:
		if err := sc.requireStaff(); err != nil {
			return err
		}
		sub, err := c.getSubmission(id)
		if err != nil {
			return err
		}
		if _, err := c.GetSchedule(sc, sub.ScheduleID); err != nil {
			return Forbidden("You do not have permission to access this submission")
		}
		return nil
	case KindPartner, KindTeam, KindCertificateTemplate:
		if !sc.All {
			return Forbidden("")
		}
		var ok bool
		q := `SELECT EXISTS (SELECT 1 FROM ` + archiveTables[kind] + ` WHERE id = $1)`
		if err := c.db.Get(&ok, q, id); err != nil {
			return err
		}
		if !ok {
			return NotFound(kindNames[kind])
		}
		return nil
	case KindCategory:
		_, err := c.GetCategory(sc, id)
		return err
	case KindQuestion:
		_, err := c.GetQuestion(sc, id)
		return err
	case KindQuiz:
		_, err := c.GetQuiz(sc, id)
		return err
	case KindTraining:
		_, err := c.GetTraining(sc, id)
		return err
	}
	return Invalid("Unknown kind %q", kind)
}

// runningSQL counts the attempts under way under a record.
var runningSQL = map[string]string{
	KindExam:       `SELECT COUNT(*) FROM submissions WHERE exam_id = $1 AND status = 'Started'`,
	KindSchedule:   `SELECT COUNT(*) FROM submissions WHERE schedule_id = $1 AND status = 'Started'`,
	KindSubmission: `SELECT COUNT(*) FROM submissions WHERE id = $1 AND status = 'Started'`,
}

// notRunning refuses to archive or delete a record while a candidate is
// taking it: their attempt would be cut off mid-paper.
func (c *Core) notRunning(kind, id string) error {
	q, ok := runningSQL[kind]
	if !ok {
		return nil
	}
	var n int
	if err := c.db.Get(&n, q, id); err != nil {
		return err
	}
	switch {
	case n == 0:
		return nil
	case kind == KindSubmission:
		return Conflict("The candidate is taking this exam now. End the attempt first, or wait until it is over")
	case n == 1:
		return Conflict("A candidate is taking this %s now. End the attempt first, or wait until it is over", lower(kindNames[kind]))
	}
	return Conflict("%d candidates are taking this %s now. End their attempts first, or wait until they are over", n, lower(kindNames[kind]))
}

func lower(s string) string {
	if s == "" {
		return s
	}
	b := []byte(s)
	if b[0] >= 'A' && b[0] <= 'Z' {
		b[0] += 'a' - 'A'
	}
	return string(b)
}

// SetArchived archives a record (archived true) or brings it back. A
// record archived through its parent stays archived until the parent is
// brought back. Archiving an archived record keeps when and by whom it
// was first archived.
func (c *Core) SetArchived(sc Scope, kind, id string, archived bool) (err error) {
	if !ValidKind(kind) {
		return Invalid("Unknown kind %q", kind)
	}
	if err := c.reach(sc, kind, id); err != nil {
		return err
	}
	if archived {
		if err := c.notRunning(kind, id); err != nil {
			return err
		}
	}
	action := "archive_" + kind
	if !archived {
		action = "unarchive_" + kind
	}
	t := c.track(kind, action, id)
	t.always()
	defer func() { t.done(err) }()

	if kind == KindQuiz {
		status := QuizArchived
		if !archived {
			status = QuizDraft
		}
		_, err = c.q.SetQuizStatus.Exec(id, status, c.now())
		return err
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
	q := `UPDATE ` + archiveTables[kind] + ` SET
		archived_at = CASE WHEN $2::TIMESTAMPTZ IS NULL THEN NULL ELSE COALESCE(archived_at, $2) END,
		archived_by = CASE WHEN $2::TIMESTAMPTZ IS NULL THEN NULL WHEN archived_at IS NULL THEN $3 ELSE archived_by END
		WHERE id = $1`
	res, err := c.db.Exec(q, id, at, by)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return NotFound(kindNames[kind])
	}
	return nil
}

// DeleteImpact is what deleting a record takes with it, for the page to
// show before it asks.
type DeleteImpact struct {
	Kind  string `db:"-" json:"kind"`
	Name  string `db:"-" json:"name"`
	Label string `db:"-" json:"label"`
	// Archived says whether the record is archived already, so archiving
	// instead is not offered.
	Archived     bool `db:"archived" json:"archived"`
	Schedules    int  `db:"schedules" json:"schedules"`
	Submissions  int  `db:"submissions" json:"submissions"`
	Recordings   int  `db:"recordings" json:"recordings"`
	Certificates int  `db:"certificates" json:"certificates"`
	Payments     int  `db:"payments" json:"payments"`
	Running      int  `db:"running" json:"running"`
	Questions    int  `db:"questions" json:"questions"`
	Exams        int  `db:"exams" json:"exams"`
	Participants int  `db:"participants" json:"participants"`
	Trainings    int  `db:"trainings" json:"trainings"`
	// Blocked says why the record cannot be deleted, when it cannot; the
	// page then offers only to archive it.
	Blocked string `db:"-" json:"blocked,omitempty"`
}

// impactSQL counts what a delete takes, from $1 (the record's id). Each
// row names every column of DeleteImpact it fills; the rest are zero.
// A recording is an attempt that was started in an exam that records.
var impactSQL = map[string]string{
	KindExam: `SELECT x.archived_at IS NOT NULL AS archived, x.title AS label,
		(SELECT COUNT(*) FROM schedules WHERE exam_id = x.id) AS schedules,
		(SELECT COUNT(*) FROM submissions WHERE exam_id = x.id) AS submissions,
		(SELECT COUNT(*) FROM submissions WHERE exam_id = x.id AND exam_started_time IS NOT NULL
			AND recordings_purged_at IS NULL AND (x.enable_video_proctoring OR x.enable_screen_recording)) AS recordings,
		(SELECT COUNT(*) FROM certificates WHERE exam_id = x.id) AS certificates,
		(SELECT COUNT(*) FROM payments WHERE exam_id = x.id AND status = 'Paid') AS payments,
		(SELECT COUNT(*) FROM submissions WHERE exam_id = x.id AND status = 'Started') AS running
		FROM exams x WHERE x.id = $1`,
	KindSchedule: `SELECT (x.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived, x.id AS label,
		(SELECT COUNT(*) FROM submissions WHERE schedule_id = x.id) AS submissions,
		(SELECT COUNT(*) FROM submissions WHERE schedule_id = x.id AND exam_started_time IS NOT NULL
			AND recordings_purged_at IS NULL AND (e.enable_video_proctoring OR e.enable_screen_recording)) AS recordings,
		(SELECT COUNT(*) FROM certificates WHERE schedule_id = x.id) AS certificates,
		(SELECT COUNT(*) FROM payments WHERE schedule_id = x.id AND status = 'Paid') AS payments,
		(SELECT COUNT(*) FROM submissions WHERE schedule_id = x.id AND status = 'Started') AS running
		FROM schedules x JOIN exams e ON e.id = x.exam_id WHERE x.id = $1`,
	KindSubmission: `SELECT (x.archived_at IS NOT NULL OR s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL) AS archived,
		u.full_name || ' (' || e.title || ')' AS label,
		(CASE WHEN x.exam_started_time IS NOT NULL AND x.recordings_purged_at IS NULL
			AND (e.enable_video_proctoring OR e.enable_screen_recording) THEN 1 ELSE 0 END) AS recordings,
		(SELECT COUNT(*) FROM certificates WHERE submission_id = x.id) AS certificates,
		(CASE WHEN x.status = 'Started' THEN 1 ELSE 0 END) AS running
		FROM submissions x JOIN schedules s ON s.id = x.schedule_id JOIN exams e ON e.id = x.exam_id
		JOIN users u ON u.id = x.candidate_id WHERE x.id = $1`,
	KindPartner: `SELECT x.archived_at IS NOT NULL AS archived, x.id AS label,
		(SELECT COUNT(*) FROM exams WHERE partner_id = x.id) AS exams
		FROM partners x WHERE x.id = $1`,
	KindTeam: `SELECT x.archived_at IS NOT NULL AS archived, x.id AS label,
		(SELECT COUNT(*) FROM exams WHERE team_id = x.id) AS exams,
		(SELECT COUNT(*) FROM question_categories WHERE team_id = x.id) AS questions
		FROM exam_teams x WHERE x.id = $1`,
	KindCertificateTemplate: `SELECT x.archived_at IS NOT NULL AS archived, x.id AS label,
		(SELECT COUNT(*) FROM exams WHERE certificate_template_id = x.id) AS exams,
		(SELECT COUNT(*) FROM trainings WHERE certificate_template_id = x.id) AS trainings
		FROM certificate_templates x WHERE x.id = $1`,
	KindCategory: `SELECT x.archived_at IS NOT NULL AS archived, x.id AS label,
		(SELECT COUNT(*) FROM questions WHERE category_id = x.id) AS questions,
		(SELECT COUNT(DISTINCT exam_id) FROM exam_category_settings WHERE category_id = x.id) AS exams
		FROM question_categories x WHERE x.id = $1`,
	KindQuestion: `SELECT (x.archived_at IS NOT NULL OR c.archived_at IS NOT NULL) AS archived, LEFT(x.question, 80) AS label,
		(SELECT COUNT(*) FROM exam_questions WHERE question_id = x.id) AS exams
		FROM questions x JOIN question_categories c ON c.id = x.category_id WHERE x.id = $1`,
	KindQuiz: `SELECT x.status = 'Archived' AS archived, x.title AS label,
		(SELECT COUNT(*) FROM quiz_submissions WHERE quiz_id = x.id) AS participants
		FROM quizzes x WHERE x.id = $1`,
	KindTraining: `SELECT x.archived_at IS NOT NULL AS archived, x.title AS label,
		(SELECT COUNT(DISTINCT user_id) FROM training_enrolments WHERE training_id = x.id) AS participants,
		(SELECT COUNT(*) FROM certificates WHERE training_id = x.id) AS certificates
		FROM trainings x WHERE x.id = $1`,
}

// impactRow is DeleteImpact as read, with its label.
type impactRow struct {
	DeleteImpact
	Label string `db:"label"`
}

// DeleteImpact says what deleting a record would take with it, and why it
// cannot be deleted, if it cannot.
func (c *Core) DeleteImpact(sc Scope, kind, id string) (*DeleteImpact, error) {
	if !ValidKind(kind) {
		return nil, Invalid("Unknown kind %q", kind)
	}
	if err := c.reach(sc, kind, id); err != nil {
		return nil, err
	}
	return c.impact(kind, id)
}

func (c *Core) impact(kind, id string) (*DeleteImpact, error) {
	var r impactRow
	if err := c.db.Get(&r, impactSQL[kind], id); err != nil {
		return nil, notFoundOr(err, kindNames[kind])
	}
	out := r.DeleteImpact
	out.Kind, out.Name, out.Label = kind, id, r.Label
	switch {
	case out.Running > 0 && kind == KindSubmission:
		out.Blocked = "The candidate is taking this exam now. End the attempt first, or wait until it is over."
	case out.Running > 0:
		out.Blocked = fmt.Sprintf("%d %s taking this %s now. End the attempts first, or wait until they are over.",
			out.Running, either(out.Running, "candidate is", "candidates are"), lower(kindNames[kind]))
	case out.Payments > 0:
		out.Blocked = fmt.Sprintf("%d %s for this %s. Payment records are kept: archive it instead.",
			out.Payments, either(out.Payments, "candidate has paid", "candidates have paid"), lower(kindNames[kind]))
	case kind == KindTeam && out.Exams+out.Questions > 0:
		out.Blocked = "This team still owns exams or question categories. Move or delete them first, or archive the team."
	case kind == KindCertificateTemplate && stockCertificateIndex(id) >= 0:
		// Whatever uses it, a stock template never goes.
		out.Blocked = "The templates that come with Invigil cannot be deleted. Archive it to hide it."
	case kind == KindCertificateTemplate && out.Exams > 0:
		out.Blocked = fmt.Sprintf("%d %s this template. Pick another template for them first, or archive it.",
			out.Exams, either(out.Exams, "exam uses", "exams use"))
	case kind == KindCertificateTemplate && out.Trainings > 0:
		out.Blocked = fmt.Sprintf("%d %s this template. Pick another template for them first, or archive it.",
			out.Trainings, either(out.Trainings, "training uses", "trainings use"))
	}
	return &out, nil
}

// either is one when n is 1, else many.
func either(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// deletedSubmissionsSQL lists the attempts that go with a record.
var deletedSubmissionsSQL = map[string]string{
	KindExam:       `SELECT id FROM submissions WHERE exam_id = $1`,
	KindSchedule:   `SELECT id FROM submissions WHERE schedule_id = $1`,
	KindSubmission: `SELECT id FROM submissions WHERE id = $1`,
}

// Delete removes a record with everything under it. An exam or schedule
// that candidates have paid for is kept (payment records are not
// deleted), as is one a candidate is taking now. The recordings of the
// attempts that go are deleted after the rows; those that cannot be
// deleted now are left queued for the retention job.
func (c *Core) Delete(ctx context.Context, sc Scope, kind, id string) error {
	if !ValidKind(kind) {
		return Invalid("Unknown kind %q", kind)
	}
	if err := c.reach(sc, kind, id); err != nil {
		return err
	}
	switch kind {
	case KindExam, KindSchedule, KindSubmission:
		return c.deleteAttempts(ctx, kind, id)
	case KindPartner:
		return c.DeletePartner(id)
	case KindTeam:
		return c.DeleteTeam(id)
	case KindCertificateTemplate:
		if stockCertificateIndex(id) >= 0 {
			return Conflict("The templates that come with Invigil cannot be deleted. Archive it to hide it")
		}
		t := c.track(kind, "delete_certificate_template", id)
		res, err := c.q.DeleteCertificateTemplate.Exec(id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return Conflict("An exam or a training still uses this template")
		}
		t.done(nil)
		return nil
	case KindCategory:
		return c.DeleteCategory(sc, id)
	case KindQuestion:
		return c.DeleteQuestion(sc, id)
	case KindQuiz:
		t := c.track(kind, "delete_quiz", id)
		err := execOne(c.q.DeleteQuiz, "Quiz", id)
		t.done(err)
		return err
	case KindTraining:
		return c.deleteTraining(id)
	}
	return nil
}

// deleteAttempts deletes an exam, a schedule or a submission, and queues
// the recordings of every attempt that goes with it.
func (c *Core) deleteAttempts(ctx context.Context, kind, id string) (err error) {
	im, err := c.impact(kind, id)
	if err != nil {
		return err
	}
	if im.Running > 0 {
		return c.notRunning(kind, id)
	}
	if im.Payments > 0 {
		return Conflict("%s", im.Blocked)
	}
	t := c.track(kind, "delete_"+kind, id)
	t.set("submissions", im.Submissions)
	t.set("certificates", im.Certificates)
	if kind == KindExam {
		t.set("schedules", im.Schedules)
	}
	defer func() { t.done(err) }()

	var ids []string
	err = c.inTx(func(tx *sqlx.Tx) error {
		// Lock the rows so that no attempt starts while they go.
		if err := tx.Select(&ids, deletedSubmissionsSQL[kind]+` FOR UPDATE`, id); err != nil {
			return err
		}
		var started int
		if err := tx.Get(&started, `SELECT COUNT(*) FROM submissions WHERE id = ANY($1) AND status = 'Started'`, pq.StringArray(ids)); err != nil {
			return err
		}
		if started > 0 {
			return c.notRunning(kind, id)
		}
		if len(ids) > 0 {
			if _, err := tx.Exec(`INSERT INTO recording_deletions (submission_id, queued_at)
				SELECT UNNEST($1::TEXT[]), $2 ON CONFLICT (submission_id) DO NOTHING`, pq.StringArray(ids), c.now()); err != nil {
				return err
			}
		}
		res, err := tx.Exec(`DELETE FROM `+archiveTables[kind]+` WHERE id = $1`, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return NotFound(kindNames[kind])
		}
		return nil
	})
	if err != nil {
		return err
	}
	c.forgetStored()
	// The rows are gone either way; what fails here the retention job
	// retries, so the delete itself has succeeded.
	if _, perr := c.drainRecordingDeletions(ctx, ids); perr != nil {
		c.logf("error: deleting recordings of %s %s: %v", kind, id, perr)
	}
	return nil
}

// drainRecordingDeletions deletes the queued recordings of the attempts
// named (all queued ones, oldest first, when ids is nil, up to 500), and
// returns how many it cleared. It stops at the first that fails.
func (c *Core) drainRecordingDeletions(ctx context.Context, ids []string) (int, error) {
	if ids == nil {
		if err := c.db.Select(&ids, `SELECT submission_id FROM recording_deletions ORDER BY queued_at, submission_id LIMIT 500`); err != nil {
			return 0, err
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	// Without a bucket there is nothing to delete; the queue is kept for
	// when one is set up again.
	if c.mediaStore() == nil {
		return 0, nil
	}
	done := 0
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		if err := c.deleteRecordings(ctx, id); err != nil {
			return done, err
		}
		if _, err := c.db.Exec(`DELETE FROM recording_deletions WHERE submission_id = $1`, id); err != nil {
			return done, err
		}
		done++
	}
	return done, nil
}

// QueuedRecordingDeletions counts the attempts whose recordings are still
// to be deleted.
func (c *Core) QueuedRecordingDeletions() (int, error) {
	var n int
	err := c.db.Get(&n, `SELECT COUNT(*) FROM recording_deletions`)
	return n, err
}

// scheduleArchived reads whether a schedule is archived, by its own flag
// or its exam's.
func (c *Core) scheduleArchived(id string) (bool, error) {
	var a bool
	err := c.db.Get(&a, `SELECT s.archived_at IS NOT NULL OR e.archived_at IS NOT NULL
		FROM schedules s JOIN exams e ON e.id = s.exam_id WHERE s.id = $1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, NotFound("Schedule")
	}
	return a, err
}

// errArchived is the answer to new activity on an archived exam.
func errArchived() *Error { return Forbidden("This exam is no longer available") }
