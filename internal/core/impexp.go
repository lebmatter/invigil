package core

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Exams move between installations (and in from exampro) as one JSON
// document holding the exam, its categories and their whole question bank,
// with images embedded as base64 data URLs.

// ExportFormatVersion is the only format version read and written.
const ExportFormatVersion = "1.0"

// Import limits.
const (
	MaxImportQuestions  = 5000
	MaxImportCategories = 1000
)

// ExamExport is the export document.
type ExamExport struct {
	FormatVersion   string                 `json:"format_version"`
	ExportedAt      string                 `json:"exported_at"`
	Exam            ExportedExam           `json:"exam"`
	Categories      []ExportedCategory     `json:"categories"`
	SelectQuestions []CategorySettingInput `json:"select_questions"`
	Questions       []ExportedQuestion     `json:"questions"`
}

// ExportedExam is the exam's settings plus its image.
type ExportedExam struct {
	ExamInput
	ImageData string `json:"image_data,omitempty"`
}

// ExportedCategory names a category.
type ExportedCategory struct {
	Name  string `json:"name"`
	Title string `json:"title"`
}

// ExportedQuestion is a question in the flat layout of the question bank.
// Booleans and numbers are read leniently (exampro writes 0/1 and strings).
type ExportedQuestion struct {
	Question string  `json:"question"`
	Category string  `json:"category"`
	Mark     FlexInt `json:"mark"`
	Type     string  `json:"type"`

	Option1 string `json:"option_1"`
	Option2 string `json:"option_2"`
	Option3 string `json:"option_3"`
	Option4 string `json:"option_4"`

	IsCorrect1 FlexBool `json:"is_correct_1"`
	IsCorrect2 FlexBool `json:"is_correct_2"`
	IsCorrect3 FlexBool `json:"is_correct_3"`
	IsCorrect4 FlexBool `json:"is_correct_4"`

	Explanation1 string `json:"explanation_1"`
	Explanation2 string `json:"explanation_2"`
	Explanation3 string `json:"explanation_3"`
	Explanation4 string `json:"explanation_4"`

	Possibility1 string `json:"possibility_1"`
	Possibility2 string `json:"possibility_2"`
	Possibility3 string `json:"possibility_3"`
	Possibility4 string `json:"possibility_4"`

	Difficulty string `json:"difficulty,omitempty"`
	HelpShow   string `json:"help_show"`
	HelpType   string `json:"help_type,omitempty"`
	HelpLink   string `json:"help_link,omitempty"`
	HelpText   string `json:"help_text"`

	HelpQuiz []HelpQuizInput `json:"help_quiz"`

	DescriptionImageData string `json:"description_image_data,omitempty"`
	Option1ImageData     string `json:"option_1_image_data,omitempty"`
	Option2ImageData     string `json:"option_2_image_data,omitempty"`
	Option3ImageData     string `json:"option_3_image_data,omitempty"`
	Option4ImageData     string `json:"option_4_image_data,omitempty"`
	HelperTextImageData  string `json:"helper_text_image_data,omitempty"`
}

// examToInput expresses an exam's settings as an input, for copying.
func examToInput(src *models.Exam) ExamInput {
	b := func(v bool) *FlexBool { f := FlexBool(v); return &f }
	n := func(v int) *FlexInt { f := FlexInt(v); return &f }
	f := func(v float64) *FlexFloat { x := FlexFloat(v); return &x }
	rows := make([]CategorySettingInput, len(src.SelectQuestions))
	for i, r := range src.SelectQuestions {
		rows[i] = CategorySettingInput{r.QuestionCategory, FlexInt(r.NoOfQuestions), FlexInt(r.MarkPerQuestion)}
	}
	in := ExamInput{
		Title: &src.Title, ExamMode: &src.ExamMode, Image: &src.Image, Description: &src.Description,
		Instructions: &src.Instructions, EnableCertification: b(src.EnableCertification), Expiry: n(src.Expiry),
		IsPublic: b(src.IsPublic), EnablePayment: b(src.EnablePayment), Price: f(src.Price),
		EvaluationEndsInDays: n(src.EvaluationEndsInDays), QuestionType: &src.QuestionType,
		RandomizeQuestions: b(src.RandomizeQuestions), QuestionSubset: n(src.QuestionSubset), PassPercentage: f(src.PassPercentage),
		ShowResult: &src.ShowResult, AllowAnswerReview: b(src.AllowAnswerReview), Duration: n(src.Duration), EnableCalculator: b(src.EnableCalculator),
		DisableCopyPaste: b(src.DisableCopyPaste), EnableVideoProctoring: b(src.EnableVideoProctoring),
		EnableScreenRecording: b(src.EnableScreenRecording), RequireSEB: b(src.RequireSEB), MaxWarningCount: n(src.MaxWarningCount),
		CertificateTemplate: src.CertificateTemplateID, Partner: src.PartnerID, Team: src.TeamID,
		PartnerManagesQuestions: b(src.PartnerManagesQuestions), EnableChat: b(src.EnableChat),
		Leaderboard: &src.Leaderboard, LeaderboardRows: n(src.LeaderboardRows), SelectQuestions: &rows,
		MonitorChangeTerminate: b(src.MonitorChangeTerminate), MaxMonitorChanges: n(src.MaxMonitorChanges),
		FullscreenExitTerminate: b(src.FullscreenExitTerminate), MaxFullscreenExits: n(src.MaxFullscreenExits),
		NoWebcamTerminate: b(src.NoWebcamTerminate), NoWebcamSeconds: n(src.NoWebcamSeconds),
		NoFaceTerminate: b(src.NoFaceTerminate), NoFaceSeconds: n(src.NoFaceSeconds),
		copied: true,
	}
	if src.ShowResultAfterDate != nil {
		s := src.ShowResultAfterDate.Format(time.RFC3339)
		in.ShowResultAfterDate = &s
	}
	return in
}

