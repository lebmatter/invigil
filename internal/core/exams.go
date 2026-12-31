package core

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// ExamInput is the studio's exam payload. Every field is optional: on
// update, an absent field keeps its stored value.
type ExamInput struct {
	Title                 *string    `json:"title"`
	ExamMode              *string    `json:"exam_mode"`
	Image                 *string    `json:"image"`
	Description           *string    `json:"description"`
	Instructions          *string    `json:"instructions"`
	EnableCertification   *FlexBool  `json:"enable_certification"`
	Expiry                *FlexInt   `json:"expiry"`
	IsPublic              *FlexBool  `json:"is_public"`
	EnablePayment         *FlexBool  `json:"enable_payment"`
	Price                 *FlexFloat `json:"price"`
	EvaluationEndsInDays  *FlexInt   `json:"evaluation_ends_in_days"`
	QuestionType          *string    `json:"question_type"`
	RandomizeQuestions    *FlexBool  `json:"randomize_questions"`
	QuestionSubset        *FlexInt   `json:"question_subset"`
	PassPercentage        *FlexFloat `json:"pass_percentage"`
	ShowResult            *string    `json:"show_result"`
	ShowResultAfterDate   *string    `json:"show_result_after_date"`
	AllowAnswerReview     *FlexBool  `json:"allow_answer_review"`
	Duration              *FlexInt   `json:"duration"`
	EnableCalculator      *FlexBool  `json:"enable_calculator"`
	DisableCopyPaste      *FlexBool  `json:"disable_copy_paste"`
	EnableVideoProctoring *FlexBool  `json:"enable_video_proctoring"`
	EnableScreenRecording *FlexBool  `json:"enable_screen_recording"`
	RequireSEB            *FlexBool  `json:"require_seb"`
	MaxWarningCount       *FlexInt   `json:"max_warning_count"`
	// The auto-termination rules (models.ProctorRules).
	MonitorChangeTerminate  *FlexBool `json:"monitor_change_terminate"`
	MaxMonitorChanges       *FlexInt  `json:"max_monitor_changes"`
	FullscreenExitTerminate *FlexBool `json:"fullscreen_exit_terminate"`
	MaxFullscreenExits      *FlexInt  `json:"max_fullscreen_exits"`
	NoWebcamTerminate       *FlexBool `json:"no_webcam_terminate"`
	NoWebcamSeconds         *FlexInt  `json:"no_webcam_seconds"`
	NoFaceTerminate         *FlexBool `json:"no_face_terminate"`
	NoFaceSeconds           *FlexInt  `json:"no_face_seconds"`
	CertificateTemplate     *string   `json:"certificate_template"`
	Partner                 *string   `json:"partner"`
	// Team is the exam team that owns the exam ("" = none).
	Team                    *string                 `json:"team"`
	PartnerManagesQuestions *FlexBool               `json:"partner_manages_questions"`
	EnableChat              *FlexBool               `json:"enable_chat"`
	Leaderboard             *string                 `json:"leaderboard"`
	LeaderboardRows         *FlexInt                `json:"leaderboard_rows"`
	SelectQuestions         *[]CategorySettingInput `json:"select_questions"`

	// copied marks an exam copied from another: its subset falls back to
	// all the questions where it does not fit the copy.
	copied bool
}

// CategorySettingInput is one row of the exam's question selection table.
type CategorySettingInput struct {
	QuestionCategory string  `json:"question_category"`
	NoOfQuestions    FlexInt `json:"no_of_questions"`
	MarkPerQuestion  FlexInt `json:"mark_per_question"`
}

func setStr(dst *string, src *string) {
	if src != nil {
		*dst = strings.TrimSpace(*src)
	}
}
func setBool(dst *bool, src *FlexBool) {
	if src != nil {
		*dst = bool(*src)
	}
}
func setInt(dst *int, src *FlexInt) {
	if src != nil {
		*dst = int(*src)
	}
}

