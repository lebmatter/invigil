package models

import (
	"errors"
	"io"
	"time"
)

// Evaluation and result states.
const (
	// Per answer.
	AnswerNotAttempted = "Not Attempted"
	AnswerPending      = "Pending"
	AnswerAuto         = "Auto"
	AnswerDone         = "Done"

	// Per submission.
	EvalNA       = "NA"
	EvalPending  = "Pending"
	EvalFinished = "Finished"

	ResultNA     = "NA"
	ResultPassed = "Passed"
	ResultFailed = "Failed"
)

// Message senders, kinds and the warnings the exam page raises.
const (
	FromCandidate = "Candidate"
	FromProctor   = "Proctor"
	FromSystem    = "System"

	MsgGeneral  = "General"
	MsgWarning  = "Warning"
	MsgCritical = "Critical"

	WarnTabChange       = "tabchange"
	WarnMonitorChange   = "monitorchange"
	WarnNoWebcam        = "nowebcam"
	WarnNoFace          = "noface"
	WarnNoFaceTimeout   = "nofacetimeout"
	WarnNoWebcamTimeout = "nowebcamtimeout"
	WarnFullscreenExit  = "fullscreenexit"
	WarnScreenLost      = "screencapturelost"
	WarnNoScreenTimeout = "noscreencapturetimeout"
	WarnOther           = "other"

	// WarnRecordingQuality marks the System note that a candidate's webcam
	// recording changed quality (core.PostRecordingQuality). Only the
	// proctor's side reads it, and the exam page cannot post it as a
	// message, so it is not in WarningTypes.
	WarnRecordingQuality = "recordingquality"
)

// WarningTypes lists every valid warning type.
var WarningTypes = []string{WarnTabChange, WarnMonitorChange, WarnNoWebcam, WarnNoFace, WarnNoFaceTimeout,
	WarnNoWebcamTimeout, WarnFullscreenExit, WarnScreenLost, WarnNoScreenTimeout, WarnOther}

// Submission is one candidate's attempt at a schedule.
type Submission struct {
	ID                  string     `db:"id" json:"name"`
	ScheduleID          string     `db:"schedule_id" json:"exam_schedule"`
	ExamID              string     `db:"exam_id" json:"exam"`
	CandidateID         int64      `db:"candidate_id" json:"-"`
	ShortUUID           string     `db:"short_uuid" json:"short_uuid"`
	Status              string     `db:"status" json:"status"`
	ExamStartedTime     *time.Time `db:"exam_started_time" json:"exam_started_time"`
	ExamSubmittedTime   *time.Time `db:"exam_submitted_time" json:"exam_submitted_time"`
	AdditionalTimeGiven int        `db:"additional_time_given" json:"additional_time_given"`
	TotalMarks          float64    `db:"total_marks" json:"total_marks"`
	ResultStatus        string     `db:"result_status" json:"result_status"`
	EvaluationStatus    string     `db:"evaluation_status" json:"evaluation_status"`
	AssignedProctorID   *int64     `db:"assigned_proctor_id" json:"-"`
	AssignedEvaluatorID *int64     `db:"assigned_evaluator_id" json:"-"`
	BatchID             *string    `db:"batch_id" json:"batch"`
	WarningCount        int        `db:"warning_count" json:"warning_count"`
	FaceCountChanges    int        `db:"face_count_changes" json:"face_count_changes"`
	TotalAwayTime       float64    `db:"total_away_time" json:"total_away_time"`
	TotalDistractedTime float64    `db:"total_distracted_time" json:"total_distracted_time"`
	AttentionScore      int        `db:"attention_score" json:"attention_score"`
	// EvaluatedAt is when an evaluator finished marking the paper.
	EvaluatedAt *time.Time `db:"evaluated_at" json:"-"`
	CreatedAt   time.Time  `db:"created_at" json:"-"`
	UpdatedAt   time.Time  `db:"updated_at" json:"-"`

	Candidate         string  `db:"candidate" json:"candidate"`
	CandidateName     string  `db:"candidate_name" json:"candidate_name"`
	AssignedProctor   *string `db:"assigned_proctor" json:"assigned_proctor"`
	AssignedEvaluator *string `db:"assigned_evaluator" json:"assigned_evaluator"`
	Archive
}

// Open reports whether the attempt can still change: registered or under way.
func (s *Submission) Open() bool { return s.Status == SubRegistered || s.Status == SubStarted }

// Answer is a candidate's response to one question of their paper.
type Answer struct {
	ID                int64     `db:"id" json:"-"`
	SubmissionID      string    `db:"submission_id" json:"-"`
	QuestionID        string    `db:"question_id" json:"exam_question"`
	SeqNo             int       `db:"seq_no" json:"seq_no"`
	MarkedForLater    bool      `db:"marked_for_later" json:"marked_for_later"`
	Answer            string    `db:"answer" json:"answer"`
	IsCorrect         bool      `db:"is_correct" json:"is_correct"`
	EvaluationStatus  string    `db:"evaluation_status" json:"evaluation_status"`
	EvaluatorID       *int64    `db:"evaluator_id" json:"-"`
	EvaluatorResponse string    `db:"evaluator_response" json:"evaluator_response"`
	Mark              float64   `db:"mark" json:"mark"`
	UpdatedAt         time.Time `db:"updated_at" json:"-"`
}

// StoredObject is a file in the recordings bucket.
type StoredObject struct {
	Key      string
	Size     int64
	Modified time.Time
}

// ErrBadRange is an HTTP Range a stored object cannot satisfy.
var ErrBadRange = errors.New("range not satisfiable")

// MediaObject is an object being read from the recordings bucket, or the
// part of it a Range asked for. The reader closes Body.
type MediaObject struct {
	Body   io.ReadCloser
	Length int64
	// ContentRange is set when only a part was read ("bytes 0-9/100").
	ContentRange string
	ContentType  string
	Modified     time.Time
}

// Message is a chat line or warning on a submission. The JSON names are
// the ones the chat scripts read.
type Message struct {
	ID            int64     `db:"id" json:"id"`
	From          string    `db:"sender" json:"from"`
	Message       string    `db:"message" json:"message"`
	TypeOfMessage string    `db:"type_of_message" json:"type_of_message"`
	WarningType   string    `db:"warning_type" json:"warning_type"`
	Creation      time.Time `db:"created_at" json:"creation"`
}
