package core

import (
	"context"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// ScheduleInput is the studio's schedule payload. On update, absent fields
// keep their stored values.
type ScheduleInput struct {
	Name                 string    `json:"name"`
	ScheduleName         string    `json:"schedule_name"`
	Exam                 string    `json:"exam"`
	StartDateTime        *string   `json:"start_date_time"`
	ScheduleType         *string   `json:"schedule_type"`
	ScheduleExpireInDays *FlexInt  `json:"schedule_expire_in_days"`
	Badge                *string   `json:"badge"`
	AutoAssignBatchUsers *FlexBool `json:"auto_assign_batch_users"`
	// AnswerReview is "Exam Setting", "Allow" or "Do Not Allow".
	AnswerReview *string `json:"answer_review"`
}

// stampSchedule fills the fields computed from the clock.
func (c *Core) stampSchedule(s *models.Schedule) {
	s.Status = s.StatusAt(c.now(), 0)
	s.EndDateTime = models.NewDateTime(s.End())
}

func (c *Core) getSchedule(id string) (*models.Schedule, error) {
	var s models.Schedule
	if err := c.q.GetSchedule.Get(&s, id); err != nil {
		return nil, notFoundOr(err, "Schedule")
	}
	c.stampSchedule(&s)
	return &s, nil
}

// GetSchedule returns a schedule whose exam the caller may access.
func (c *Core) GetSchedule(sc Scope, id string) (*models.Schedule, error) {
	s, err := c.getSchedule(id)
	if err != nil {
		return nil, err
	}
	if !sc.owns(s.PartnerID, s.TeamID) {
		return nil, Forbidden("You do not have permission to access this schedule")
	}
	return s, nil
}

// ViewSchedule returns a schedule whose results the caller may read: one
// they own, or one of an exam whose team shares its results with them.
func (c *Core) ViewSchedule(sc Scope, id string) (*models.Schedule, error) {
	s, err := c.getSchedule(id)
	if err != nil {
		return nil, err
	}
	if !sc.sees(kindResults, s.PartnerID, s.TeamID) {
		return nil, Forbidden("You do not have permission to access this schedule")
	}
	return s, nil
}

// GetScheduleByUUID looks a schedule up by its invite code. It is not
// scoped: the code itself is the credential for the invite page.
func (c *Core) GetScheduleByUUID(uuid string) (*models.Schedule, error) {
	var s models.Schedule
	if err := c.q.GetScheduleByUUID.Get(&s, uuid); err != nil {
		return nil, notFoundOr(err, "Schedule")
	}
	c.stampSchedule(&s)
	return &s, nil
}

// InviteLink is the URL candidates use to register themselves.
func (c *Core) InviteLink(s *models.Schedule) string {
	return c.opt.RootURL + "/exam/invite/" + s.ShortUUID
}

// QuerySchedules lists the caller's live schedules, earliest first. exam
// may be "" for all exams.
func (c *Core) QuerySchedules(sc Scope, exam string) ([]models.Schedule, error) {
	return c.querySchedules(sc, exam, "", Live)
}

// QuerySchedulesIn is QuerySchedules for the archived schedules, or both.
func (c *Core) QuerySchedulesIn(sc Scope, exam string, af ArchiveFilter) ([]models.Schedule, error) {
	return c.querySchedules(sc, exam, "", af)
}

// ViewSchedules is QuerySchedules with the schedules of exams whose
// results are shared with the caller added.
func (c *Core) ViewSchedules(sc Scope, exam string) ([]models.Schedule, error) {
	return c.querySchedules(sc, exam, kindResults, Live)
}

func (c *Core) querySchedules(sc Scope, exam, kind string, af ArchiveFilter) ([]models.Schedule, error) {
	out := []models.Schedule{}
	narrow, teams := sc.teamFilter(kind)
	if err := c.q.QuerySchedules.Select(&out, sc.filter(), exam, narrow, teams, af); err != nil {
		return nil, err
	}
	for i := range out {
		c.stampSchedule(&out[i])
	}
	return out, nil
}

// OngoingSchedules lists the caller's schedules that are open right now.
func (c *Core) OngoingSchedules(sc Scope) ([]models.Schedule, error) {
	all, err := c.QuerySchedules(sc, "")
	if err != nil {
		return nil, err
	}
	out := []models.Schedule{}
	for _, s := range all {
		if s.Status == models.StatusOngoing {
			out = append(out, s)
		}
	}
	return out, nil
}

// ConflictingSchedules lists the caller's schedules that overlap the window
// [start, start+durationMinutes), leaving out the schedule named exclude.
func (c *Core) ConflictingSchedules(sc Scope, start time.Time, durationMinutes int, exclude string) ([]models.Schedule, error) {
	all, err := c.QuerySchedules(sc, "")
	if err != nil {
		return nil, err
	}
	end := start.Add(time.Duration(durationMinutes) * time.Minute)
	out := []models.Schedule{}
	for _, s := range all {
		if s.ID == exclude {
			continue
		}
		if s.StartDateTime.Before(end) && s.End().After(start) {
			out = append(out, s)
		}
	}
	return out, nil
}

func validateSchedule(s *models.Schedule) error {
	if s.ScheduleType != models.ScheduleFixed && s.ScheduleType != models.ScheduleFlexible {
		return Invalid("Schedule type must be Fixed or Flexible")
	}
	if s.ScheduleType == models.ScheduleFlexible && s.ScheduleExpireInDays < 1 {
		return Invalid("A flexible schedule must stay open for at least 1 day")
	}
	if s.ScheduleExpireInDays < 0 || s.ScheduleExpireInDays > 365 {
		return Invalid("A schedule can stay open for at most 365 days")
	}
	if s.StartDateTime.IsZero() {
		return Invalid("Start date and time are required")
	}
	if len(s.Badge) > 40 {
		return Invalid("Badge text is too long")
	}
	if !oneOf(s.AnswerReview, models.ReviewExamSetting, models.ReviewAllow, models.ReviewDoNotAllow) {
		return Invalid("Answer review must be Exam Setting, Allow or Do Not Allow")
	}
	return nil
}

// SaveSchedule creates or updates a schedule. Only staff may do this.
//
// The start time can be moved only while the schedule has not started, so
// candidates who are mid-exam never have the window shifted under them.
func (c *Core) SaveSchedule(sc Scope, in ScheduleInput) (*models.Schedule, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}

	var s *models.Schedule
	isNew := in.Name == ""
	if isNew {
		id := strings.TrimSpace(in.ScheduleName)
		if id == "" {
			return nil, Invalid("Schedule name is required")
		}
		if len(id) > 140 {
			return nil, Invalid("Schedule name is too long")
		}
		e, err := c.GetExam(sc, in.Exam)
		if err != nil {
			if ErrCode(err) == 404 {
				return nil, Invalid("Select an exam for this schedule")
			}
			return nil, err
		}
		if e.Archived {
			return nil, Conflict("This exam is archived. Unarchive it to schedule it")
		}
		s = &models.Schedule{
			ID: id, ExamID: in.Exam, ShortUUID: NewShortUUID(), Badge: "Exam",
			ScheduleType: models.ScheduleFixed, ScheduleExpireInDays: 7, AnswerReview: models.ReviewExamSetting,
		}
		if sc.UserID != 0 {
			s.CreatedBy = &sc.UserID
		}
	} else {
		var err error
		if s, err = c.GetSchedule(sc, in.Name); err != nil {
			return nil, err
		}
	}

	wasStart := s.StartDateTime.Time
	if in.StartDateTime != nil && strings.TrimSpace(*in.StartDateTime) != "" {
		t, err := c.ParseTime(*in.StartDateTime)
		if err != nil {
			return nil, err
		}
		if !isNew && !t.Equal(s.StartDateTime.Time) && s.Status != models.StatusUpcoming {
			return nil, Invalid("The start time cannot be changed once a schedule has started")
		}
		s.StartDateTime = models.NewDateTime(t)
	}
	setStr(&s.ScheduleType, in.ScheduleType)
	setInt(&s.ScheduleExpireInDays, in.ScheduleExpireInDays)
	setStr(&s.Badge, in.Badge)
	setBool(&s.AutoAssignBatchUsers, in.AutoAssignBatchUsers)
	setStr(&s.AnswerReview, in.AnswerReview)
	if s.AnswerReview == "" {
		s.AnswerReview = models.ReviewExamSetting
	}
	if err := validateSchedule(s); err != nil {
		return nil, err
	}
	t := c.track("schedule", "save_schedule", in.Name)
	if isNew {
		t.ch.action = "create_schedule"
	}

	if isNew {
		_, err := c.q.InsertSchedule.Exec(s.ID, s.ExamID, s.ShortUUID, s.Badge, s.StartDateTime.Time,
			s.ScheduleType, s.ScheduleExpireInDays, s.AutoAssignBatchUsers, s.CreatedBy, s.AnswerReview)
		if err != nil {
			if isUniqueViolation(err) {
				return nil, Conflict("A schedule named %s already exists", s.ID)
			}
			return nil, err
		}
	} else if err := execOne(c.q.UpdateSchedule, "Schedule", s.ID, s.Badge, s.StartDateTime.Time,
		s.ScheduleType, s.ScheduleExpireInDays, s.AutoAssignBatchUsers, s.AnswerReview); err != nil {
		return nil, err
	} else if !s.StartDateTime.Time.Equal(wasStart) {
		// Reminded for the old start, the candidates are reminded again
		// before the new one.
		if _, err := c.q.ResetExamReminders.Exec(s.ID); err != nil {
			return nil, err
		}
	}
	t.setID(s.ID)
	t.done(nil)
	return c.getSchedule(s.ID)
}