// optStr maps "" to NULL for nullable foreign keys.
func optStr(s *string) *string {
	if s == nil {
		return nil
	}
	v := strings.TrimSpace(*s)
	if v == "" {
		return nil
	}
	return &v
}

// ParseTimeIn reads the datetime formats the frontend sends: RFC 3339, or
// "2006-01-02 15:04[:05]" / "2006-01-02T15:04[:05]" in loc.
func ParseTimeIn(s string, loc *time.Location) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, nil
		}
	}
	return time.Time{}, Invalid("Invalid date and time: %s", s)
}

func (in *ExamInput) apply(e *models.Exam, loc *time.Location) error {
	setStr(&e.Title, in.Title)
	setStr(&e.ExamMode, in.ExamMode)
	setStr(&e.Image, in.Image)
	if in.Description != nil {
		e.Description = SanitizeHTML(*in.Description)
	}
	if in.Instructions != nil {
		e.Instructions = SanitizeHTML(*in.Instructions)
	}
	setBool(&e.EnableCertification, in.EnableCertification)
	setInt(&e.Expiry, in.Expiry)
	setBool(&e.IsPublic, in.IsPublic)
	setBool(&e.EnablePayment, in.EnablePayment)
	if in.Price != nil {
		e.Price = float64(*in.Price)
	}
	setInt(&e.EvaluationEndsInDays, in.EvaluationEndsInDays)
	setStr(&e.QuestionType, in.QuestionType)
	setBool(&e.RandomizeQuestions, in.RandomizeQuestions)
	setInt(&e.QuestionSubset, in.QuestionSubset)
	if in.PassPercentage != nil {
		e.PassPercentage = float64(*in.PassPercentage)
	}
	setStr(&e.ShowResult, in.ShowResult)
	if in.ShowResultAfterDate != nil {
		if strings.TrimSpace(*in.ShowResultAfterDate) == "" {
			e.ShowResultAfterDate = nil
		} else {
			t, err := ParseTimeIn(*in.ShowResultAfterDate, loc)
			if err != nil {
				return err
			}
			d := models.NewDateTime(t)
			e.ShowResultAfterDate = &d
		}
	}
	setBool(&e.AllowAnswerReview, in.AllowAnswerReview)
	setInt(&e.Duration, in.Duration)
	setBool(&e.EnableCalculator, in.EnableCalculator)
	setBool(&e.DisableCopyPaste, in.DisableCopyPaste)
	setBool(&e.EnableVideoProctoring, in.EnableVideoProctoring)
	setBool(&e.EnableScreenRecording, in.EnableScreenRecording)
	setBool(&e.RequireSEB, in.RequireSEB)
	setInt(&e.MaxWarningCount, in.MaxWarningCount)
	setBool(&e.MonitorChangeTerminate, in.MonitorChangeTerminate)
	setInt(&e.MaxMonitorChanges, in.MaxMonitorChanges)
	setBool(&e.FullscreenExitTerminate, in.FullscreenExitTerminate)
	setInt(&e.MaxFullscreenExits, in.MaxFullscreenExits)
	setBool(&e.NoWebcamTerminate, in.NoWebcamTerminate)
	setInt(&e.NoWebcamSeconds, in.NoWebcamSeconds)
	setBool(&e.NoFaceTerminate, in.NoFaceTerminate)
	setInt(&e.NoFaceSeconds, in.NoFaceSeconds)
	if in.CertificateTemplate != nil {
		e.CertificateTemplateID = optStr(in.CertificateTemplate)
	}
	if in.Partner != nil {
		e.PartnerID = optStr(in.Partner)
	}
	setBool(&e.PartnerManagesQuestions, in.PartnerManagesQuestions)
	setBool(&e.EnableChat, in.EnableChat)
	setStr(&e.Leaderboard, in.Leaderboard)
	setInt(&e.LeaderboardRows, in.LeaderboardRows)
	return nil
}

func oneOf(v string, allowed ...string) bool {
	for _, a := range allowed {
		if v == a {
			return true
		}
	}
	return false
}

