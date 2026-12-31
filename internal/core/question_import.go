package core

import (
	"encoding/csv"
	"io"
	"sort"
	"strconv"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// MaxImportQuestionRows bounds one question CSV.
const MaxImportQuestionRows = 2000

// maxQuestionImportFailures is how many bad rows an import lists.
const maxQuestionImportFailures = 200

// questionCSVColumns are the columns a question CSV may have. Only
// "question" is required.
var questionCSVColumns = []string{
	"question", "type", "mark", "difficulty",
	"option_1", "option_2", "option_3", "option_4", "correct",
	"explanation_1", "explanation_2", "explanation_3", "explanation_4",
	"answer_1", "answer_2", "answer_3", "answer_4",
	"help_show", "help_type", "help_text", "help_link",
}

// QuestionImportFailure is a row of a question CSV that cannot be saved.
type QuestionImportFailure struct {
	Line     int    `json:"line"`
	Question string `json:"question"`
	Error    string `json:"error"`
}

// QuestionImportResult reports a question CSV import. When any row fails
// nothing is saved, so the corrected file can be imported again as a whole
// without duplicating the rows that were fine.
type QuestionImportResult struct {
	Rows     int                     `json:"rows"`
	Created  int                     `json:"created"`
	Failed   int                     `json:"failed"`
	Failures []QuestionImportFailure `json:"failures"`
}

// questionRow is one row of a question CSV.
type questionRow struct {
	Line  int
	Input QuestionInput
	Err   string // a fault found while reading the row
}

// pick returns the allowed value that s names, case and spacing ignored.
func pick(s string, allowed ...string) (string, bool) {
	k := strings.Join(strings.Fields(strings.ToLower(s)), " ")
	for _, a := range allowed {
		if strings.ToLower(a) == k {
			return a, true
		}
	}
	return "", false
}

// uncell undoes csvCell: an export quotes a cell a spreadsheet would read
// as a formula with a leading ', which an import takes off again.
func uncell(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@", rune(s[1])) {
		return s[1:]
	}
	return s
}

// parseQuestionCSV reads a question list. The first row names the columns.
func parseQuestionCSV(text, category string) ([]questionRow, error) {
	rd := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	rd.FieldsPerRecord = -1
	rd.TrimLeadingSpace = true
	// An export's last column, the category, is ignored: every row goes
	// into the category the import is for.
	known := map[string]bool{"category": true}
	for _, c := range questionCSVColumns {
		known[c] = true
	}
	var (
		col  map[string]int
		rows []questionRow
	)
	for {
		rec, err := rd.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, Invalid("The file is not valid CSV: %v", err)
		}
		if col == nil {
			col = map[string]int{}
			var unknown []string
			for i, h := range rec {
				h = strings.ToLower(strings.TrimSpace(h))
				if h == "" {
					continue
				}
				if !known[h] {
					unknown = append(unknown, h)
				}
				col[h] = i
			}
			if _, ok := col["question"]; !ok {
				return nil, Invalid("The first row must name the columns, and one must be \"question\". Download the template to see them all")
			}
			if len(unknown) > 0 {
				sort.Strings(unknown)
				return nil, Invalid("Unknown columns: %s. Download the template to see the columns", strings.Join(unknown, ", "))
			}
			continue
		}
		cell := func(name string) string {
			if i, ok := col[name]; ok && i < len(rec) {
				return uncell(strings.TrimSpace(rec[i]))
			}
			return ""
		}
		// A row with nothing in it (a spreadsheet's trailing commas) is skipped.
		empty := true
		for _, v := range rec {
			if strings.TrimSpace(v) != "" {
				empty = false
				break
			}
		}
		if empty {
			continue
		}
		if len(rows) == MaxImportQuestionRows {
			return nil, Invalid("Import at most %d questions at a time", MaxImportQuestionRows)
		}
		line, _ := rd.FieldPos(0)
		rows = append(rows, questionCSVRow(line, category, cell))
	}
	if len(rows) == 0 {
		return nil, Invalid("The file needs a header row and at least one question")
	}
	return rows, nil
}