// DeleteSchedule removes a schedule with its submissions and their
// recordings (see Delete).
func (c *Core) DeleteSchedule(sc Scope, id string) error {
	return c.Delete(context.Background(), sc, KindSchedule, id)
}

// --- examiners -------------------------------------------------------------

// ExaminerInput names an examiner by email (or user id) and their duties.
type ExaminerInput struct {
	Examiner    string   `json:"examiner"`
	UserID      int64    `json:"user_id"`
	CanProctor  FlexBool `json:"can_proctor"`
	CanEvaluate FlexBool `json:"can_evaluate"`
}

// ScheduleExaminers lists a schedule's examiners.
func (c *Core) ScheduleExaminers(sc Scope, id string) ([]models.Examiner, error) {
	if _, err := c.GetSchedule(sc, id); err != nil {
		return nil, err
	}
	out := []models.Examiner{}
	err := c.q.GetScheduleExaminers.Select(&out, id)
	return out, err
}

// SetScheduleExaminers replaces a schedule's examiners (staff only), grants
// each the proctor/evaluator role their duty needs, and rebalances the
// schedule's submissions across the new set.
func (c *Core) SetScheduleExaminers(sc Scope, id string, in []ExaminerInput) (r0 []models.Examiner, err error) {
	t := c.track("schedule", "set_schedule_examiners", id)
	defer func() { t.done(err) }()
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	s, err := c.GetSchedule(sc, id)
	if err != nil {
		return nil, err
	}

	type row struct {
		id                int64
		proctor, evaluate bool
	}
	rows := []row{}
	seen := map[int64]bool{}
	for _, e := range in {
		var u *models.User
		if e.UserID != 0 {
			u, err = c.GetUser(e.UserID)
		} else {
			u, err = c.GetUserByEmail(e.Examiner)
		}
		if err != nil {
			if ErrCode(err) == 404 || ErrCode(err) == 400 {
				return nil, Invalid("Examiner %s is not a user", e.Examiner)
			}
			return nil, err
		}
		if seen[u.ID] {
			return nil, Invalid("%s is listed twice", u.Email)
		}
		seen[u.ID] = true
		if !e.CanProctor && !e.CanEvaluate {
			return nil, Invalid("%s must proctor, evaluate or both", u.Email)
		}
		rows = append(rows, row{u.ID, bool(e.CanProctor), bool(e.CanEvaluate)})
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Stmtx(c.q.DeleteScheduleExaminers).Exec(id); err != nil {
		return nil, err
	}
	for _, r := range rows {
		if _, err := tx.Stmtx(c.q.InsertScheduleExaminer).Exec(id, r.id, r.proctor, r.evaluate); err != nil {
			return nil, err
		}
		if r.proctor {
			if _, err := tx.Stmtx(c.q.AddUserRole).Exec(r.id, models.RoleProctor); err != nil {
				return nil, err
			}
		}
		if r.evaluate {
			if _, err := tx.Stmtx(c.q.AddUserRole).Exec(r.id, models.RoleEvaluator); err != nil {
				return nil, err
			}
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	if err := c.rebalanceExaminers(s); err != nil {
		return nil, err
	}
	return c.ScheduleExaminers(sc, id)
}

// examinerPools returns the schedule's proctor and evaluator ids. Evaluators
// are only used when the exam has questions that need manual marking.
func (c *Core) examinerPools(s *models.Schedule) (proctors, evaluators []int64, err error) {
	var ex []models.Examiner
	if err := c.q.GetScheduleExaminers.Select(&ex, s.ID); err != nil {
		return nil, nil, err
	}
	for _, e := range ex {
		if e.CanProctor {
			proctors = append(proctors, e.UserID)
		}
		if e.CanEvaluate && s.EvaluationRequired {
			evaluators = append(evaluators, e.UserID)
		}
	}
	return proctors, evaluators, nil
}

// leastLoaded returns the id with the fewest assignments (first wins a tie)
// and counts the new assignment. It returns nil for an empty pool.
func leastLoaded(pool []int64, load map[int64]int) *int64 {
	if len(pool) == 0 {
		return nil
	}
	best := pool[0]
	for _, id := range pool[1:] {
		if load[id] < load[best] {
			best = id
		}
	}
	load[best]++
	return &best
}

// rebalanceExaminers spreads all of a schedule's submissions evenly over
// its current examiners.
func (c *Core) rebalanceExaminers(s *models.Schedule) error {
	proctors, evaluators, err := c.examinerPools(s)
	if err != nil {
		return err
	}
	var ids []string
	if err := c.q.GetScheduleSubmissionIDs.Select(&ids, s.ID); err != nil {
		return err
	}
	pLoad, eLoad := map[int64]int{}, map[int64]int{}
	for _, id := range ids {
		if _, err := c.q.SetSubmissionExaminers.Exec(id, leastLoaded(proctors, pLoad), leastLoaded(evaluators, eLoad)); err != nil {
			return err
		}
	}
	return nil
}

type assignmentCount struct {
	UserID int64 `db:"user_id"`
	Count  int   `db:"count"`
}

// nextExaminers picks the least-loaded proctor and evaluator for a new
// submission of the schedule.
func (c *Core) nextExaminers(s *models.Schedule) (proctor, evaluator *int64, err error) {
	proctors, evaluators, err := c.examinerPools(s)
	if err != nil || (len(proctors) == 0 && len(evaluators) == 0) {
		return nil, nil, err
	}
	load := func(stmt interface {
		Select(dest any, args ...any) error
	}) (map[int64]int, error) {
		var rows []assignmentCount
		if err := stmt.Select(&rows, s.ID); err != nil {
			return nil, err
		}
		m := map[int64]int{}
		for _, r := range rows {
			m[r.UserID] = r.Count
		}
		return m, nil
	}
	pLoad, err := load(c.q.CountProctorAssignments)
	if err != nil {
		return nil, nil, err
	}
	eLoad, err := load(c.q.CountEvaluatorAssignments)
	if err != nil {
		return nil, nil, err
	}
	return leastLoaded(proctors, pLoad), leastLoaded(evaluators, eLoad), nil
}

// --- batch assignments -----------------------------------------------------

// ScheduleBatches lists the batches assigned to a schedule.
func (c *Core) ScheduleBatches(sc Scope, id string) ([]string, error) {
	if _, err := c.GetSchedule(sc, id); err != nil {
		return nil, err
	}
	out := []string{}
	err := c.q.GetScheduleBatches.Select(&out, id)
	return out, err
}

// SetScheduleBatches replaces the batches assigned to a schedule (staff
// only) and registers every member of those batches who is not yet
// registered. Removing a batch does not cancel existing registrations.
func (c *Core) SetScheduleBatches(sc Scope, id string, batches []string) (r0 RegisterResult, err error) {
	t := c.track("schedule", "set_schedule_batches", id)
	defer func() {
		t.set("registered", r0.Added)
		t.done(err)
	}()
	res := RegisterResult{InvalidUsers: []string{}}
	if err := sc.requireStaff(); err != nil {
		return res, err
	}
	s, err := c.GetSchedule(sc, id)
	if err != nil {
		return res, err
	}
	uniq := []string{}
	seen := map[string]bool{}
	for _, b := range batches {
		b = strings.TrimSpace(b)
		if b == "" || seen[b] {
			continue
		}
		seen[b] = true
		uniq = append(uniq, b)
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return res, err
	}
	defer tx.Rollback()
	if _, err := tx.Stmtx(c.q.DeleteScheduleBatches).Exec(id); err != nil {
		return res, err
	}
	for _, b := range uniq {
		if _, err := tx.Stmtx(c.q.InsertScheduleBatch).Exec(id, b); err != nil {
			if isForeignKeyViolation(err) {
				return res, Invalid("Batch %s does not exist", b)
			}
			return res, err
		}
	}
	if err := tx.Commit(); err != nil {
		return res, err
	}

	for _, b := range uniq {
		r, err := c.registerBatch(s, b)
		if err != nil {
			return res, err
		}
		res.Added += r.Added
		res.Duplicates += r.Duplicates
	}
	return res, nil
}
