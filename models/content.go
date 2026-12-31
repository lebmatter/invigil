package models

import (
	"time"

	"github.com/lib/pq"
)

// In the JSON the frontend exchanges, every record's identifier is called
// "name" (a holdover from the exampro API the page scripts were written for).

// Partner is a tenant that owns exams, question categories, batches and quizzes.
type Partner struct {
	ID          string    `db:"id" json:"name"`
	Logo        string    `db:"logo" json:"logo"`
	IsActive    bool      `db:"is_active" json:"is_active"`
	Description string    `db:"description" json:"description"`
	CreatedAt   time.Time `db:"created_at" json:"created_at"`
	UpdatedAt   time.Time `db:"updated_at" json:"updated_at"`
	UserCount   int       `db:"user_count" json:"user_count"`
	Archive
}

// Team visibility settings: who, besides a team's own managers, may see
// its questions or its results.
const (
	VisibleTeam     = "team"
	VisibleAll      = "all"
	VisibleSelected = "selected"
)

// What a caller may do with a record they can see.
const (
	AccessManage = "manage"
	// AccessView is read-only: the record belongs to another team that
	// shares it.
	AccessView = "view"
)

// Team is an exam team: it owns exams and question categories, and its
// managers work inside it. Its ID is its name.
type Team struct {
	ID                  string    `db:"id" json:"name"`
	Description         string    `db:"description" json:"description"`
	QuestionsVisibility string    `db:"questions_visibility" json:"questions_visibility"`
	ResultsVisibility   string    `db:"results_visibility" json:"results_visibility"`
	CreatedAt           time.Time `db:"created_at" json:"created_at"`
	UpdatedAt           time.Time `db:"updated_at" json:"updated_at"`
	ManagerCount        int       `db:"manager_count" json:"manager_count"`
	ExamCount           int       `db:"exam_count" json:"exam_count"`
	CategoryCount       int       `db:"category_count" json:"category_count"`
	// The teams named when the matching visibility is "selected".
	QuestionsTeams pq.StringArray `db:"questions_teams" json:"questions_teams"`
	ResultsTeams   pq.StringArray `db:"results_teams" json:"results_teams"`
	Archive
}

// Category groups questions. Its ID is its title.
type Category struct {
	ID                     string    `db:"id" json:"name"`
	HelpMinimumReadingTime int       `db:"help_minimum_reading_time" json:"help_minimum_reading_time"`
	PartnerID              *string   `db:"partner_id" json:"partner"`
	TeamID                 *string   `db:"team_id" json:"team"`
	CreatedAt              time.Time `db:"created_at" json:"created_at"`
	QuestionCount          int       `db:"question_count" json:"question_count"`
	Archive
	// Access is what the caller may do with it; set when it is listed.
	Access string `db:"-" json:"access,omitempty"`
}

// Question types.
const (
	TypeChoices   = "Choices"
	TypeUserInput = "User Input"
	TypeMixed     = "Mixed"
)

