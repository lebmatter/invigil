package core

import (
	"regexp"
	"strings"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"
	"github.com/microcosm-cc/bluemonday"

	"github.com/lebmatter/invigil/models"
)

// htmlPolicy cleans rich text entered in the studio (questions, help text,
// exam descriptions) before it is stored. Output is safe to render as HTML.
var htmlPolicy = func() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowAttrs("class").Globally()
	p.AllowStyles("text-align", "color", "background-color").Globally()
	return p
}()

// SanitizeHTML strips scripts, event handlers and other active content.
func SanitizeHTML(s string) string { return strings.TrimSpace(htmlPolicy.Sanitize(s)) }

// --- categories ------------------------------------------------------------

// CreateCategory adds a question category owned by the caller's partner,
// or by an exam team: the one named, else a manager's first team.
func (c *Core) CreateCategory(sc Scope, title string, team *string) (*models.Category, error) {
	owner, err := sc.team(team, nil, true)
	if err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, Invalid("Category title is required")
	}
	if len(title) > 140 {
		return nil, Invalid("Category title is too long")
	}
	t := c.track("category", "create_category", "")
	if _, err := c.q.InsertCategory.Exec(title, sc.stamp(), 15, owner); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A category named %s already exists", title)
		}
		if isForeignKeyViolation(err) {
			return nil, Invalid("The selected team does not exist")
		}
		return nil, err
	}
	t.setID(title)
	t.done(nil)
	return c.getCategory(title)
}

func (c *Core) getCategory(id string) (*models.Category, error) {
	var cat models.Category
	if err := c.q.GetCategory.Get(&cat, id); err != nil {
		return nil, notFoundOr(err, "Category")
	}
	return &cat, nil
}

// GetCategory returns a category the caller may change.
func (c *Core) GetCategory(sc Scope, id string) (*models.Category, error) {
	cat, err := c.ViewCategory(sc, id)
	if err != nil {
		return nil, err
	}
	if cat.Access != models.AccessManage {
		return nil, Forbidden("This category belongs to another team. You can use its questions, not change them")
	}
	return cat, nil
}

// ViewCategory returns a category the caller may read and draw questions
// from: one they own, or one whose team shares its questions with them.
func (c *Core) ViewCategory(sc Scope, id string) (*models.Category, error) {
	cat, err := c.getCategory(id)
	if err != nil {
		return nil, err
	}
	if !sc.sees(kindQuestions, cat.PartnerID, cat.TeamID) {
		return nil, Forbidden("You do not have permission to access this category")
	}
	cat.Access = sc.access(cat.PartnerID, cat.TeamID)
	return cat, nil
}

// SetCategoryTeam moves a category, and so its questions, to another team
// ("" = none).
func (c *Core) SetCategoryTeam(sc Scope, id, team string) (*models.Category, error) {
	cat, err := c.GetCategory(sc, id)
	if err != nil {
		return nil, err
	}
	owner, err := sc.team(&team, cat.TeamID, false)
	if err != nil {
		return nil, err
	}
	t := c.track("category", "set_category_team", id)
	if _, err := c.q.SetCategoryTeam.Exec(id, owner); err != nil {
		if isForeignKeyViolation(err) {
			return nil, Invalid("The selected team does not exist")
		}
		return nil, err
	}
	t.done(nil)
	return c.ViewCategory(sc, id)
}

// QueryCategories lists the categories the caller may read, newest first.
func (c *Core) QueryCategories(sc Scope, search string, limit int, af ArchiveFilter) ([]models.Category, error) {
	if limit <= 0 || limit > 1000 {
		limit = 1000
	}
	out := []models.Category{}
	narrow, teams := sc.teamFilter(kindQuestions)
	if err := c.q.QueryCategories.Select(&out, sc.filter(), strings.TrimSpace(search), limit, narrow, teams, af); err != nil {
		return nil, err
	}
	for i := range out {
		out[i].Access = sc.access(out[i].PartnerID, out[i].TeamID)
	}
	return out, nil
}

// RenameCategory gives a category another name. Its name is its id, so its
// questions and the exams that draw from it follow.
func (c *Core) RenameCategory(sc Scope, id, title string) (*models.Category, error) {
	if _, err := c.GetCategory(sc, id); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, Invalid("Category title is required")
	}
	if len(title) > 140 {
		return nil, Invalid("Category title is too long")
	}
	if title == id {
		return c.ViewCategory(sc, id)
	}
	t := c.track("category", "rename_category", id)
	t.set("from", id)
	if _, err := c.q.RenameCategory.Exec(id, title); err != nil {
		if isUniqueViolation(err) {
			return nil, Conflict("A category named %s already exists", title)
		}
		return nil, err
	}
	t.setID(title)
	t.done(nil)
	return c.ViewCategory(sc, title)
}