// ExportExam builds the export document of an exam (staff only).
func (c *Core) ExportExam(sc Scope, id string) (out *ExamExport, err error) {
	defer func() { c.accessed(err, "exam", "export_exam", id) }()
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	e, err := c.GetExam(sc, id)
	if err != nil {
		return nil, err
	}
	in := examToInput(e)
	out = &ExamExport{
		FormatVersion:   ExportFormatVersion,
		ExportedAt:      c.now().UTC().Format(time.RFC3339),
		SelectQuestions: *in.SelectQuestions,
		Categories:      []ExportedCategory{},
		Questions:       []ExportedQuestion{},
	}
	// Installation-specific links and commercial settings do not travel.
	in.SelectQuestions, in.Image, in.Partner, in.CertificateTemplate = nil, nil, nil, nil
	in.PartnerManagesQuestions, in.IsPublic, in.EnablePayment, in.Price = nil, nil, nil, nil
	out.Exam = ExportedExam{ExamInput: in, ImageData: c.uploadDataURL(e.Image)}

	seen := map[string]bool{}
	for _, r := range e.SelectQuestions {
		if seen[r.QuestionCategory] {
			continue
		}
		seen[r.QuestionCategory] = true
		out.Categories = append(out.Categories, ExportedCategory{Name: r.QuestionCategory, Title: r.QuestionCategory})
		qs, err := c.CategoryQuestions(sc, r.QuestionCategory)
		if err != nil {
			return nil, err
		}
		for i := range qs {
			out.Questions = append(out.Questions, c.exportQuestion(&qs[i]))
		}
	}
	return out, nil
}

func (c *Core) exportQuestion(q *models.Question) ExportedQuestion {
	out := ExportedQuestion{
		Question: q.Question, Category: q.CategoryID, Mark: FlexInt(q.Mark), Type: q.Type,
		Option1: q.Option1, Option2: q.Option2, Option3: q.Option3, Option4: q.Option4,
		IsCorrect1: FlexBool(q.IsCorrect1), IsCorrect2: FlexBool(q.IsCorrect2),
		IsCorrect3: FlexBool(q.IsCorrect3), IsCorrect4: FlexBool(q.IsCorrect4),
		Explanation1: q.Explanation1, Explanation2: q.Explanation2, Explanation3: q.Explanation3, Explanation4: q.Explanation4,
		Possibility1: q.Possibility1, Possibility2: q.Possibility2, Possibility3: q.Possibility3, Possibility4: q.Possibility4,
		Difficulty: q.Difficulty, HelpShow: q.HelpShow, HelpType: q.HelpType, HelpLink: q.HelpLink, HelpText: q.HelpText,
		HelpQuiz:             []HelpQuizInput{},
		DescriptionImageData: c.uploadDataURL(q.DescriptionImage),
		Option1ImageData:     c.uploadDataURL(q.Option1Image),
		Option2ImageData:     c.uploadDataURL(q.Option2Image),
		Option3ImageData:     c.uploadDataURL(q.Option3Image),
		Option4ImageData:     c.uploadDataURL(q.Option4Image),
		HelperTextImageData:  c.uploadDataURL(q.HelperTextImage),
	}
	for _, r := range q.HelpQuiz {
		out.HelpQuiz = append(out.HelpQuiz, HelpQuizInput{
			QuizQuestion: r.QuizQuestion, Choice1: r.Choice1, Choice2: r.Choice2, Choice3: r.Choice3,
			CorrectChoice: FlexInt(r.CorrectChoice),
		})
	}
	return out
}

