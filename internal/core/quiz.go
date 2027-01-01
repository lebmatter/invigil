package core

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// Quick quizzes: short multiple-choice rounds played from a link. This file
// is the authoring side (the studio's Quick Quiz tab); quiz_play.go is the
// playing and hosting side.

// Quiz modes, statuses and access types.
const (
	QuizSimple = "Simple"
	QuizKahoot = "Kahoot"

	QuizDraft     = "Draft"
	QuizPublished = "Published"
	QuizArchived  = "Archived"

	QuizAccessPIN  = "PIN"
	QuizAccessAuth = "Auth"
)

// Limits on a quiz.
const (
	MaxQuizQuestions   = 100
	maxQuizText        = 1000
	maxQuizOption      = 300
	maxQuizTitle       = 140
	maxQuizDescription = 2000
	maxQuizImport      = 50
)

var (
	quizThemes = map[string]bool{"Default": true, "Fun Neon": true, "Dark Mode": true, "Pastel": true}
	quizPinRe  = regexp.MustCompile(`^[0-9]{4,6}$`)
)

// QuizQuestion is one question of a quiz with its answer key.
type QuizQuestion struct {
	Idx           int      `db:"idx" json:"-"`
	Question      string   `db:"question" json:"question"`
	QuestionImage string   `db:"question_image" json:"question_image"`
	Option1       string   `db:"option_1" json:"option_1"`
	Option2       string   `db:"option_2" json:"option_2"`
	Option3       string   `db:"option_3" json:"option_3"`
	Option4       string   `db:"option_4" json:"option_4"`
	IsCorrect1    FlexBool `db:"is_correct_1" json:"is_correct_1"`
	IsCorrect2    FlexBool `db:"is_correct_2" json:"is_correct_2"`
	IsCorrect3    FlexBool `db:"is_correct_3" json:"is_correct_3"`
	IsCorrect4    FlexBool `db:"is_correct_4" json:"is_correct_4"`
}

func (q *QuizQuestion) options() [4]string {
	return [4]string{q.Option1, q.Option2, q.Option3, q.Option4}
}

// correct returns the 1-based number of the right option.
func (q *QuizQuestion) correct() int {
	for i, c := range [4]FlexBool{q.IsCorrect1, q.IsCorrect2, q.IsCorrect3, q.IsCorrect4} {
		if c {
			return i + 1
		}
	}
	return 0
}

// Quiz is a quick quiz. The PIN and the answer keys are only ever given to
// those who may edit or host it.
type Quiz struct {
	ID                     string     `db:"id" json:"name"`
	Title                  string     `db:"title" json:"title"`
	PartnerID              *string    `db:"partner_id" json:"partner"`
	ShortUUID              string     `db:"short_uuid" json:"short_uuid"`
	QuizMode               string     `db:"quiz_mode" json:"quiz_mode"`
	Status                 string     `db:"status" json:"status"`
	AccessType             string     `db:"access_type" json:"access_type"`
	PinCode                string     `db:"pin_code" json:"pin_code"`
	Image                  string     `db:"image" json:"image"`
	TimerEnabled           bool       `db:"timer_enabled" json:"timer_enabled"`
	TimerSeconds           int        `db:"timer_seconds" json:"timer_seconds"`
	Theme                  string     `db:"theme" json:"theme"`
	MarksPerQuestion       int        `db:"marks_per_question" json:"marks_per_question"`
	RandomizeQuestions     bool       `db:"randomize_questions" json:"randomize_questions"`
	ShowCorrectAfterAnswer bool       `db:"show_correct_after_answer" json:"show_correct_after_answer"`
	AllowMultipleAttempts  bool       `db:"allow_multiple_attempts" json:"allow_multiple_attempts"`
	ShowLeaderboard        bool       `db:"show_leaderboard" json:"show_leaderboard"`
	Description            string     `db:"description" json:"description"`
	TotalQuestions         int        `db:"total_questions" json:"total_questions"`
	LiveQuestionIdx        int        `db:"live_question_idx" json:"-"`
	LiveQuestionAt         *time.Time `db:"live_question_at" json:"-"`
	CreatedBy              *int64     `db:"created_by" json:"-"`
	// DemoKey names the built-in demo quiz this quiz was imported from.
	DemoKey   *string   `db:"demo_key" json:"-"`
	CreatedAt time.Time `db:"created_at" json:"-"`
	UpdatedAt time.Time `db:"updated_at" json:"modified"`

	Questions []QuizQuestion `db:"-" json:"questions"`
}

