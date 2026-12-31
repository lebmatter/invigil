package models

import (
	"database/sql/driver"
	"fmt"
	"sync/atomic"
	"time"
)

// DateTime is a timestamp that the API writes as "2006-01-02 15:04:05" in
// the site's time zone (Zone). The page scripts were written against that
// format (they slice and re-join the string), so it is kept as the wire
// format.
type DateTime struct{ time.Time }

var zone atomic.Pointer[func() *time.Location]

// SetZone sets where the site's time zone is read from: the zone DateTime
// is written in. Nil means the server's own zone.
func SetZone(f func() *time.Location) {
	if f == nil {
		zone.Store(nil)
		return
	}
	zone.Store(&f)
}

// Zone is the site's time zone, as SetZone was told; the server's own
// until then.
func Zone() *time.Location {
	if f := zone.Load(); f != nil {
		if loc := (*f)(); loc != nil {
			return loc
		}
	}
	return time.Local
}

// DateTimeLayout is the wire format of DateTime.
const DateTimeLayout = "2006-01-02 15:04:05"

// NewDateTime wraps t.
func NewDateTime(t time.Time) DateTime { return DateTime{t} }

// String formats the time in the site's zone.
func (d DateTime) String() string {
	if d.IsZero() {
		return ""
	}
	return d.In(Zone()).Format(DateTimeLayout)
}

// MarshalJSON implements json.Marshaler. The zero time is null.
func (d DateTime) MarshalJSON() ([]byte, error) {
	if d.IsZero() {
		return []byte("null"), nil
	}
	return []byte(`"` + d.String() + `"`), nil
}

// Scan implements sql.Scanner.
func (d *DateTime) Scan(src any) error {
	switch v := src.(type) {
	case nil:
		d.Time = time.Time{}
	case time.Time:
		d.Time = v
	default:
		return fmt.Errorf("models: cannot scan %T into DateTime", src)
	}
	return nil
}

// Value implements driver.Valuer.
func (d DateTime) Value() (driver.Value, error) {
	if d.IsZero() {
		return nil, nil
	}
	return d.Time, nil
}

// Schedule types and computed statuses.
const (
	ScheduleFixed    = "Fixed"
	ScheduleFlexible = "Flexible"

	// Schedule.AnswerReview: as the exam says, or always or never here.
	ReviewExamSetting = "Exam Setting"
	ReviewAllow       = "Allow"
	ReviewDoNotAllow  = "Do Not Allow"

	StatusUpcoming  = "Upcoming"
	StatusOngoing   = "Ongoing"
	StatusCompleted = "Completed"
)

// Schedule is one sitting of an exam. Duration, title, partner and
// certificate template come from its exam.
type Schedule struct {
	ID                   string   `db:"id" json:"name"`
	ExamID               string   `db:"exam_id" json:"exam"`
	ShortUUID            string   `db:"short_uuid" json:"short_uuid"`
	Badge                string   `db:"badge" json:"badge"`
	StartDateTime        DateTime `db:"start_date_time" json:"start_date_time"`
	ScheduleType         string   `db:"schedule_type" json:"schedule_type"`
	ScheduleExpireInDays int      `db:"schedule_expire_in_days" json:"schedule_expire_in_days"`
	AutoAssignBatchUsers bool     `db:"auto_assign_batch_users" json:"auto_assign_batch_users"`
	// AnswerReview overrides the exam's AllowAnswerReview for this schedule.
	AnswerReview string    `db:"answer_review" json:"answer_review"`
	CreatedBy    *int64    `db:"created_by" json:"-"`
	CreatedAt    time.Time `db:"created_at" json:"-"`
	UpdatedAt    time.Time `db:"updated_at" json:"-"`

	ExamTitle           string  `db:"exam_title" json:"exam_title"`
	Duration            int     `db:"duration" json:"duration"`
	PartnerID           *string `db:"partner_id" json:"-"`
	TeamID              *string `db:"team_id" json:"team"`
	CertificateTemplate *string `db:"certificate_template_id" json:"certificate_template"`
	EvaluationRequired  bool    `db:"evaluation_required" json:"-"`
	CandidateCount      int     `db:"candidate_count" json:"candidate_count"`
	Archive

	// Computed from the clock when the schedule is loaded.
	Status      string   `db:"-" json:"status"`
	EndDateTime DateTime `db:"-" json:"end_date_time"`
}