// SetCategoryReadingTime sets the minimum help-reading time in seconds.
func (c *Core) SetCategoryReadingTime(sc Scope, id string, seconds int) error {
	if _, err := c.GetCategory(sc, id); err != nil {
		return err
	}
	if seconds < 0 || seconds > 3600 {
		return Invalid("Reading time must be between 0 and 3600 seconds")
	}
	t := c.track("category", "set_category_reading_time", id)
	err := execOne(c.q.UpdateCategory, "Category", id, seconds)
	t.done(err)
	return err
}

// DeleteCategory removes a category with its questions. The database
// cascades to help quizzes and exam question links, so nothing is orphaned.
func (c *Core) DeleteCategory(sc Scope, id string) error {
	if _, err := c.GetCategory(sc, id); err != nil {
		return err
	}
	t := c.track("category", "delete_category", id)
	err := execOne(c.q.DeleteCategory, "Category", id)
	t.done(err)
	return err
}

// --- questions -------------------------------------------------------------

// QuestionOption is one choice in the studio's question payload.
type QuestionOption struct {
	Text        string   `json:"text"`
	IsCorrect   FlexBool `json:"is_correct"`
	Explanation string   `json:"explanation"`
	Image       string   `json:"image"`
}

// QuestionInput is the studio's question payload. Pointer fields are
// optional on update: nil leaves the stored value unchanged.
type QuestionInput struct {
	Question         *string          `json:"question"`
	Category         string           `json:"category"`
	Type             string           `json:"type"`
	Mark             *FlexInt         `json:"mark"`
	Difficulty       *string          `json:"difficulty"`
	Options          []QuestionOption `json:"options"`
	PossibleAnswers  []string         `json:"possible_answers"`
	HelpShow         *string          `json:"help_show"`
	HelpType         *string          `json:"help_type"`
	HelpText         *string          `json:"help_text"`
	HelpLink         *string          `json:"help_link"`
	HelpQuiz         *[]HelpQuizInput `json:"help_quiz"`
	DescriptionImage *string          `json:"description_image"`
	HelperTextImage  *string          `json:"helper_text_image"`
}

// HelpQuizInput is one help-quiz row in the studio payload. The studio sends
// correct_choice as a string ("1".."3") or a number.
type HelpQuizInput struct {
	QuizQuestion  string  `json:"quiz_question"`
	Choice1       string  `json:"choice_1"`
	Choice2       string  `json:"choice_2"`
	Choice3       string  `json:"choice_3"`
	CorrectChoice FlexInt `json:"correct_choice"`
}

var youtubeRe = regexp.MustCompile(`(?:youtube\.com/watch\?.*v=|youtu\.be/|youtube\.com/embed/|youtube\.com/shorts/)([a-zA-Z0-9_-]{11})`)

// YouTubeID extracts the video id from a YouTube URL, or "".
func YouTubeID(url string) string {
	if m := youtubeRe.FindStringSubmatch(url); m != nil {
		return m[1]
	}
	return ""
}

// apply copies the input onto q. Options are replaced only when supplied.
func (in *QuestionInput) apply(q *models.Question) {
	if in.Question != nil {
		q.Question = SanitizeHTML(*in.Question)
	}
	if in.Mark != nil {
		q.Mark = int(*in.Mark)
	}
	if in.Difficulty != nil {
		q.Difficulty = *in.Difficulty
	}
	if in.DescriptionImage != nil {
		q.DescriptionImage = strings.TrimSpace(*in.DescriptionImage)
	}
	if in.HelperTextImage != nil {
		q.HelperTextImage = strings.TrimSpace(*in.HelperTextImage)
	}
	if in.HelpShow != nil && *in.HelpShow != "" {
		q.HelpShow = *in.HelpShow
	}
	if in.HelpType != nil && *in.HelpType != "" {
		q.HelpType = *in.HelpType
	}
	if in.HelpText != nil {
		q.HelpText = SanitizeHTML(*in.HelpText)
	}
	if in.HelpLink != nil {
		q.HelpLink = strings.TrimSpace(*in.HelpLink)
	}

	if q.Type == models.TypeChoices && in.Options != nil {
		var text, expl, img [4]string
		var correct [4]bool
		for i, o := range in.Options {
			if i >= 4 {
				break
			}
			// The exam page inserts option text and explanations as HTML.
			text[i], correct[i] = SanitizeHTML(o.Text), bool(o.IsCorrect)
			expl[i], img[i] = SanitizeHTML(o.Explanation), strings.TrimSpace(o.Image)
		}
		q.Option1, q.Option2, q.Option3, q.Option4 = text[0], text[1], text[2], text[3]
		q.IsCorrect1, q.IsCorrect2, q.IsCorrect3, q.IsCorrect4 = correct[0], correct[1], correct[2], correct[3]
		q.Explanation1, q.Explanation2, q.Explanation3, q.Explanation4 = expl[0], expl[1], expl[2], expl[3]
		q.Option1Image, q.Option2Image, q.Option3Image, q.Option4Image = img[0], img[1], img[2], img[3]
	}
	if q.Type == models.TypeUserInput && in.PossibleAnswers != nil {
		var p [4]string
		for i, a := range in.PossibleAnswers {
			if i >= 4 {
				break
			}
			p[i] = strings.TrimSpace(a)
		}
		q.Possibility1, q.Possibility2, q.Possibility3, q.Possibility4 = p[0], p[1], p[2], p[3]
	}
}