// QuizListItem is a quiz in the studio's list.
type QuizListItem struct {
	ID              string    `db:"id" json:"name"`
	Title           string    `db:"title" json:"title"`
	QuizMode        string    `db:"quiz_mode" json:"quiz_mode"`
	Status          string    `db:"status" json:"status"`
	AccessType      string    `db:"access_type" json:"access_type"`
	TotalQuestions  int       `db:"total_questions" json:"total_questions"`
	ShortUUID       string    `db:"short_uuid" json:"short_uuid"`
	Theme           string    `db:"theme" json:"theme"`
	UpdatedAt       time.Time `db:"updated_at" json:"modified"`
	SubmissionCount int       `db:"submission_count" json:"submission_count"`
	Archived        bool      `db:"archived" json:"archived"`
	PartnerID       *string   `db:"partner_id" json:"partner"`
}

// QuizInput is what the studio sends to create or change a quiz. A field
// left out keeps its value (or takes the default on a new quiz).
type QuizInput struct {
	Name                   string          `json:"name"`
	Title                  *string         `json:"title"`
	QuizMode               *string         `json:"quiz_mode"`
	Status                 *string         `json:"status"`
	AccessType             *string         `json:"access_type"`
	PinCode                *string         `json:"pin_code"`
	Image                  *string         `json:"image"`
	TimerEnabled           *FlexBool       `json:"timer_enabled"`
	TimerSeconds           *FlexInt        `json:"timer_seconds"`
	Theme                  *string         `json:"theme"`
	MarksPerQuestion       *FlexInt        `json:"marks_per_question"`
	RandomizeQuestions     *FlexBool       `json:"randomize_questions"`
	ShowCorrectAfterAnswer *FlexBool       `json:"show_correct_after_answer"`
	AllowMultipleAttempts  *FlexBool       `json:"allow_multiple_attempts"`
	ShowLeaderboard        *FlexBool       `json:"show_leaderboard"`
	Description            *string         `json:"description"`
	Questions              *[]QuizQuestion `json:"questions"`
}

// Quizzes lists the quizzes in scope: the live ones, the archived ones or
// both, as af says.
func (c *Core) Quizzes(sc Scope, af ArchiveFilter) ([]QuizListItem, error) {
	out := []QuizListItem{}
	if err := c.q.QueryQuizzes.Select(&out, sc.filter(), af); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Core) quizQuestions(id string) ([]QuizQuestion, error) {
	qs := []QuizQuestion{}
	if err := c.q.GetQuizQuestions.Select(&qs, id); err != nil {
		return nil, err
	}
	return qs, nil
}

// GetQuiz returns a quiz with its questions and answer keys. A quiz out of
// scope looks like one that does not exist.
func (c *Core) GetQuiz(sc Scope, id string) (*Quiz, error) {
	var q Quiz
	if err := c.q.GetQuiz.Get(&q, id); err != nil {
		return nil, notFoundOr(err, "Quiz")
	}
	if !sc.owns(q.PartnerID, nil) {
		return nil, NotFound("Quiz")
	}
	var err error
	if q.Questions, err = c.quizQuestions(q.ID); err != nil {
		return nil, err
	}
	return &q, nil
}