// End returns when the schedule closes. A Fixed schedule runs for the exam
// duration. A Flexible one can be started any time within its window and
// still run for the full duration, so it closes after window + duration.
func (s *Schedule) End() time.Time {
	end := s.StartDateTime.Add(time.Duration(s.Duration) * time.Minute)
	if s.ScheduleType == ScheduleFlexible {
		end = end.AddDate(0, 0, s.ScheduleExpireInDays)
	}
	return end
}

// StatusAt returns Upcoming, Ongoing or Completed at the given moment.
// extraMinutes extends the end (additional time given to a candidate).
func (s *Schedule) StatusAt(now time.Time, extraMinutes int) string {
	if now.Before(s.StartDateTime.Time) {
		return StatusUpcoming
	}
	if now.After(s.End().Add(time.Duration(extraMinutes) * time.Minute)) {
		return StatusCompleted
	}
	return StatusOngoing
}

// Examiner is a user who proctors and/or evaluates a schedule.
type Examiner struct {
	UserID      int64  `db:"user_id" json:"user_id"`
	Email       string `db:"email" json:"examiner"`
	FullName    string `db:"full_name" json:"full_name"`
	CanProctor  bool   `db:"can_proctor" json:"can_proctor"`
	CanEvaluate bool   `db:"can_evaluate" json:"can_evaluate"`
}

// Batch is a named group of candidates.
type Batch struct {
	ID          string    `db:"id" json:"name"`
	Description string    `db:"description" json:"description"`
	PartnerID   *string   `db:"partner_id" json:"partner"`
	CreatedAt   time.Time `db:"created_at" json:"-"`
	UserCount   int       `db:"user_count" json:"user_count"`
}

// BatchUser is a member of a batch.
type BatchUser struct {
	UserID   int64  `db:"user_id" json:"user_id"`
	Email    string `db:"email" json:"candidate"`
	FullName string `db:"full_name" json:"full_name"`
	Enabled  bool   `db:"enabled" json:"enabled"`
}

// Submission statuses.
const (
	SubRegistered   = "Registered"
	SubCancelled    = "Registration Cancelled"
	SubStarted      = "Started"
	SubSubmitted    = "Submitted"
	SubTerminated   = "Terminated"
	SubNotAttempted = "Not Attempted"
)

// ScheduleCandidate is a row of a schedule's candidate list.
type ScheduleCandidate struct {
	ID                string  `db:"id" json:"name"`
	Candidate         string  `db:"candidate" json:"candidate"`
	CandidateName     string  `db:"candidate_name" json:"candidate_name"`
	Status            string  `db:"status" json:"status"`
	TotalMarks        float64 `db:"total_marks" json:"total_marks"`
	ResultStatus      string  `db:"result_status" json:"result_status"`
	IssuedCertificate *string `db:"issued_certificate" json:"issued_certificate"`
	ExamTotalMarks    int     `db:"exam_total_marks" json:"exam_total_marks"`
	AssignedProctor   *string `db:"assigned_proctor" json:"assigned_proctor"`
	AssignedEvaluator *string `db:"assigned_evaluator" json:"assigned_evaluator"`
	Batch             *string `db:"batch_id" json:"batch"`
}

// UserRef is the short form of a user in search results. Name is the email,
// which is what the page scripts use as the user's identifier.
type UserRef struct {
	ID       int64  `db:"id" json:"id"`
	Name     string `db:"email" json:"name"`
	FullName string `db:"full_name" json:"full_name"`
}