// validateQuestion ports exampro's Exam Question validation.
func validateQuestion(q *models.Question, quiz []models.HelpQuiz) error {
	if strings.TrimSpace(q.Question) == "" {
		return Invalid("Question text is required")
	}
	if q.Type != models.TypeChoices && q.Type != models.TypeUserInput {
		return Invalid("Question type must be Choices or User Input")
	}
	if q.Mark < 1 {
		return Invalid("Mark must be at least 1")
	}
	// Image fields end up in src attributes on the exam page: they may only
	// name a file uploaded here.
	imgs := append([]string{q.DescriptionImage, q.HelperTextImage}, func() []string { o := q.OptionImages(); return o[:] }()...)
	for _, img := range imgs {
		if !ValidImageRef(img) {
			return Invalid("Images must be uploaded files")
		}
	}
	switch q.Difficulty {
	case "", "Simple", "Medium", "Hard":
	default:
		return Invalid("Difficulty must be Simple, Medium or Hard")
	}

	q.Multiple = false
	if q.Type == models.TypeChoices {
		opts, correct := q.Options(), q.Correct()
		if opts[0] == "" || opts[1] == "" {
			return Invalid("A choice question needs at least two options")
		}
		seen := map[string]bool{}
		nCorrect := 0
		for i, o := range opts {
			if o == "" {
				if correct[i] {
					return Invalid("An empty option cannot be marked correct")
				}
				continue
			}
			if seen[o] {
				return Invalid("Duplicate options found for this question")
			}
			seen[o] = true
			if correct[i] {
				nCorrect++
			}
		}
		if nCorrect == 0 {
			return Invalid("At least one option must be correct for this question")
		}
		q.Multiple = nCorrect > 1
	}

	switch q.HelpShow {
	case "", "Do not show":
		q.HelpShow = "Do not show"
		if q.HelpType == "" {
			q.HelpType = "Text"
		}
	case "Before question", "After wrong answer", "After any answer":
		if q.HelpType == "" {
			q.HelpType = "Text"
		}
		switch q.HelpType {
		case "Text":
			if strings.TrimSpace(q.HelpText) == "" {
				return Invalid("Help text is required when help type is 'Text'")
			}
		case "YouTube Video":
			if q.HelpLink == "" {
				return Invalid("Help URL is required for YouTube Video type")
			}
			if YouTubeID(q.HelpLink) == "" {
				return Invalid("Invalid YouTube URL. Use youtube.com/watch?v=ID, youtu.be/ID, or youtube.com/embed/ID")
			}
		case "Google Slides":
			if q.HelpLink == "" {
				return Invalid("Help URL is required for Google Slides type")
			}
			if !strings.Contains(q.HelpLink, "docs.google.com/presentation") {
				return Invalid("Invalid Google Slides URL. Use a URL like docs.google.com/presentation/d/ID/embed")
			}
		default:
			return Invalid("Unknown help type: %s", q.HelpType)
		}
		if q.Type == models.TypeUserInput && q.HelpShow == "After wrong answer" {
			return Invalid("'After wrong answer' is not supported for subjective questions. Use 'After any answer' instead")
		}
	default:
		return Invalid("Unknown help setting: %s", q.HelpShow)
	}
	if q.HelpType != "Text" && q.HelpType != "YouTube Video" && q.HelpType != "Google Slides" {
		return Invalid("Unknown help type: %s", q.HelpType)
	}

	if len(quiz) > 3 {
		return Invalid("Quick quiz allows at most 3 questions")
	}
	for i, r := range quiz {
		if r.CorrectChoice < 1 || r.CorrectChoice > 3 {
			return Invalid("Quick quiz row %d: the correct choice must be 1, 2 or 3", i+1)
		}
		if strings.TrimSpace(r.Choice1) == "" || strings.TrimSpace(r.Choice2) == "" {
			return Invalid("Quick quiz row %d: choices 1 and 2 are required", i+1)
		}
		if r.CorrectChoice == 3 && strings.TrimSpace(r.Choice3) == "" {
			return Invalid("Quick quiz row %d: Choice 3 is required when it is marked as the correct choice", i+1)
		}
	}
	return nil
}