// validateExam ports Exam.validate and applies the mode rules.
func validateExam(e *models.Exam) error {
	if e.Title == "" {
		return Invalid("Exam title is required")
	}
	if len(e.Title) > 140 {
		return Invalid("Exam title is too long")
	}
	if !ValidImageRef(e.Image) {
		return Invalid("The exam image must be an uploaded file")
	}
	if !oneOf(e.ExamMode, "Exam", "Training") {
		return Invalid("Exam mode must be Exam or Training")
	}
	if !oneOf(e.QuestionType, models.TypeChoices, models.TypeUserInput, models.TypeMixed) {
		return Invalid("Question type must be Choices, User Input or Mixed")
	}
	if e.Duration <= 0 {
		return Invalid("Duration should be greater than 0")
	}
	if e.Duration > 24*60 {
		return Invalid("Duration cannot be more than 24 hours")
	}
	if e.QuestionSubset < 0 {
		return Invalid("The number of questions each candidate gets cannot be negative")
	}
	if e.PassPercentage < 0 || e.PassPercentage > 100 {
		return Invalid("Pass percentage should be between 0 and 100")
	}
	if !oneOf(e.ShowResult, models.ShowAfterSchedule, models.ShowAfterSubmission, models.ShowAfterDate, models.ShowNever) {
		return Invalid("Unknown show-result setting: %s", e.ShowResult)
	}
	// Answers are reviewed with the score: never where it is not shown.
	if e.ShowResult == models.ShowNever {
		e.AllowAnswerReview = false
	}
	if e.ShowResult == models.ShowAfterDate && e.ShowResultAfterDate == nil {
		return Invalid("Set the date after which results are shown")
	}
	if !oneOf(e.Leaderboard, "No Leaderboard", "Exam Level", "Schedule Level") {
		return Invalid("Unknown leaderboard setting: %s", e.Leaderboard)
	}
	if e.Price < 0 {
		return Invalid("Price cannot be negative")
	}
	if e.EnablePayment && e.Price <= 0 {
		return Invalid("Set a price for a paid exam")
	}
	if e.Expiry < 0 || e.MaxWarningCount < 0 || e.EvaluationEndsInDays < 0 || e.LeaderboardRows < 0 {
		return Invalid("Numeric settings cannot be negative")
	}
	if err := validateProctorRules(e.ProctorRules); err != nil {
		return err
	}
	// Training runs without proctoring tools.
	if e.ExamMode == "Training" {
		e.EnableVideoProctoring, e.EnableScreenRecording = false, false
		e.EnableCalculator, e.EnableChat = false, false
		e.RequireSEB = false
	} else {
		// Paste into a written answer is refused on every real exam; only
		// Training may allow it.
		e.DisableCopyPaste = true
	}
	// Safe Exam Browser blocks screen capture, and its kiosk mode already
	// keeps other windows away.
	if e.RequireSEB {
		e.EnableScreenRecording = false
	}
	e.EvaluationRequired = e.QuestionType != models.TypeChoices
	return nil
}

// validateProctorRules checks the auto-termination thresholds. They are
// checked even when their rule is off, so turning one on later never
// meets a value that was never valid.
func validateProctorRules(r models.ProctorRules) error {
	for _, c := range []struct {
		v, min, max int
		what        string
	}{
		{r.MaxMonitorChanges, 1, 100, "Monitor changes before the exam ends"},
		{r.MaxFullscreenExits, 1, 100, "Fullscreen exits before the exam ends"},
		{r.NoWebcamSeconds, 10, 600, "Seconds without the webcam before the exam ends"},
		{r.NoFaceSeconds, 10, 600, "Seconds without a face before the exam ends"},
	} {
		if c.v < c.min || c.v > c.max {
			return Invalid("%s must be between %d and %d", c.what, c.min, c.max)
		}
	}
	return nil
}