// freeCategoryName returns name, or "name (Imported)", "name (Imported 2)",
// ... when a category of that name already exists. Imported questions never
// land in an existing category, so importing twice cannot duplicate the
// questions of a category that is already in use.
func (c *Core) freeCategoryName(name string, taken map[string]bool) (string, error) {
	candidate := name
	for i := 1; ; i++ {
		if !taken[candidate] {
			_, err := c.getCategory(candidate)
			if ErrCode(err) == 404 {
				taken[candidate] = true
				return candidate, nil
			}
			if err != nil {
				return "", err
			}
		}
		if i == 1 {
			candidate = name + " (Imported)"
		} else {
			candidate = fmt.Sprintf("%s (Imported %d)", name, i)
		}
	}
}

// ImportExam creates an exam, its categories and questions from an export
// document (staff only). The import is all-or-nothing.
// Every attempt by staff is recorded in the import history.
func (c *Core) ImportExam(sc Scope, doc []byte, filename string) (*models.Exam, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	e, err := c.quiet().importExam(sc, doc, "")
	if err != nil {
		c.recordImport(sc, models.ImportExam, "", filename, 0, 0, nil, 0, err)
		return nil, err
	}
	c.created("exam", "import_exam", e.ID, nil)
	// The history counts the questions the file brought.
	var n struct {
		Questions []json.RawMessage `json:"questions"`
	}
	_ = json.Unmarshal(doc, &n)
	c.recordImport(sc, models.ImportExam, e.ID, filename, len(n.Questions), len(n.Questions), nil, 0, nil)
	return e, nil
}