// questionCSVRow turns one CSV row into a question input.
func questionCSVRow(line int, category string, cell func(string) string) questionRow {
	r := questionRow{Line: line}
	text := cell("question")
	in := QuestionInput{Question: &text, Category: category, Type: models.TypeChoices}
	r.Input = in
	fail := func(msg string) questionRow { r.Err = msg; return r }

	if t := cell("type"); t != "" {
		v, ok := pick(t, models.TypeChoices, models.TypeUserInput)
		if !ok {
			return fail("type must be Choices or User Input")
		}
		in.Type = v
	}
	if m := cell("mark"); m != "" {
		n, err := strconv.Atoi(m)
		if err != nil {
			return fail("mark must be a whole number")
		}
		v := FlexInt(n)
		in.Mark = &v
	}
	if d := cell("difficulty"); d != "" {
		v, ok := pick(d, "Simple", "Medium", "Hard")
		if !ok {
			return fail("difficulty must be Simple, Medium or Hard")
		}
		in.Difficulty = &v
	}
	if h := cell("help_show"); h != "" {
		v, ok := pick(h, "Do not show", "Before question", "After wrong answer", "After any answer")
		if !ok {
			return fail("help_show must be Do not show, Before question, After wrong answer or After any answer")
		}
		in.HelpShow = &v
	}
	if h := cell("help_type"); h != "" {
		v, ok := pick(h, "Text", "YouTube Video", "Google Slides")
		if !ok {
			return fail("help_type must be Text, YouTube Video or Google Slides")
		}
		in.HelpType = &v
	}
	helpText, helpLink := cell("help_text"), cell("help_link")
	in.HelpText, in.HelpLink = &helpText, &helpLink

	if in.Type == models.TypeChoices {
		in.Options = make([]QuestionOption, 4)
		for i := range in.Options {
			n := strconv.Itoa(i + 1)
			in.Options[i] = QuestionOption{Text: cell("option_" + n), Explanation: cell("explanation_" + n)}
		}
		// correct names the right options: 1-4 or A-D, several separated by
		// commas, spaces, ; or |.
		for _, f := range strings.FieldsFunc(cell("correct"), func(r rune) bool {
			return r == ',' || r == ' ' || r == ';' || r == '|'
		}) {
			i := -1
			if n, err := strconv.Atoi(f); err == nil {
				i = n - 1
			} else if len(f) == 1 {
				i = int(strings.ToUpper(f)[0]) - 'A'
			}
			if i < 0 || i > 3 {
				return fail("correct must name options 1 to 4 (or A to D), such as 2 or 1,3")
			}
			in.Options[i].IsCorrect = true
		}
	} else {
		for i := 1; i <= 4; i++ {
			if a := cell("answer_" + strconv.Itoa(i)); a != "" {
				in.PossibleAnswers = append(in.PossibleAnswers, a)
			}
		}
		if len(in.PossibleAnswers) == 0 {
			in.PossibleAnswers = []string{}
		}
	}
	r.Input = in
	return r
}

// ImportQuestionsCSV adds the questions of a CSV file to a category the
// caller may change. Every row is checked first; if any is wrong, none is
// saved and the result lists the rows to fix. Otherwise all are saved
// together.
//
// Every attempt on a category the caller may change is recorded in the
// import history, saved or not.
func (c *Core) ImportQuestionsCSV(sc Scope, category, text, filename string) (*QuestionImportResult, error) {
	if _, err := c.GetCategory(sc, category); err != nil {
		return nil, err
	}
	res, err := c.importQuestionsCSV(sc, category, text)
	switch {
	case err != nil:
		c.recordImport(sc, models.ImportQuestions, category, filename, 0, 0, nil, 0, err)
	default:
		c.recordImport(sc, models.ImportQuestions, category, filename, res.Rows, res.Created, res.Failures, res.Failed, nil)
	}
	return res, err
}

func (c *Core) importQuestionsCSV(sc Scope, category, text string) (*QuestionImportResult, error) {
	rows, err := parseQuestionCSV(text, category)
	if err != nil {
		return nil, err
	}
	res := &QuestionImportResult{Rows: len(rows), Failures: []QuestionImportFailure{}}
	type built struct {
		q    *models.Question
		quiz []models.HelpQuiz
	}
	ok := make([]built, 0, len(rows))
	for _, r := range rows {
		msg := r.Err
		if msg == "" {
			q, quiz, err := newQuestion(sc, r.Input)
			if err == nil {
				ok = append(ok, built{q, quiz})
				continue
			}
			msg = err.Error()
		}
		res.Failed++
		if len(res.Failures) < maxQuestionImportFailures {
			preview := []rune(*r.Input.Question)
			if len(preview) > 80 {
				preview = preview[:80]
			}
			res.Failures = append(res.Failures, QuestionImportFailure{Line: r.Line, Question: string(preview), Error: msg})
		}
	}
	if res.Failed > 0 {
		return res, nil
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	ids := make([]string, len(ok))
	for i, b := range ok {
		if _, err := tx.NamedStmt(c.q.InsertQuestion).Exec(b.q); err != nil {
			return nil, err
		}
		if err := c.replaceHelpQuiz(tx, b.q.ID, b.quiz); err != nil {
			return nil, err
		}
		ids[i] = b.q.ID
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	res.Created = len(ok)
	c.event("category", "import_questions", category, map[string]any{"created": res.Created, "questions": idList(ids)})
	return res, nil
}