func validateSettings(rows []models.CategorySetting) error {
	seen := map[string]bool{}
	for i, r := range rows {
		if r.NoOfQuestions <= 0 {
			return Invalid("Row %d: number of questions should be greater than 0", i+1)
		}
		if r.MarkPerQuestion <= 0 {
			return Invalid("Row %d: mark per question should be greater than 0", i+1)
		}
		key := fmt.Sprintf("%s\x00%d", r.QuestionCategory, r.MarkPerQuestion)
		if seen[key] {
			return Invalid("Row %d: category %s with mark %d is listed twice", i+1, r.QuestionCategory, r.MarkPerQuestion)
		}
		seen[key] = true
	}
	return nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

// Slug turns a title into a URL-safe identifier.
func Slug(s string) string {
	s = strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if len(s) > 100 {
		s = strings.Trim(s[:100], "-")
	}
	if s == "" {
		s = "item"
	}
	return s
}

// uniqueExamID returns the title's slug, suffixed -2, -3, ... if taken.
func (c *Core) uniqueExamID(tx *sqlx.Tx, title string) (string, error) {
	base := Slug(title)
	id := base
	for i := 2; ; i++ {
		var exists bool
		if err := tx.Stmtx(c.q.ExamIDExists).Get(&exists, id); err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

// sample returns n ids chosen uniformly at random without replacement.
func sample(ids []string, n int) []string {
	ids = append([]string{}, ids...)
	for i := len(ids) - 1; i > 0; i-- {
		j, err := rand.Int(rand.Reader, big.NewInt(int64(i+1)))
		if err != nil {
			panic("core: reading random bytes: " + err.Error())
		}
		ids[i], ids[j.Int64()] = ids[j.Int64()], ids[i]
	}
	return ids[:n]
}

func settingsEqual(a, b []models.CategorySetting) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// SaveExam creates (id == "") or updates an exam. Only staff may do this.
//
// The exam's question set is drawn at random from its category table. It is
// redrawn only when that table or the question type changes, or when the
// exam has no questions yet, so editing other settings never reshuffles an
// exam that candidates may already be scheduled for.
func (c *Core) SaveExam(sc Scope, id string, in ExamInput) (*models.Exam, error) {
	t := c.track("exam", "save_exam", id)
	e, isNew, settings, oldSettings, oldType, err := c.prepareExam(sc, id, in)
	if err != nil {
		return nil, err
	}
	if isNew {
		t.ch.action = "create_exam"
	}
	// Questions are drawn only from categories the caller may read. Rows
	// the exam already had are left alone.
	had := map[string]bool{}
	for _, r := range oldSettings {
		had[r.QuestionCategory] = true
	}
	for _, r := range settings {
		if had[r.QuestionCategory] {
			continue
		}
		if _, err := c.ViewCategory(sc, r.QuestionCategory); err != nil {
			if ErrCode(err) == http.StatusNotFound {
				return nil, Invalid("Category %s does not exist", r.QuestionCategory)
			}
			return nil, err
		}
	}
	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	// A subset asked for must fit the exam; a copy's falls back to all.
	strict := in.QuestionSubset != nil && !in.copied
	if err := c.writeExam(tx, e, isNew, settings, oldSettings, oldType, strict); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	t.setID(e.ID)
	t.done(nil)
	return c.getExam(e.ID)
}

// prepareExam loads (or starts) the exam, overlays the input and validates
// the result, without writing anything.
func (c *Core) prepareExam(sc Scope, id string, in ExamInput) (e *models.Exam, isNew bool, settings, oldSettings []models.CategorySetting, oldType string, err error) {
	fail := func(err error) (*models.Exam, bool, []models.CategorySetting, []models.CategorySetting, string, error) {
		return nil, false, nil, nil, "", err
	}
	if err := sc.requireStaff(); err != nil {
		return fail(err)
	}

	isNew = id == ""
	if isNew {
		e = &models.Exam{
			ExamMode: "Exam", QuestionType: models.TypeChoices, PassPercentage: 50,
			ShowResult: models.ShowAfterSchedule, Leaderboard: "No Leaderboard", LeaderboardRows: 10,
			EnableCalculator: true, DisableCopyPaste: true, MaxWarningCount: 3, EvaluationEndsInDays: 3,
			ProctorRules: models.DefaultProctorRules, SelectQuestions: []models.CategorySetting{},
		}
		if sc.UserID != 0 {
			e.CreatedBy = &sc.UserID
		}
	} else if e, err = c.GetExam(sc, id); err != nil {
		return fail(err)
	}
	oldType, oldSettings = e.QuestionType, e.SelectQuestions
	if e.TeamID, err = sc.team(in.Team, e.TeamID, isNew); err != nil {
		return fail(err)
	}

	if err := in.apply(e, c.Location()); err != nil {
		return fail(err)
	}
	if err := validateExam(e); err != nil {
		return fail(err)
	}

	settings = oldSettings
	if in.SelectQuestions != nil {
		settings = []models.CategorySetting{}
		for _, r := range *in.SelectQuestions {
			if strings.TrimSpace(r.QuestionCategory) == "" {
				continue
			}
			settings = append(settings, models.CategorySetting{
				QuestionCategory: strings.TrimSpace(r.QuestionCategory),
				NoOfQuestions:    int(r.NoOfQuestions), MarkPerQuestion: int(r.MarkPerQuestion),
			})
		}
	}
	if err := validateSettings(settings); err != nil {
		return fail(err)
	}
	return e, isNew, settings, oldSettings, oldType, nil
}

// writeExam stores a validated exam inside tx, drawing its questions when
// it is new or its selection changed.
func (c *Core) writeExam(tx *sqlx.Tx, e *models.Exam, isNew bool, settings, oldSettings []models.CategorySetting, oldType string, strict bool) error {
	var err error
	if isNew {
		if e.ID, err = c.uniqueExamID(tx, e.Title); err != nil {
			return err
		}
		e.ShortUUID = NewShortUUID()
		if _, err := tx.NamedStmt(c.q.InsertExam).Exec(e); err != nil {
			return examWriteErr(err)
		}
	}

	var existing []models.ExamQuestion
	if !isNew {
		if err := tx.Stmtx(c.q.GetExamQuestions).Select(&existing, e.ID); err != nil {
			return err
		}
	}
	repick := isNew || len(existing) == 0 || e.QuestionType != oldType || !settingsEqual(settings, oldSettings)
	if repick {
		if _, err := tx.Stmtx(c.q.DeleteExamCategorySettings).Exec(e.ID); err != nil {
			return err
		}
		for i, r := range settings {
			if _, err := tx.Stmtx(c.q.InsertExamCategorySetting).Exec(e.ID, i, r.QuestionCategory, r.NoOfQuestions, r.MarkPerQuestion); err != nil {
				if isForeignKeyViolation(err) {
					return Invalid("Category %s does not exist", r.QuestionCategory)
				}
				return err
			}
		}
		if _, _, err = c.repickQuestions(tx, e, settings); err != nil {
			return err
		}
		existing = nil
		if err := tx.Stmtx(c.q.GetExamQuestions).Select(&existing, e.ID); err != nil {
			return err
		}
	}
	if err := paperTotals(e, existing, strict); err != nil {
		return err
	}

	if _, err := tx.NamedStmt(c.q.UpdateExam).Exec(e); err != nil {
		return examWriteErr(err)
	}
	return nil
}

func examWriteErr(err error) error {
	if isForeignKeyViolation(err) {
		return Invalid("The selected partner, team or certificate template does not exist")
	}
	if isCheckViolation(err) {
		return Invalid("One of the exam settings has an invalid value")
	}
	return err
}

// repickQuestions draws the exam's questions from its category table and
// returns the totals. It fails when a category does not hold enough
// questions of the requested mark and type.
func (c *Core) repickQuestions(tx *sqlx.Tx, e *models.Exam, settings []models.CategorySetting) (count, marks int, err error) {
	if _, err := tx.Stmtx(c.q.DeleteExamQuestions).Exec(e.ID); err != nil {
		return 0, 0, err
	}
	qtype := e.QuestionType
	if qtype == models.TypeMixed {
		qtype = ""
	}
	picked := []string{}
	for _, r := range settings {
		var pool []string
		if err := tx.Stmtx(c.q.PickQuestionIDs).Select(&pool, r.QuestionCategory, r.MarkPerQuestion, qtype, pq.Array(picked)); err != nil {
			return 0, 0, err
		}
		if len(pool) < r.NoOfQuestions {
			return 0, 0, Invalid("Category %s has only %d question(s) with mark %d and type %s; %d needed",
				r.QuestionCategory, len(pool), r.MarkPerQuestion, e.QuestionType, r.NoOfQuestions)
		}
		for _, qid := range sample(pool, r.NoOfQuestions) {
			if _, err := tx.Stmtx(c.q.InsertExamQuestion).Exec(e.ID, qid, len(picked)); err != nil {
				return 0, 0, err
			}
			picked = append(picked, qid)
			marks += r.MarkPerQuestion
		}
	}
	return len(picked), marks, nil
}

func (c *Core) getExam(id string) (*models.Exam, error) {
	var e models.Exam
	if err := c.q.GetExam.Get(&e, id); err != nil {
		return nil, notFoundOr(err, "Exam")
	}
	e.SelectQuestions = []models.CategorySetting{}
	if err := c.q.GetExamCategorySettings.Select(&e.SelectQuestions, id); err != nil {
		return nil, err
	}
	if err := c.q.CountExamQuestions.Get(&e.AddedQuestions, id); err != nil {
		return nil, err
	}
	return &e, nil
}

// GetExam returns an exam the caller may open and change.
func (c *Core) GetExam(sc Scope, id string) (*models.Exam, error) {
	e, err := c.getExam(id)
	if err != nil {
		return nil, err
	}
	if !sc.owns(e.PartnerID, e.TeamID) {
		return nil, Forbidden("You do not have permission to access this exam")
	}
	e.Access = models.AccessManage
	return e, nil
}

// ViewExam returns an exam whose results the caller may read: one they
// own, or one whose team shares its results with them.
func (c *Core) ViewExam(sc Scope, id string) (*models.Exam, error) {
	e, err := c.getExam(id)
	if err != nil {
		return nil, err
	}
	if !sc.sees(kindResults, e.PartnerID, e.TeamID) {
		return nil, Forbidden("You do not have permission to access this exam")
	}
	e.Access = sc.access(e.PartnerID, e.TeamID)
	return e, nil
}

// QueryExams lists the caller's exams and those whose results are shared
// with them (Access says which), most recently scheduled or edited first.
func (c *Core) QueryExams(sc Scope, search string, limit int, af ArchiveFilter) ([]models.Exam, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	out := []models.Exam{}
	narrow, teams := sc.teamFilter(kindResults)
	if err := c.q.QueryExams.Select(&out, sc.filter(), strings.TrimSpace(search), limit, narrow, teams, af); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Access = sc.access(out[i].PartnerID, out[i].TeamID)
	}
	return out, nil
}

// ExamRow is one line of the admin page's exam list.
type ExamRow struct {
	ID             string    `db:"id" json:"name"`
	Title          string    `db:"title" json:"title"`
	ExamMode       string    `db:"exam_mode" json:"exam_mode"`
	QuestionType   string    `db:"question_type" json:"question_type"`
	TotalQuestions int       `db:"total_questions" json:"total_questions"`
	TotalMarks     int       `db:"total_marks" json:"total_marks"`
	Duration       int       `db:"duration" json:"duration"`
	PassPercentage float64   `db:"pass_percentage" json:"pass_percentage"`
	IsPublic       bool      `db:"is_public" json:"is_public"`
	RequireSEB     bool      `db:"require_seb" json:"require_seb"`
	TeamID         *string   `db:"team_id" json:"team"`
	PartnerID      *string   `db:"partner_id" json:"partner"`
	UpdatedAt      time.Time `db:"updated_at" json:"updated_at"`
	ScheduleCount  int       `db:"schedule_count" json:"schedule_count"`
	Total          int       `db:"total" json:"-"`
	models.Archive
}

// ExamFilter narrows and orders the admin page's exam list. Team and
// Partner take a name, or "-" for exams that have none. Visibility is
// "public" or "private".
type ExamFilter struct {
	Search       string
	QuestionType string
	Team         string
	Partner      string
	Visibility   string
	// Browser is "seb" (exams that require Safe Exam Browser) or "any".
	Browser string
	// CertificateTemplate is the template the exams' certificates are
	// drawn from.
	CertificateTemplate string
	Archived            ArchiveFilter
	Sort                Sort
	Offset              int
	Limit               int
}

// ListExams is the admin page's exam list: every exam of the site, a page
// at a time, most recently edited first. It is for admins only.
func (c *Core) ListExams(sc Scope, f ExamFilter) ([]ExamRow, int, error) {
	if !sc.All {
		return nil, 0, Forbidden("")
	}
	if !oneOf(f.QuestionType, "", models.TypeChoices, models.TypeUserInput, models.TypeMixed) {
		return nil, 0, Invalid("Unknown question type: %s", f.QuestionType)
	}
	if !oneOf(f.Visibility, "", "public", "private") {
		return nil, 0, Invalid("Unknown visibility: %s", f.Visibility)
	}
	if !oneOf(f.Browser, "", "seb", "any") {
		return nil, 0, Invalid("Unknown browser: %s", f.Browser)
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	by, dir := f.Sort.args("title", "type", "team", "partner", "questions", "marks", "duration", "schedules", "public", "updated")
	out := []ExamRow{}
	err := c.q.QueryAdminExams.Select(&out, strings.TrimSpace(f.Search), f.QuestionType, strings.TrimSpace(f.Team),
		strings.TrimSpace(f.Partner), f.Visibility, max(f.Offset, 0), f.Limit, by, dir, f.Browser, strings.TrimSpace(f.CertificateTemplate), f.Archived)
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// ExamQuestions lists the questions picked for an exam.
func (c *Core) ExamQuestions(sc Scope, id string) ([]models.ExamQuestion, error) {
	if _, err := c.GetExam(sc, id); err != nil {
		return nil, err
	}
	out := []models.ExamQuestion{}
	err := c.q.GetExamQuestions.Select(&out, id)
	return out, err
}

// DuplicateExam copies an exam as "<title> (Copy)" and draws a fresh
// question set from the same category table.
func (c *Core) DuplicateExam(sc Scope, id string) (*models.Exam, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	src, err := c.GetExam(sc, id)
	if err != nil {
		return nil, err
	}
	in := examToInput(src)
	title := src.Title + " (Copy)"
	in.Title = &title
	e, err := c.quiet().SaveExam(sc, "", in)
	if err != nil {
		return nil, err
	}
	c.created("exam", "duplicate_exam", e.ID, map[string]any{"from": src.ID})
	return e, nil
}

// DeleteExam removes an exam with its schedules, submissions and their
// recordings (see Delete).
func (c *Core) DeleteExam(sc Scope, id string) error {
	return c.Delete(context.Background(), sc, KindExam, id)
}

// CategoryBreakdown counts the available questions per category, type and
// mark, so the exam editor can show what can be picked.
type CategoryBreakdown struct {
	Category string `db:"category_id" json:"category"`
	Type     string `db:"type" json:"type"`
	Mark     int    `db:"mark" json:"mark"`
	Count    int    `db:"count" json:"count"`
}

// CertificateTemplateIDs lists the certificate templates an exam can use.
func (c *Core) CertificateTemplateIDs() ([]string, error) {
	out := []string{}
	err := c.q.QueryCertificateTemplateIDs.Select(&out)
	return out, err
}

// QuestionBreakdown returns the breakdown for the caller's categories.
func (c *Core) QuestionBreakdown(sc Scope) ([]CategoryBreakdown, error) {
	out := []CategoryBreakdown{}
	narrow, teams := sc.teamFilter(kindQuestions)
	err := c.q.QueryCategoryBreakdown.Select(&out, sc.filter(), narrow, teams)
	return out, err
}
