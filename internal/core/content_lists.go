package core

import (
	"html"
	"strconv"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// CategoryRow is one row of the admin page's category list.
type CategoryRow struct {
	ID                     string    `db:"id" json:"name"`
	HelpMinimumReadingTime int       `db:"help_minimum_reading_time" json:"help_minimum_reading_time"`
	PartnerID              *string   `db:"partner_id" json:"partner"`
	TeamID                 *string   `db:"team_id" json:"team"`
	CreatedAt              time.Time `db:"created_at" json:"created_at"`
	QuestionCount          int       `db:"question_count" json:"question_count"`
	// ExamCount is how many exams draw questions from it.
	ExamCount int `db:"exam_count" json:"exam_count"`
	Total     int `db:"total" json:"-"`
	models.Archive
}

// CategoryFilter narrows and orders the admin page's category list. Team
// and Partner take a name, or "-" for categories that have none.
type CategoryFilter struct {
	Search   string
	Team     string
	Partner  string
	Archived ArchiveFilter
	Sort     Sort
	Offset   int
	Limit    int
}

// ListCategories is the admin page's category list: every category of the
// site, a page at a time, newest first. It is for admins only.
func (c *Core) ListCategories(sc Scope, f CategoryFilter) ([]CategoryRow, int, error) {
	if !sc.All {
		return nil, 0, Forbidden("")
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	by, dir := f.Sort.args("name", "team", "partner", "questions", "exams", "reading", "created")
	out := []CategoryRow{}
	err := c.q.QueryAdminCategories.Select(&out, strings.TrimSpace(f.Search), strings.TrimSpace(f.Team),
		strings.TrimSpace(f.Partner), archiveArg(f.Archived), max(f.Offset, 0), f.Limit, by, dir)
	if err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// QuestionRow is one row of the admin page's question list: the question's
// text without markup, and where it is from.
type QuestionRow struct {
	ID         string    `db:"id" json:"name"`
	Text       string    `db:"text" json:"text"`
	Type       string    `db:"type" json:"type"`
	Mark       int       `db:"mark" json:"mark"`
	Difficulty string    `db:"difficulty" json:"difficulty"`
	CategoryID string    `db:"category_id" json:"category"`
	TeamID     *string   `db:"team_id" json:"team"`
	PartnerID  *string   `db:"partner_id" json:"partner"`
	UpdatedAt  time.Time `db:"updated_at" json:"updated_at"`
	// ExamCount is how many exams have it in their question set.
	ExamCount int `db:"exam_count" json:"exam_count"`
	Total     int `db:"total" json:"-"`
	models.Archive
}

// QuestionFilter narrows and orders the admin page's question list.
// Difficulty is "Simple", "Medium", "Hard" or "-" for none set; Team and
// Partner are its category's, by name, or "-" for none.
type QuestionFilter struct {
	Search     string
	Category   string
	Type       string
	Difficulty string
	Team       string
	Partner    string
	// Exam lists only the questions an exam holds.
	Exam     string
	Archived ArchiveFilter
	Sort     Sort
	Offset   int
	Limit    int
}

// ListQuestions is the admin page's question list: every question of the
// site, a page at a time, most recently edited first. It is for admins only.
func (c *Core) ListQuestions(sc Scope, f QuestionFilter) ([]QuestionRow, int, error) {
	if !sc.All {
		return nil, 0, Forbidden("")
	}
	if !oneOf(f.Type, "", models.TypeChoices, models.TypeUserInput) {
		return nil, 0, Invalid("Unknown question type: %s", f.Type)
	}
	if !oneOf(f.Difficulty, "", "-", "Simple", "Medium", "Hard") {
		return nil, 0, Invalid("Unknown difficulty: %s", f.Difficulty)
	}
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	by, dir := f.Sort.args("question", "category", "type", "mark", "difficulty", "team", "exams", "updated")
	out := []QuestionRow{}
	err := c.q.QueryAdminQuestions.Select(&out, strings.TrimSpace(f.Search), strings.TrimSpace(f.Category), f.Type,
		f.Difficulty, strings.TrimSpace(f.Team), archiveArg(f.Archived), max(f.Offset, 0), f.Limit, by, dir,
		strings.TrimSpace(f.Partner), strings.TrimSpace(f.Exam))
	if err != nil {
		return nil, 0, err
	}
	total := 0
	for i := range out {
		total = out[i].Total
		out[i].Text = strings.Join(strings.Fields(html.UnescapeString(out[i].Text)), " ")
	}
	return out, total, nil
}

// archiveArg is a list's archived argument as its query reads it.
func archiveArg(af ArchiveFilter) string {
	if af == "" {
		return string(Live)
	}
	return string(af)
}

// MaxExportQuestions is the most questions one CSV export holds.
const MaxExportQuestions = 10000

// ExportQuestionsCSV is the admin page's question list as a CSV download,
// header first: every question the filter matches (Offset and Limit aside),
// in the list's order, in the columns of the import template, so a file can
// be imported again. The category comes last; an import ignores it, as the
// questions go into the category chosen there. Text stays as it is stored
// (HTML), which an import reads back the same. Images and help quizzes are
// not in it. It is for admins only.
func (c *Core) ExportQuestionsCSV(sc Scope, f QuestionFilter) ([][]string, error) {
	f.Offset, f.Limit = 0, 200
	var ids []string
	for {
		page, total, err := c.ListQuestions(sc, f)
		if err != nil {
			return nil, err
		}
		if total > MaxExportQuestions {
			return nil, Invalid("These are %d questions; export at most %d at a time. Narrow the list with a filter", total, MaxExportQuestions)
		}
		for _, r := range page {
			ids = append(ids, r.ID)
		}
		if len(page) < f.Limit || len(ids) >= total {
			break
		}
		f.Offset += f.Limit
	}
	var qs []models.Question
	if err := c.q.GetQuestionsByIDs.Select(&qs, pq.Array(ids)); err != nil {
		return nil, err
	}
	byID := make(map[string]*models.Question, len(qs))
	for i := range qs {
		byID[qs[i].ID] = &qs[i]
	}
	out := [][]string{append(append([]string{}, questionCSVColumns...), "category")}
	for _, id := range ids {
		q := byID[id]
		if q == nil {
			continue // deleted while being read
		}
		out = append(out, questionCSVRecord(q))
	}
	what, id := "question", "all"
	if f.Category != "" {
		what, id = "category", f.Category
	}
	c.access(what, "export_questions", id, map[string]any{"questions": len(out) - 1})
	return out, nil
}

// questionCSVRecord is a question as a row of the import template's
// columns, then its category.
func questionCSVRecord(q *models.Question) []string {
	v := map[string]string{
		"question": q.Question, "type": q.Type, "mark": strconv.Itoa(q.Mark), "difficulty": q.Difficulty,
		"help_show": q.HelpShow, "help_type": q.HelpType, "help_text": q.HelpText, "help_link": q.HelpLink,
	}
	if q.Type == models.TypeChoices {
		opts, correct, expl := q.Options(), q.Correct(), q.Explanations()
		var right []string
		for i := range opts {
			n := strconv.Itoa(i + 1)
			v["option_"+n], v["explanation_"+n] = opts[i], expl[i]
			if correct[i] {
				right = append(right, n)
			}
		}
		v["correct"] = strings.Join(right, ",")
	} else {
		for i, p := range q.Possibilities() {
			v["answer_"+strconv.Itoa(i+1)] = p
		}
	}
	row := make([]string, 0, len(questionCSVColumns)+1)
	for _, col := range questionCSVColumns {
		row = append(row, csvCell(v[col]))
	}
	return append(row, csvCell(q.CategoryID))
}