func quizRows(in *[]HelpQuizInput) []models.HelpQuiz {
	out := []models.HelpQuiz{}
	if in == nil {
		return out
	}
	for _, r := range *in {
		if strings.TrimSpace(r.QuizQuestion) == "" {
			continue
		}
		cc := int(r.CorrectChoice)
		if cc == 0 {
			cc = 1
		}
		out = append(out, models.HelpQuiz{
			QuizQuestion: strings.TrimSpace(r.QuizQuestion), Choice1: strings.TrimSpace(r.Choice1),
			Choice2: strings.TrimSpace(r.Choice2), Choice3: strings.TrimSpace(r.Choice3), CorrectChoice: cc,
		})
	}
	return out
}

// newQuestion builds and checks a new question of in.Category; it does not
// check that the caller may change the category.
func newQuestion(sc Scope, in QuestionInput) (*models.Question, []models.HelpQuiz, error) {
	q := &models.Question{
		ID: NewID(10), CategoryID: in.Category, Type: in.Type, Mark: 1,
		HelpShow: "Do not show", HelpType: "Text",
	}
	if q.Type == "" {
		q.Type = models.TypeChoices
	}
	if sc.UserID != 0 {
		q.CreatedBy = &sc.UserID
	}
	in.apply(q)
	quiz := quizRows(in.HelpQuiz)
	if err := validateQuestion(q, quiz); err != nil {
		return nil, nil, err
	}
	return q, quiz, nil
}