// cleanLine collapses whitespace, drops control characters and limits the
// length of a line of plain text.
func cleanLine(s string, max int) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r < 0x20 && r != '\n' && r != '\t' || r == 0x7f {
			return -1
		}
		return r
	}, s)), " ")
	if utf8.RuneCountInString(s) > max {
		s = strings.TrimSpace(string([]rune(s)[:max]))
	}
	return s
}

// checkQuizQuestions normalises the questions and checks each has two to
// four options and exactly one right answer among them.
func checkQuizQuestions(qs []QuizQuestion) error {
	if len(qs) > MaxQuizQuestions {
		return Invalid("A quiz can have at most %d questions", MaxQuizQuestions)
	}
	for i := range qs {
		q := &qs[i]
		q.Idx = i
		q.Question = cleanLine(q.Question, maxQuizText)
		q.Option1, q.Option2 = cleanLine(q.Option1, maxQuizOption), cleanLine(q.Option2, maxQuizOption)
		q.Option3, q.Option4 = cleanLine(q.Option3, maxQuizOption), cleanLine(q.Option4, maxQuizOption)
		q.QuestionImage = strings.TrimSpace(q.QuestionImage)
		switch {
		case q.Question == "":
			return Invalid("Question %d has no text", i+1)
		case q.Option1 == "" || q.Option2 == "":
			return Invalid("Question %d needs at least two options", i+1)
		case q.Option3 == "" && q.Option4 != "":
			return Invalid("Question %d: fill option 3 before option 4", i+1)
		case !ValidImageRef(q.QuestionImage):
			return Invalid("Question %d: the image must be an uploaded image", i+1)
		}
		right := 0
		opts := q.options()
		for n, c := range [4]FlexBool{q.IsCorrect1, q.IsCorrect2, q.IsCorrect3, q.IsCorrect4} {
			if !c {
				continue
			}
			if opts[n] == "" {
				return Invalid("Question %d: the correct answer is an empty option", i+1)
			}
			right++
		}
		if right != 1 {
			return Invalid("Question %d must have exactly one correct answer", i+1)
		}
	}
	return nil
}

// apply lays the input over the quiz and validates the result.
func (in *QuizInput) apply(q *Quiz) error {
	setS := func(dst *string, src *string) {
		if src != nil {
			*dst = strings.TrimSpace(*src)
		}
	}
	setB := func(dst *bool, src *FlexBool) {
		if src != nil {
			*dst = bool(*src)
		}
	}
	setS(&q.Title, in.Title)
	setS(&q.QuizMode, in.QuizMode)
	setS(&q.Status, in.Status)
	setS(&q.AccessType, in.AccessType)
	setS(&q.PinCode, in.PinCode)
	setS(&q.Image, in.Image)
	setS(&q.Theme, in.Theme)
	setS(&q.Description, in.Description)
	setB(&q.TimerEnabled, in.TimerEnabled)
	setB(&q.RandomizeQuestions, in.RandomizeQuestions)
	setB(&q.ShowCorrectAfterAnswer, in.ShowCorrectAfterAnswer)
	setB(&q.AllowMultipleAttempts, in.AllowMultipleAttempts)
	setB(&q.ShowLeaderboard, in.ShowLeaderboard)
	if in.TimerSeconds != nil {
		q.TimerSeconds = int(*in.TimerSeconds)
	}
	if in.MarksPerQuestion != nil {
		q.MarksPerQuestion = int(*in.MarksPerQuestion)
	}
	if in.Questions != nil {
		q.Questions = *in.Questions
	}

	q.Title = cleanLine(q.Title, maxQuizTitle)
	if utf8.RuneCountInString(q.Description) > maxQuizDescription {
		return Invalid("The description is too long")
	}
	switch {
	case q.Title == "":
		return Invalid("Title is required")
	case q.QuizMode != QuizSimple && q.QuizMode != QuizKahoot:
		return Invalid("Unknown quiz mode: %s", q.QuizMode)
	case q.Status != QuizDraft && q.Status != QuizPublished && q.Status != QuizArchived:
		return Invalid("Unknown status: %s", q.Status)
	case q.AccessType != QuizAccessPIN && q.AccessType != QuizAccessAuth:
		return Invalid("Unknown access type: %s", q.AccessType)
	case !quizThemes[q.Theme]:
		return Invalid("Unknown theme: %s", q.Theme)
	case !ValidImageRef(q.Image):
		return Invalid("The image must be an uploaded image")
	case q.TimerSeconds < 5 || q.TimerSeconds > 300:
		return Invalid("The timer must be between 5 and 300 seconds")
	case q.MarksPerQuestion < 1 || q.MarksPerQuestion > 1000:
		return Invalid("Marks per question must be between 1 and 1000")
	}
	if q.AccessType == QuizAccessPIN {
		// A draft may be saved before its PIN is chosen; a quiz people can
		// reach may not.
		if q.PinCode != "" && !quizPinRe.MatchString(q.PinCode) {
			return Invalid("PIN must be 4 to 6 digits")
		}
		if q.PinCode == "" && q.Status == QuizPublished {
			return Invalid("Set a PIN before publishing the quiz")
		}
	} else {
		q.PinCode = ""
	}
	if err := checkQuizQuestions(q.Questions); err != nil {
		return err
	}
	if q.Status == QuizPublished && len(q.Questions) == 0 {
		return Invalid("Cannot publish a quiz with no questions")
	}
	q.TotalQuestions = len(q.Questions)
	return nil
}

