package core

import (
	"crypto/rand"
	"fmt"
	"math/big"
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
	Title                   *string                 `json:"title"`
	ExamMode                *string                 `json:"exam_mode"`
	Image                   *string                 `json:"image"`
	Description             *string                 `json:"description"`
	Instructions            *string                 `json:"instructions"`
	EnableCertification     *FlexBool               `json:"enable_certification"`
	Expiry                  *FlexInt                `json:"expiry"`
	IsPublic                *FlexBool               `json:"is_public"`
	EnablePayment           *FlexBool               `json:"enable_payment"`
	Price                   *FlexFloat              `json:"price"`
	EvaluationEndsInDays    *FlexInt                `json:"evaluation_ends_in_days"`
	QuestionType            *string                 `json:"question_type"`
	RandomizeQuestions      *FlexBool               `json:"randomize_questions"`
	PassPercentage          *FlexFloat              `json:"pass_percentage"`
	ShowResult              *string                 `json:"show_result"`
	ShowResultAfterDate     *string                 `json:"show_result_after_date"`
	Duration                *FlexInt                `json:"duration"`
	EnableCalculator        *FlexBool               `json:"enable_calculator"`
	DisableCopyPaste        *FlexBool               `json:"disable_copy_paste"`
	EnableVideoProctoring   *FlexBool               `json:"enable_video_proctoring"`
	EnableScreenRecording   *FlexBool               `json:"enable_screen_recording"`
	MaxWarningCount         *FlexInt                `json:"max_warning_count"`
	CertificateTemplate     *string                 `json:"certificate_template"`
	Partner                 *string                 `json:"partner"`
	PartnerManagesQuestions *FlexBool               `json:"partner_manages_questions"`
	EnableChat              *FlexBool               `json:"enable_chat"`
	Leaderboard             *string                 `json:"leaderboard"`
	LeaderboardRows         *FlexInt                `json:"leaderboard_rows"`
	SelectQuestions         *[]CategorySettingInput `json:"select_questions"`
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

// ParseTime reads the datetime formats the frontend sends: RFC 3339, or
// "2006-01-02 15:04[:05]" / "2006-01-02T15:04[:05]" in the server's zone.
func ParseTime(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02T15:04"} {
		if t, err := time.ParseInLocation(layout, s, time.Local); err == nil {
			return t, nil
		}
	}
	return time.Time{}, Invalid("Invalid date and time: %s", s)
}