// importExam does the import. With demoKey the exam is one of the built-in
// demo exams: it keeps its title and is marked with the key, which the
// database holds unique, so the same demo exam cannot be imported twice.
func (c *Core) importExam(sc Scope, doc []byte, demoKey string) (*models.Exam, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	var in ExamExport
	if err := json.Unmarshal(doc, &in); err != nil {
		return nil, Invalid("The file is not a valid exam export")
	}
	if in.FormatVersion != ExportFormatVersion {
		return nil, Invalid("Unsupported format_version: %s", in.FormatVersion)
	}
	if len(in.Questions) > MaxImportQuestions {
		return nil, Invalid("Too many questions (max %d)", MaxImportQuestions)
	}
	if len(in.Categories) > MaxImportCategories {
		return nil, Invalid("Too many categories (max %d)", MaxImportCategories)
	}
	if in.Exam.Title == nil || strings.TrimSpace(*in.Exam.Title) == "" {
		return nil, Invalid("Exam title is required")
	}

	// Category names, renamed where they would collide.
	rename := map[string]string{}
	taken := map[string]bool{}
	order := []string{}
	addCategory := func(name string) error {
		name = strings.TrimSpace(name)
		if name == "" || rename[name] != "" {
			return nil
		}
		if len(name) > 120 {
			return Invalid("Category name is too long: %s", name)
		}
		free, err := c.freeCategoryName(name, taken)
		if err != nil {
			return err
		}
		rename[name] = free
		order = append(order, name)
		return nil
	}
	for _, cat := range in.Categories {
		if err := addCategory(cat.Name); err != nil {
			return nil, err
		}
	}
	for _, q := range in.Questions {
		if strings.TrimSpace(q.Category) == "" {
			return nil, Invalid("A question is missing its category")
		}
		if err := addCategory(q.Category); err != nil {
			return nil, err
		}
	}
	if len(order) > MaxImportCategories {
		return nil, Invalid("Too many categories (max %d)", MaxImportCategories)
	}

	// Images are stored first; they are removed again if anything fails.
	var stored []string
	done := false
	defer func() {
		if !done {
			for _, u := range stored {
				_ = c.DeleteUpload(u)
			}
		}
	}()
	saveImage := func(dataURL string) (string, error) {
		if dataURL == "" {
			return "", nil
		}
		raw, err := DecodeImageDataURL(dataURL)
		if err != nil {
			return "", err
		}
		url, err := c.SaveUpload(sc.UserID, raw)
		if err != nil {
			return "", err
		}
		stored = append(stored, url)
		return url, nil
	}

	// Build and validate every question before writing anything.
	type built struct {
		q    *models.Question
		quiz []models.HelpQuiz
	}
	questions := make([]built, 0, len(in.Questions))
	for i, x := range in.Questions {
		q := &models.Question{
			ID: NewID(10), Question: SanitizeHTML(x.Question), Type: x.Type, Mark: int(x.Mark),
			CategoryID: rename[strings.TrimSpace(x.Category)], Difficulty: x.Difficulty,
			// Options and explanations are inserted as HTML, as by the editor's save path.
			Option1: SanitizeHTML(x.Option1), Option2: SanitizeHTML(x.Option2),
			Option3: SanitizeHTML(x.Option3), Option4: SanitizeHTML(x.Option4),
			IsCorrect1: bool(x.IsCorrect1), IsCorrect2: bool(x.IsCorrect2),
			IsCorrect3: bool(x.IsCorrect3), IsCorrect4: bool(x.IsCorrect4),
			Explanation1: SanitizeHTML(x.Explanation1), Explanation2: SanitizeHTML(x.Explanation2),
			Explanation3: SanitizeHTML(x.Explanation3), Explanation4: SanitizeHTML(x.Explanation4),
			Possibility1: x.Possibility1, Possibility2: x.Possibility2, Possibility3: x.Possibility3, Possibility4: x.Possibility4,
			HelpShow: x.HelpShow, HelpType: x.HelpType, HelpLink: strings.TrimSpace(x.HelpLink), HelpText: SanitizeHTML(x.HelpText),
		}
		if q.Mark == 0 {
			q.Mark = 1
		}
		if sc.UserID != 0 {
			q.CreatedBy = &sc.UserID
		}
		quiz := quizRows(&x.HelpQuiz)
		if err := validateQuestion(q, quiz); err != nil {
			return nil, Invalid("Question %d: %s", i+1, err.Error())
		}
		var err error
		for _, img := range []struct {
			dst  *string
			data string
		}{
			{&q.DescriptionImage, x.DescriptionImageData}, {&q.HelperTextImage, x.HelperTextImageData},
			{&q.Option1Image, x.Option1ImageData}, {&q.Option2Image, x.Option2ImageData},
			{&q.Option3Image, x.Option3ImageData}, {&q.Option4Image, x.Option4ImageData},
		} {
			if *img.dst, err = saveImage(img.data); err != nil {
				return nil, Invalid("Question %d: %s", i+1, err.Error())
			}
		}
		questions = append(questions, built{q, quiz})
	}

	// The exam itself.
	ex := in.Exam.ExamInput
	title := strings.TrimSpace(*ex.Title)
	if demoKey == "" {
		title += " (Imported)"
	}
	ex.Title = &title
	// The import lands in the caller's own team, with its categories.
	ex.Partner, ex.Team, ex.CertificateTemplate, ex.PartnerManagesQuestions = nil, nil, nil, nil
	ex.IsPublic, ex.EnablePayment, ex.Price = nil, nil, nil
	image, err := saveImage(in.Exam.ImageData)
	if err != nil {
		return nil, err
	}
	ex.Image = &image
	rows := []CategorySettingInput{}
	for _, r := range in.SelectQuestions {
		name := strings.TrimSpace(r.QuestionCategory)
		if rename[name] == "" {
			return nil, Invalid("The exam draws from category %s, which is not in the file", name)
		}
		r.QuestionCategory = rename[name]
		rows = append(rows, r)
	}
	ex.SelectQuestions = &rows
	e, isNew, settings, oldSettings, oldType, err := c.prepareExam(sc, "", ex)
	if err != nil {
		return nil, err
	}
	if demoKey != "" {
		e.DemoKey = &demoKey
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for _, name := range order {
		if _, err := tx.Stmtx(c.q.InsertCategory).Exec(rename[name], nil, 15, e.TeamID); err != nil {
			if isUniqueViolation(err) {
				return nil, Conflict("Category %s was created meanwhile; try the import again", rename[name])
			}
			return nil, err
		}
	}
	for _, b := range questions {
		if _, err := tx.NamedStmt(c.q.InsertQuestion).Exec(b.q); err != nil {
			return nil, err
		}
		if err := c.replaceHelpQuiz(tx, b.q.ID, b.quiz); err != nil {
			return nil, err
		}
	}
	if err := c.writeExam(tx, e, isNew, settings, oldSettings, oldType, false); err != nil {
		if demoKey != "" && isUniqueViolation(err) {
			return nil, Conflict("This demo exam has already been imported")
		}
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	done = true
	return c.getExam(e.ID)
}