func (c *Core) uniqueQuizID(tx *sqlx.Tx, title string) (string, error) {
	base := Slug(title)
	id := base
	for i := 2; ; i++ {
		var exists bool
		if err := tx.Stmtx(c.q.QuizIDExists).Get(&exists, id); err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

func (c *Core) writeQuizQuestions(tx *sqlx.Tx, q *Quiz) error {
	if _, err := tx.Stmtx(c.q.DeleteQuizQuestions).Exec(q.ID); err != nil {
		return err
	}
	ins := tx.Stmtx(c.q.InsertQuizQuestion)
	for i, qq := range q.Questions {
		if _, err := ins.Exec(q.ID, i, qq.Question, qq.QuestionImage, qq.Option1, qq.Option2, qq.Option3, qq.Option4,
			bool(qq.IsCorrect1), bool(qq.IsCorrect2), bool(qq.IsCorrect3), bool(qq.IsCorrect4)); err != nil {
			return err
		}
	}
	return nil
}

func (c *Core) insertQuiz(sc Scope, q *Quiz) error {
	tx, err := c.db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if q.ID, err = c.uniqueQuizID(tx, q.Title); err != nil {
		return err
	}
	q.ShortUUID = NewShortUUID()
	var by *int64
	if sc.UserID != 0 {
		by = &sc.UserID
	}
	if _, err := tx.Stmtx(c.q.InsertQuiz).Exec(q.ID, q.Title, q.PartnerID, q.ShortUUID, q.QuizMode, q.Status, q.AccessType,
		q.PinCode, q.Image, q.TimerEnabled, q.TimerSeconds, q.Theme, q.MarksPerQuestion, q.RandomizeQuestions,
		q.ShowCorrectAfterAnswer, q.AllowMultipleAttempts, q.ShowLeaderboard, q.Description, q.TotalQuestions, by, c.now(), q.DemoKey); err != nil {
		if q.DemoKey != nil && isUniqueViolation(err) {
			return Conflict("This demo quiz has already been imported")
		}
		return err
	}
	if err := c.writeQuizQuestions(tx, q); err != nil {
		return err
	}
	return tx.Commit()
}

// SaveQuiz creates a quiz, or changes the one named in the input.
func (c *Core) SaveQuiz(sc Scope, in QuizInput) (*Quiz, error) {
	if in.Name == "" {
		q := &Quiz{QuizMode: QuizSimple, Status: QuizDraft, AccessType: QuizAccessPIN, TimerSeconds: 30, Theme: "Default",
			MarksPerQuestion: 1, ShowCorrectAfterAnswer: true, PartnerID: sc.stamp(), LiveQuestionIdx: -1}
		if err := in.apply(q); err != nil {
			return nil, err
		}
		if err := c.insertQuiz(sc, q); err != nil {
			return nil, err
		}
		c.created("quiz", "create_quiz", q.ID, nil)
		return q, nil
	}

	q, err := c.GetQuiz(sc, in.Name)
	if err != nil {
		return nil, err
	}
	if err := in.apply(q); err != nil {
		return nil, err
	}
	t := c.track("quiz", "save_quiz", q.ID)
	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.Stmtx(c.q.UpdateQuiz).Exec(q.ID, q.Title, q.QuizMode, q.Status, q.AccessType, q.PinCode, q.Image,
		q.TimerEnabled, q.TimerSeconds, q.Theme, q.MarksPerQuestion, q.RandomizeQuestions, q.ShowCorrectAfterAnswer,
		q.AllowMultipleAttempts, q.ShowLeaderboard, q.Description, q.TotalQuestions, c.now()); err != nil {
		return nil, err
	}
	if in.Questions != nil {
		if err := c.writeQuizQuestions(tx, q); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	t.done(nil)
	return q, nil
}

// ArchiveQuiz takes a quiz out of use. Nothing is deleted.
func (c *Core) ArchiveQuiz(sc Scope, id string) error {
	q, err := c.GetQuiz(sc, id)
	if err != nil {
		return err
	}
	t := c.track("quiz", "archive_quiz", q.ID)
	_, err = c.q.SetQuizStatus.Exec(q.ID, QuizArchived, c.now())
	t.done(err)
	return err
}

// DuplicateQuiz copies a quiz, as a draft, into the caller's scope.
func (c *Core) DuplicateQuiz(sc Scope, id string) (*Quiz, error) {
	src, err := c.GetQuiz(sc, id)
	if err != nil {
		return nil, err
	}
	dup := *src
	dup.Title = cleanLine(src.Title, maxQuizTitle-7) + " (Copy)"
	dup.Status = QuizDraft
	dup.LiveQuestionIdx, dup.LiveQuestionAt = -1, nil
	// A copy of a demo quiz is an ordinary quiz.
	dup.DemoKey = nil
	if p := sc.stamp(); p != nil {
		dup.PartnerID = p
	}
	if err := c.insertQuiz(sc, &dup); err != nil {
		return nil, err
	}
	c.created("quiz", "duplicate_quiz", dup.ID, map[string]any{"from": src.ID})
	return &dup, nil
}

// ImportQuizQuestions picks random single-answer questions from a category
// of the question bank, as plain text, for the quiz editor. Nothing is saved.
func (c *Core) ImportQuizQuestions(sc Scope, category string, count int) ([]QuizQuestion, error) {
	if count < 1 || count > maxQuizImport {
		return nil, Invalid("Number of questions must be between 1 and %d", maxQuizImport)
	}
	if _, err := c.ViewCategory(sc, category); err != nil {
		return nil, err
	}
	out := []QuizQuestion{}
	if err := c.q.PickQuizImport.Select(&out, category, count); err != nil {
		return nil, err
	}
	for i := range out {
		q := &out[i]
		// The bank holds rich text; a quiz shows plain text.
		q.Question = shortText(q.Question, maxQuizText)
		q.Option1, q.Option2 = shortText(q.Option1, maxQuizOption), shortText(q.Option2, maxQuizOption)
		q.Option3, q.Option4 = shortText(q.Option3, maxQuizOption), shortText(q.Option4, maxQuizOption)
	}
	return out, nil
}

// QuizStanding is one participant's place in a quiz.
type QuizStanding struct {
	ID               int64            `db:"id" json:"-"`
	ParticipantName  string           `db:"participant_name" json:"participant_name"`
	ParticipantEmail string           `db:"participant_email" json:"participant_email,omitempty"`
	Score            int              `db:"score" json:"score"`
	TotalPoints      int              `db:"total_points" json:"total_points"`
	CorrectCount     int              `db:"correct_count" json:"correct_count"`
	TotalQuestions   int              `db:"total_questions" json:"total_questions"`
	TimeTakenSeconds float64          `db:"time_taken_seconds" json:"time_taken_seconds"`
	Status           string           `db:"status" json:"status,omitempty"`
	StartedAt        *models.DateTime `db:"started_at" json:"started_at,omitempty"`
	CompletedAt      *models.DateTime `db:"completed_at" json:"completed_at,omitempty"`
}

func (c *Core) quizStandings(quiz string, statuses ...string) ([]QuizStanding, error) {
	out := []QuizStanding{}
	if err := c.q.QueryQuizStandings.Select(&out, quiz, pq.Array(statuses)); err != nil {
		return nil, err
	}
	for i := range out {
		if out[i].ParticipantName == "" {
			out[i].ParticipantName = "Anonymous"
		}
	}
	return out, nil
}

// QuizSubmissions lists the current round's participants for the studio,
// best first. Unlike the leaderboard it carries emails and times.
func (c *Core) QuizSubmissions(sc Scope, id string) ([]QuizStanding, error) {
	q, err := c.GetQuiz(sc, id)
	if err != nil {
		return nil, err
	}
	return c.quizStandings(q.ID, QuizSubWaiting, QuizSubInProgress, QuizSubCompleted, QuizSubAbandoned)
}

// QuizOptionStat is how often one option of a question was chosen.
type QuizOptionStat struct {
	Num       int     `json:"num"`
	Text      string  `json:"text"`
	Count     int     `json:"count"`
	Pct       float64 `json:"pct"`
	IsCorrect bool    `json:"is_correct"`
}

// QuizQuestionStat is the answer spread of one question.
type QuizQuestionStat struct {
	Idx      int              `json:"idx"`
	Question string           `json:"question"`
	Options  []QuizOptionStat `json:"options"`
}

// QuizStats is the answer spread of a quiz over its completed papers.
type QuizStats struct {
	TotalRespondents int                `json:"total_respondents"`
	Questions        []QuizQuestionStat `json:"questions"`
}

// QuizAnalytics reports how the completed papers of the current round
// answered each question.
func (c *Core) QuizAnalytics(sc Scope, id string) (*QuizStats, error) {
	q, err := c.GetQuiz(sc, id)
	if err != nil {
		return nil, err
	}
	out := &QuizStats{Questions: []QuizQuestionStat{}}
	if err := c.q.CountQuizCompleted.Get(&out.TotalRespondents, q.ID); err != nil {
		return nil, err
	}
	if out.TotalRespondents == 0 {
		return out, nil
	}
	var rows []struct {
		Idx    int `db:"question_idx"`
		Option int `db:"selected_option"`
		Count  int `db:"cnt"`
	}
	if err := c.q.QueryQuizAnswerStats.Select(&rows, q.ID); err != nil {
		return nil, err
	}
	counts := map[[2]int]int{}
	totals := map[int]int{}
	for _, r := range rows {
		counts[[2]int{r.Idx, r.Option}] = r.Count
		totals[r.Idx] += r.Count
	}
	for i, qq := range q.Questions {
		st := QuizQuestionStat{Idx: i, Question: qq.Question, Options: []QuizOptionStat{}}
		right := qq.correct()
		for n, text := range qq.options() {
			if text == "" {
				continue
			}
			o := QuizOptionStat{Num: n + 1, Text: text, Count: counts[[2]int{i, n + 1}], IsCorrect: right == n+1}
			if totals[i] > 0 {
				o.Pct = round(float64(o.Count)/float64(totals[i])*100, 1)
			}
			st.Options = append(st.Options, o)
		}
		out.Questions = append(out.Questions, st)
	}
	return out, nil
}