func (in *ExamInput) apply(e *models.Exam) error {
	setStr(&e.Title, in.Title)
	setStr(&e.ExamMode, in.ExamMode)
	setStr(&e.Image, in.Image)
	if in.Description != nil {
		e.Description = SanitizeHTML(*in.Description)
	}
	if in.Instructions != nil {
		e.Instructions = strings.TrimSpace(*in.Instructions)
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
	if in.PassPercentage != nil {
		e.PassPercentage = float64(*in.PassPercentage)
	}
	setStr(&e.ShowResult, in.ShowResult)
	if in.ShowResultAfterDate != nil {
		if strings.TrimSpace(*in.ShowResultAfterDate) == "" {
			e.ShowResultAfterDate = nil
		} else {
			t, err := ParseTime(*in.ShowResultAfterDate)
			if err != nil {
				return err
			}
			e.ShowResultAfterDate = &t
		}
	}
	setInt(&e.Duration, in.Duration)
	setBool(&e.EnableCalculator, in.EnableCalculator)
	setBool(&e.DisableCopyPaste, in.DisableCopyPaste)
	setBool(&e.EnableVideoProctoring, in.EnableVideoProctoring)
	setBool(&e.EnableScreenRecording, in.EnableScreenRecording)
	setInt(&e.MaxWarningCount, in.MaxWarningCount)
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
	if e.PassPercentage < 0 || e.PassPercentage > 100 {
		return Invalid("Pass percentage should be between 0 and 100")
	}
	if !oneOf(e.ShowResult, models.ShowAfterSchedule, models.ShowAfterSubmission, models.ShowAfterDate, models.ShowNever) {
		return Invalid("Unknown show-result setting: %s", e.ShowResult)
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
	// Training runs without proctoring tools.
	if e.ExamMode == "Training" {
		e.EnableVideoProctoring, e.EnableScreenRecording = false, false
		e.EnableCalculator, e.EnableChat = false, false
	}
	e.EvaluationRequired = e.QuestionType != models.TypeChoices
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
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}

	var e *models.Exam
	isNew := id == ""
	if isNew {
		e = &models.Exam{
			ExamMode: "Exam", QuestionType: models.TypeChoices, PassPercentage: 50,
			ShowResult: models.ShowAfterSchedule, Leaderboard: "No Leaderboard", LeaderboardRows: 10,
			EnableCalculator: true, DisableCopyPaste: true, MaxWarningCount: 3, EvaluationEndsInDays: 3,
			SelectQuestions: []models.CategorySetting{},
		}
		if sc.UserID != 0 {
			e.CreatedBy = &sc.UserID
		}
	} else {
		var err error
		if e, err = c.GetExam(sc, id); err != nil {
			return nil, err
		}
	}
	oldType, oldSettings := e.QuestionType, e.SelectQuestions

	if err := in.apply(e); err != nil {
		return nil, err
	}
	if err := validateExam(e); err != nil {
		return nil, err
	}

	settings := oldSettings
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
		return nil, err
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	if isNew {
		if e.ID, err = c.uniqueExamID(tx, e.Title); err != nil {
			return nil, err
		}
		e.ShortUUID = NewShortUUID()
		if _, err := tx.NamedStmt(c.q.InsertExam).Exec(e); err != nil {
			return nil, examWriteErr(err)
		}
	}

	var existing []models.ExamQuestion
	if !isNew {
		if err := tx.Stmtx(c.q.GetExamQuestions).Select(&existing, e.ID); err != nil {
			return nil, err
		}
	}
	repick := isNew || len(existing) == 0 || e.QuestionType != oldType || !settingsEqual(settings, oldSettings)
	if repick {
		if _, err := tx.Stmtx(c.q.DeleteExamCategorySettings).Exec(e.ID); err != nil {
			return nil, err
		}
		for i, r := range settings {
			if _, err := tx.Stmtx(c.q.InsertExamCategorySetting).Exec(e.ID, i, r.QuestionCategory, r.NoOfQuestions, r.MarkPerQuestion); err != nil {
				if isForeignKeyViolation(err) {
					return nil, Invalid("Category %s does not exist", r.QuestionCategory)
				}
				return nil, err
			}
		}
		if e.TotalQuestions, e.TotalMarks, err = c.repickQuestions(tx, e, settings); err != nil {
			return nil, err
		}
	}

	if _, err := tx.NamedStmt(c.q.UpdateExam).Exec(e); err != nil {
		return nil, examWriteErr(err)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return c.getExam(e.ID)
}

func examWriteErr(err error) error {
	if isForeignKeyViolation(err) {
		return Invalid("The selected partner or certificate template does not exist")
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
	return &e, nil
}

// GetExam returns an exam the caller may access.
func (c *Core) GetExam(sc Scope, id string) (*models.Exam, error) {
	e, err := c.getExam(id)
	if err != nil {
		return nil, err
	}
	if !sc.owns(e.PartnerID) {
		return nil, Forbidden("You do not have permission to access this exam")
	}
	return e, nil
}

// QueryExams lists the caller's exams, most recently scheduled or edited first.
func (c *Core) QueryExams(sc Scope, search string, limit int) ([]models.Exam, error) {
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	out := []models.Exam{}
	err := c.q.QueryExams.Select(&out, sc.filter(), strings.TrimSpace(search), limit)
	return out, err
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
	title := src.Title + " (Copy)"
	rows := make([]CategorySettingInput, len(src.SelectQuestions))
	for i, r := range src.SelectQuestions {
		rows[i] = CategorySettingInput{r.QuestionCategory, FlexInt(r.NoOfQuestions), FlexInt(r.MarkPerQuestion)}
	}
	b := func(v bool) *FlexBool { f := FlexBool(v); return &f }
	n := func(v int) *FlexInt { f := FlexInt(v); return &f }
	f := func(v float64) *FlexFloat { x := FlexFloat(v); return &x }
	in := ExamInput{
		Title: &title, ExamMode: &src.ExamMode, Image: &src.Image, Description: &src.Description,
		Instructions: &src.Instructions, EnableCertification: b(src.EnableCertification), Expiry: n(src.Expiry),
		IsPublic: b(src.IsPublic), EnablePayment: b(src.EnablePayment), Price: f(src.Price),
		EvaluationEndsInDays: n(src.EvaluationEndsInDays), QuestionType: &src.QuestionType,
		RandomizeQuestions: b(src.RandomizeQuestions), PassPercentage: f(src.PassPercentage),
		ShowResult: &src.ShowResult, Duration: n(src.Duration), EnableCalculator: b(src.EnableCalculator),
		DisableCopyPaste: b(src.DisableCopyPaste), EnableVideoProctoring: b(src.EnableVideoProctoring),
		EnableScreenRecording: b(src.EnableScreenRecording), MaxWarningCount: n(src.MaxWarningCount),
		CertificateTemplate: src.CertificateTemplateID, Partner: src.PartnerID,
		PartnerManagesQuestions: b(src.PartnerManagesQuestions), EnableChat: b(src.EnableChat),
		Leaderboard: &src.Leaderboard, LeaderboardRows: n(src.LeaderboardRows), SelectQuestions: &rows,
	}
	if src.ShowResultAfterDate != nil {
		s := src.ShowResultAfterDate.Format(time.RFC3339)
		in.ShowResultAfterDate = &s
	}
	return c.SaveExam(sc, "", in)
}

// DeleteExam removes an exam with its schedules and submissions (cascade).
func (c *Core) DeleteExam(sc Scope, id string) error {
	if err := sc.requireStaff(); err != nil {
		return err
	}
	return execOne(c.q.DeleteExam, "Exam", id)
}

// CategoryBreakdown counts the available questions per category, type and
// mark, so the exam editor can show what can be picked.
type CategoryBreakdown struct {
	Category string `db:"category_id" json:"category"`
	Type     string `db:"type" json:"type"`
	Mark     int    `db:"mark" json:"mark"`
	Count    int    `db:"count" json:"count"`
}

// QuestionBreakdown returns the breakdown for the caller's categories.
func (c *Core) QuestionBreakdown(sc Scope) ([]CategoryBreakdown, error) {
	out := []CategoryBreakdown{}
	err := c.q.QueryCategoryBreakdown.Select(&out, sc.filter())
	return out, err
}