// Question is a question-bank entry. Options are stored flat (option_1..4),
// as the exam page expects them.
type Question struct {
	ID       string `db:"id" json:"name"`
	Question string `db:"question" json:"question"`
	Type     string `db:"type" json:"type"`

	Option1 string `db:"option_1" json:"option_1"`
	Option2 string `db:"option_2" json:"option_2"`
	Option3 string `db:"option_3" json:"option_3"`
	Option4 string `db:"option_4" json:"option_4"`

	IsCorrect1 bool `db:"is_correct_1" json:"is_correct_1"`
	IsCorrect2 bool `db:"is_correct_2" json:"is_correct_2"`
	IsCorrect3 bool `db:"is_correct_3" json:"is_correct_3"`
	IsCorrect4 bool `db:"is_correct_4" json:"is_correct_4"`

	Explanation1 string `db:"explanation_1" json:"explanation_1"`
	Explanation2 string `db:"explanation_2" json:"explanation_2"`
	Explanation3 string `db:"explanation_3" json:"explanation_3"`
	Explanation4 string `db:"explanation_4" json:"explanation_4"`

	Possibility1 string `db:"possibility_1" json:"possibility_1"`
	Possibility2 string `db:"possibility_2" json:"possibility_2"`
	Possibility3 string `db:"possibility_3" json:"possibility_3"`
	Possibility4 string `db:"possibility_4" json:"possibility_4"`

	Multiple bool `db:"multiple" json:"multiple"`

	DescriptionImage string `db:"description_image" json:"description_image"`
	Option1Image     string `db:"option_1_image" json:"option_1_image"`
	Option2Image     string `db:"option_2_image" json:"option_2_image"`
	Option3Image     string `db:"option_3_image" json:"option_3_image"`
	Option4Image     string `db:"option_4_image" json:"option_4_image"`

	CategoryID string `db:"category_id" json:"category"`
	Difficulty string `db:"difficulty" json:"difficulty"`
	Mark       int    `db:"mark" json:"mark"`

	HelpShow        string `db:"help_show" json:"help_show"`
	HelpType        string `db:"help_type" json:"help_type"`
	HelpLink        string `db:"help_link" json:"help_link"`
	HelpText        string `db:"help_text" json:"help_text"`
	HelperTextImage string `db:"helper_text_image" json:"helper_text_image"`

	CreatedBy *int64    `db:"created_by" json:"-"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
	Archive

	HelpQuiz []HelpQuiz `db:"-" json:"help_quiz"`
}

// Options returns the four option texts in order.
func (q *Question) Options() [4]string {
	return [4]string{q.Option1, q.Option2, q.Option3, q.Option4}
}

// Correct returns the four correctness flags in order.
func (q *Question) Correct() [4]bool {
	return [4]bool{q.IsCorrect1, q.IsCorrect2, q.IsCorrect3, q.IsCorrect4}
}

// OptionImages returns the four option image URLs in order.
func (q *Question) OptionImages() [4]string {
	return [4]string{q.Option1Image, q.Option2Image, q.Option3Image, q.Option4Image}
}

// Explanations returns the four option explanations in order.
func (q *Question) Explanations() [4]string {
	return [4]string{q.Explanation1, q.Explanation2, q.Explanation3, q.Explanation4}
}

// Possibilities returns the reference answers of a User Input question.
func (q *Question) Possibilities() [4]string {
	return [4]string{q.Possibility1, q.Possibility2, q.Possibility3, q.Possibility4}
}

// HelpQuiz is one row of the short quiz shown with a question's help text.
type HelpQuiz struct {
	ID            int64  `db:"id" json:"-"`
	QuestionID    string `db:"question_id" json:"-"`
	Idx           int    `db:"idx" json:"-"`
	QuizQuestion  string `db:"quiz_question" json:"quiz_question"`
	Choice1       string `db:"choice_1" json:"choice_1"`
	Choice2       string `db:"choice_2" json:"choice_2"`
	Choice3       string `db:"choice_3" json:"choice_3"`
	CorrectChoice int    `db:"correct_choice" json:"correct_choice"`
}

// ProctorRules say which proctoring warnings end an exam on their own, and
// when. Monitor changes and fullscreen exits are counted; a lost webcam or
// face is timed, in seconds without a break. A warning whose rule is off is
// still reported to the proctor.
type ProctorRules struct {
	MonitorChangeTerminate  bool `db:"monitor_change_terminate" json:"monitor_change_terminate"`
	MaxMonitorChanges       int  `db:"max_monitor_changes" json:"max_monitor_changes"`
	FullscreenExitTerminate bool `db:"fullscreen_exit_terminate" json:"fullscreen_exit_terminate"`
	MaxFullscreenExits      int  `db:"max_fullscreen_exits" json:"max_fullscreen_exits"`
	NoWebcamTerminate       bool `db:"no_webcam_terminate" json:"no_webcam_terminate"`
	NoWebcamSeconds         int  `db:"no_webcam_seconds" json:"no_webcam_seconds"`
	NoFaceTerminate         bool `db:"no_face_terminate" json:"no_face_terminate"`
	NoFaceSeconds           int  `db:"no_face_seconds" json:"no_face_seconds"`
}

// DefaultProctorRules are a new exam's: a lost webcam or face ends the
// exam after a minute; monitor changes and fullscreen exits only warn.
var DefaultProctorRules = ProctorRules{
	MaxMonitorChanges: 3, MaxFullscreenExits: 5,
	NoWebcamTerminate: true, NoWebcamSeconds: 60,
	NoFaceTerminate: true, NoFaceSeconds: 60,
}

// Exam is an exam definition.
type Exam struct {
	ID                   string  `db:"id" json:"name"`
	Title                string  `db:"title" json:"title"`
	ShortUUID            string  `db:"short_uuid" json:"short_uuid"`
	ExamMode             string  `db:"exam_mode" json:"exam_mode"`
	Image                string  `db:"image" json:"image"`
	Description          string  `db:"description" json:"description"`
	Instructions         string  `db:"instructions" json:"instructions"`
	EnableCertification  bool    `db:"enable_certification" json:"enable_certification"`
	Expiry               int     `db:"expiry" json:"expiry"`
	IsPublic             bool    `db:"is_public" json:"is_public"`
	EnablePayment        bool    `db:"enable_payment" json:"enable_payment"`
	Price                float64 `db:"price" json:"price"`
	EvaluationRequired   bool    `db:"evaluation_required" json:"evaluation_required"`
	EvaluationEndsInDays int     `db:"evaluation_ends_in_days" json:"evaluation_ends_in_days"`
	QuestionType         string  `db:"question_type" json:"question_type"`
	TotalQuestions       int     `db:"total_questions" json:"total_questions"`
	TotalMarks           int     `db:"total_marks" json:"total_marks"`
	RandomizeQuestions   bool    `db:"randomize_questions" json:"randomize_questions"`
	// QuestionSubset is how many of the exam's questions each candidate
	// gets when they are randomized (0 = all). TotalQuestions and
	// TotalMarks are then those of one candidate's paper.
	QuestionSubset      int       `db:"question_subset" json:"question_subset"`
	PassPercentage      float64   `db:"pass_percentage" json:"pass_percentage"`
	ShowResult          string    `db:"show_result" json:"show_result"`
	ShowResultAfterDate *DateTime `db:"show_result_after_date" json:"show_result_after_date"`
	// AllowAnswerReview lets candidates open their paper once their score
	// is shown; a schedule may override it (Schedule.AnswerReview).
	AllowAnswerReview     bool `db:"allow_answer_review" json:"allow_answer_review"`
	Duration              int  `db:"duration" json:"duration"`
	EnableCalculator      bool `db:"enable_calculator" json:"enable_calculator"`
	DisableCopyPaste      bool `db:"disable_copy_paste" json:"disable_copy_paste"`
	EnableVideoProctoring bool `db:"enable_video_proctoring" json:"enable_video_proctoring"`
	EnableScreenRecording bool `db:"enable_screen_recording" json:"enable_screen_recording"`
	// RequireSEB makes candidates take the exam in Safe Exam Browser.
	RequireSEB      bool `db:"require_seb" json:"require_seb"`
	MaxWarningCount int  `db:"max_warning_count" json:"max_warning_count"`
	ProctorRules
	CertificateTemplateID   *string `db:"certificate_template_id" json:"certificate_template"`
	PartnerID               *string `db:"partner_id" json:"partner"`
	PartnerManagesQuestions bool    `db:"partner_manages_questions" json:"partner_manages_questions"`
	TeamID                  *string `db:"team_id" json:"team"`
	EnableChat              bool    `db:"enable_chat" json:"enable_chat"`
	Leaderboard             string  `db:"leaderboard" json:"leaderboard"`
	LeaderboardRows         int     `db:"leaderboard_rows" json:"leaderboard_rows"`
	CreatedBy               *int64  `db:"created_by" json:"-"`
	// DemoKey names the built-in demo exam this exam was imported from.
	DemoKey   *string   `db:"demo_key" json:"-"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`

	Archive

	SelectQuestions []CategorySetting `db:"-" json:"select_questions"`
	// AddedQuestions is how many questions the exam holds, of which each
	// candidate gets TotalQuestions.
	AddedQuestions int `db:"-" json:"added_questions"`
	// Access is what the caller may do with the exam: manage it, or only
	// view its results. Set when it is loaded for a caller.
	Access string `db:"-" json:"access,omitempty"`
}

// Show-result policies.
const (
	ShowAfterSchedule   = "After Schedule Completion"
	ShowAfterSubmission = "After Exam Submission"
	ShowAfterDate       = "After Specific Date"
	ShowNever           = "Do Not Show Score"
)

// CategorySetting says how many questions of a given mark an exam draws
// from a category.
type CategorySetting struct {
	QuestionCategory string `db:"category_id" json:"question_category"`
	NoOfQuestions    int    `db:"no_of_questions" json:"no_of_questions"`
	MarkPerQuestion  int    `db:"mark_per_question" json:"mark_per_question"`
}

// ExamQuestion is a question picked for an exam.
type ExamQuestion struct {
	QuestionID string `db:"question_id" json:"exam_question"`
	Question   string `db:"question" json:"question"`
	Mark       int    `db:"mark" json:"mark"`
	Type       string `db:"type" json:"question_type"`
	CategoryID string `db:"category_id" json:"category"`
	Idx        int    `db:"idx" json:"idx"`
}