// CreateQuestion adds a question to a category the caller owns.
func (c *Core) CreateQuestion(sc Scope, in QuestionInput) (*models.Question, error) {
	if _, err := c.GetCategory(sc, in.Category); err != nil {
		return nil, err
	}
	q, quiz, err := newQuestion(sc, in)
	if err != nil {
		return nil, err
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.NamedStmt(c.q.InsertQuestion).Exec(q); err != nil {
		return nil, err
	}
	if err := c.replaceHelpQuiz(tx, q.ID, quiz); err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	c.created("question", "create_question", q.ID, nil)
	return c.getQuestion(q.ID)
}

// SaveQuestionsResult reports a bulk create.
type SaveQuestionsResult struct {
	Created int                  `json:"created"`
	Failed  []SaveQuestionFailed `json:"failed"`
}

// SaveQuestionFailed describes one question that could not be saved.
type SaveQuestionFailed struct {
	Question string `json:"question"`
	Error    string `json:"error"`
}

// CreateQuestions saves many questions, collecting per-question failures
// instead of stopping at the first one.
func (c *Core) CreateQuestions(sc Scope, ins []QuestionInput) SaveQuestionsResult {
	res := SaveQuestionsResult{Failed: []SaveQuestionFailed{}}
	// One row per category for the questions added to it.
	made := map[string][]string{}
	order := []string{}
	defer func() {
		for _, cat := range order {
			c.event("category", "create_questions", cat, map[string]any{"created": len(made[cat]), "questions": idList(made[cat])})
		}
	}()
	q := c.quiet()
	for _, in := range ins {
		created, err := q.CreateQuestion(sc, in)
		if err != nil {
			preview := ""
			if in.Question != nil {
				preview = *in.Question
			}
			if r := []rune(preview); len(r) > 80 {
				preview = string(r[:80])
			}
			msg := "Could not save this question"
			if ErrCode(err) < 500 {
				msg = err.Error()
			}
			res.Failed = append(res.Failed, SaveQuestionFailed{Question: preview, Error: msg})
			continue
		}
		if _, ok := made[created.CategoryID]; !ok {
			order = append(order, created.CategoryID)
		}
		made[created.CategoryID] = append(made[created.CategoryID], created.ID)
		res.Created++
	}
	return res
}

// UpdateQuestion edits a question in a category the caller owns. The type
// and category of an existing question do not change.
func (c *Core) UpdateQuestion(sc Scope, id string, in QuestionInput) (*models.Question, error) {
	q, err := c.GetQuestion(sc, id)
	if err != nil {
		return nil, err
	}
	in.apply(q)
	quiz := q.HelpQuiz
	if in.HelpQuiz != nil {
		quiz = quizRows(in.HelpQuiz)
	}
	if err := validateQuestion(q, quiz); err != nil {
		return nil, err
	}
	t := c.track("question", "update_question", id)

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.NamedStmt(c.q.UpdateQuestion).Exec(q); err != nil {
		return nil, err
	}
	if in.HelpQuiz != nil {
		if err := c.replaceHelpQuiz(tx, q.ID, quiz); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	t.done(nil)
	return c.getQuestion(id)
}

// MoveQuestion files a question under another category; the caller must
// be able to change both. An update never moves one (UpdateQuestion).
func (c *Core) MoveQuestion(sc Scope, id, category string) (*models.Question, error) {
	q, err := c.GetQuestion(sc, id)
	if err != nil {
		return nil, err
	}
	category = strings.TrimSpace(category)
	if category == "" {
		return nil, Invalid("Choose a category")
	}
	if category == q.CategoryID {
		return q, nil
	}
	if _, err := c.GetCategory(sc, category); err != nil {
		return nil, err
	}
	t := c.track("question", "move_question", id)
	err = execOne(c.q.MoveQuestion, "Question", id, category)
	t.done(err)
	if err != nil {
		return nil, err
	}
	return c.getQuestion(id)
}

func (c *Core) replaceHelpQuiz(tx *sqlx.Tx, id string, quiz []models.HelpQuiz) error {
	if _, err := tx.Stmtx(c.q.DeleteHelpQuiz).Exec(id); err != nil {
		return err
	}
	for i, r := range quiz {
		if _, err := tx.Stmtx(c.q.InsertHelpQuiz).Exec(id, i, r.QuizQuestion, r.Choice1, r.Choice2, r.Choice3, r.CorrectChoice); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) getQuestion(id string) (*models.Question, error) {
	var q models.Question
	if err := c.q.GetQuestion.Get(&q, id); err != nil {
		return nil, notFoundOr(err, "Question")
	}
	qs := []models.Question{q}
	if err := c.attachHelpQuiz(qs); err != nil {
		return nil, err
	}
	return &qs[0], nil
}

// GetQuestion returns a question whose category the caller may change.
func (c *Core) GetQuestion(sc Scope, id string) (*models.Question, error) {
	q, err := c.getQuestion(id)
	if err != nil {
		return nil, err
	}
	if _, err := c.GetCategory(sc, q.CategoryID); err != nil {
		return nil, err
	}
	return q, nil
}

// DeleteQuestion removes a question.
func (c *Core) DeleteQuestion(sc Scope, id string) error {
	if _, err := c.GetQuestion(sc, id); err != nil {
		return err
	}
	t := c.track("question", "delete_question", id)
	err := execOne(c.q.DeleteQuestion, "Question", id)
	t.done(err)
	return err
}

// ViewQuestion returns a question the caller may read and use in an exam.
func (c *Core) ViewQuestion(sc Scope, id string) (*models.Question, error) {
	q, err := c.getQuestion(id)
	if err != nil {
		return nil, err
	}
	if _, err := c.ViewCategory(sc, q.CategoryID); err != nil {
		return nil, err
	}
	return q, nil
}

// CategoryQuestions lists a category's questions with their help quizzes,
// most recently edited first. One query fetches all quizzes (no N+1).
func (c *Core) CategoryQuestions(sc Scope, category string) ([]models.Question, error) {
	if _, err := c.ViewCategory(sc, category); err != nil {
		return nil, err
	}
	qs := []models.Question{}
	if err := c.q.QueryCategoryQuestions.Select(&qs, category); err != nil {
		return nil, err
	}
	return qs, c.attachHelpQuiz(qs)
}

func (c *Core) attachHelpQuiz(qs []models.Question) error {
	ids := make([]string, len(qs))
	byID := map[string]*models.Question{}
	for i := range qs {
		qs[i].HelpQuiz = []models.HelpQuiz{}
		ids[i] = qs[i].ID
		byID[qs[i].ID] = &qs[i]
	}
	if len(ids) == 0 {
		return nil
	}
	var rows []models.HelpQuiz
	if err := c.q.GetHelpQuiz.Select(&rows, pq.Array(ids)); err != nil {
		return err
	}
	for _, r := range rows {
		q := byID[r.QuestionID]
		q.HelpQuiz = append(q.HelpQuiz, r)
	}
	return nil
}
