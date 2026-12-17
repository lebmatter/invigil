package core

import (
	"embed"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// The demo exams come with the program, as exam export documents. An admin
// imports them from the settings page, each one once; the mixed one is also
// the paper of the practice page, which works without any import.

//go:embed demo/*.json
var demoFS embed.FS

// demoKeys lists the demo exams in the order they are shown. The key is
// the file's name and what marks the imported exam (exams.demo_key).
var demoKeys = []string{"world_capitals_quiz", "earth_and_space_quiz"}

// practiceDemoKey is the demo exam the practice page draws from: the one
// with both choice and written questions.
const practiceDemoKey = "world_capitals_quiz"

// practiceReadingSeconds is how long help text stays up on the practice
// page before it can be passed.
const practiceReadingSeconds = 5

// DemoExam describes a built-in demo exam and whether it is imported.
type DemoExam struct {
	Key          string `json:"key"`
	Title        string `json:"title"`
	Description  string `json:"description"`
	QuestionType string `json:"question_type"`
	// Questions is how many questions a paper has; Bank how many come
	// with the exam to draw them from.
	Questions int `json:"questions"`
	Bank      int `json:"bank"`
	Duration  int `json:"duration"`
	// Exam and ExamTitle name the imported exam ("" when not imported).
	// The title may have been changed since.
	Exam      string `json:"exam"`
	ExamTitle string `json:"exam_title"`
	Imported  bool   `json:"imported"`
}

func demoDoc(key string) ([]byte, *ExamExport, error) {
	for _, k := range demoKeys {
		if k != key {
			continue
		}
		raw, err := demoFS.ReadFile("demo/" + key + ".json")
		if err != nil {
			return nil, nil, err
		}
		var doc ExamExport
		if err := json.Unmarshal(raw, &doc); err != nil {
			return nil, nil, fmt.Errorf("demo exam %s: %w", key, err)
		}
		return raw, &doc, nil
	}
	return nil, nil, NotFound("Demo exam")
}

func strOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// DemoExams lists the built-in demo exams (staff only).
func (c *Core) DemoExams(sc Scope) ([]DemoExam, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	var rows []struct {
		ID      string `db:"id"`
		Title   string `db:"title"`
		DemoKey string `db:"demo_key"`
	}
	if err := c.q.QueryDemoExams.Select(&rows); err != nil {
		return nil, err
	}
	out := make([]DemoExam, 0, len(demoKeys))
	for _, key := range demoKeys {
		_, doc, err := demoDoc(key)
		if err != nil {
			return nil, err
		}
		d := DemoExam{
			Key: key, Title: strOr(doc.Exam.Title), Description: strOr(doc.Exam.Description),
			QuestionType: strOr(doc.Exam.QuestionType), Bank: len(doc.Questions),
		}
		if doc.Exam.Duration != nil {
			d.Duration = int(*doc.Exam.Duration)
		}
		for _, r := range doc.SelectQuestions {
			d.Questions += int(r.NoOfQuestions)
		}
		for _, r := range rows {
			if r.DemoKey == key {
				d.Exam, d.ExamTitle, d.Imported = r.ID, r.Title, true
			}
		}
		out = append(out, d)
	}
	return out, nil
}

// ImportDemoExam imports a built-in demo exam with its categories and
// questions (staff only). A demo exam that is already imported is left as
// it is: the existing exam is returned and created is false.
func (c *Core) ImportDemoExam(sc Scope, key string) (e *models.Exam, created bool, err error) {
	if err := sc.requireStaff(); err != nil {
		return nil, false, err
	}
	raw, _, err := demoDoc(key)
	if err != nil {
		return nil, false, err
	}
	existing := func() (*models.Exam, error) {
		list, err := c.DemoExams(sc)
		if err != nil {
			return nil, err
		}
		for _, d := range list {
			if d.Key == key && d.Imported {
				return c.getExam(d.Exam)
			}
		}
		return nil, nil
	}
	if e, err = existing(); err != nil || e != nil {
		return e, false, err
	}
	e, err = c.importExam(sc, raw, key)
	if ErrCode(err) == 409 {
		// Someone imported it at the same moment.
		if e, lerr := existing(); lerr == nil && e != nil {
			return e, false, nil
		}
	}
	if err != nil {
		return nil, false, err
	}
	return e, true, nil
}

// PracticeQuestion is a question of the practice paper. Unlike a real
// paper's question it carries the correct options: the practice page keeps
// the whole run in the browser, and decides there whether help that is
// shown "after a wrong answer" is due.
type PracticeQuestion struct {
	QuestionView
	Correct string `json:"correct"`
}

// PracticePaper is what the practice page works from.
type PracticePaper struct {
	Title     string             `json:"title"`
	Duration  int                `json:"duration"`
	Questions []PracticeQuestion `json:"questions"`
}

// PracticePaper draws a paper from the mixed demo exam, the way an exam
// draws its questions. Nothing about it is stored.
func (c *Core) PracticePaper() (*PracticePaper, error) {
	_, doc, err := demoDoc(practiceDemoKey)
	if err != nil {
		return nil, err
	}
	p := &PracticePaper{Title: strOr(doc.Exam.Title), Duration: 15, Questions: []PracticeQuestion{}}
	if doc.Exam.Duration != nil && *doc.Exam.Duration > 0 {
		p.Duration = int(*doc.Exam.Duration)
	}

	used := map[int]bool{}
	for _, row := range doc.SelectQuestions {
		pool := []int{}
		for i, x := range doc.Questions {
			if !used[i] && strings.TrimSpace(x.Category) == strings.TrimSpace(row.QuestionCategory) && x.Mark == row.MarkPerQuestion {
				pool = append(pool, i)
			}
		}
		n := int(row.NoOfQuestions)
		if len(pool) < n {
			return nil, fmt.Errorf("demo exam %s: not enough questions of mark %d", practiceDemoKey, row.MarkPerQuestion)
		}
		for _, at := range rand.Perm(len(pool))[:n] {
			i := pool[at]
			used[i] = true
			q, err := practiceQuestion(&doc.Questions[i])
			if err != nil {
				return nil, fmt.Errorf("demo exam %s: question %d: %w", practiceDemoKey, i+1, err)
			}
			p.Questions = append(p.Questions, *q)
		}
	}

	// Choice and written questions in one shuffled run.
	mixed := make([]PracticeQuestion, 0, len(p.Questions))
	for n, i := range rand.Perm(len(p.Questions)) {
		q := p.Questions[i]
		q.QsNo, q.Name = n+1, fmt.Sprintf("practice-%d", n+1)
		mixed = append(mixed, q)
	}
	p.Questions = mixed
	return p, nil
}

func practiceQuestion(x *ExportedQuestion) (*PracticeQuestion, error) {
	q := &models.Question{
		Question: SanitizeHTML(x.Question), Type: x.Type, Mark: int(x.Mark),
		Option1: x.Option1, Option2: x.Option2, Option3: x.Option3, Option4: x.Option4,
		IsCorrect1: bool(x.IsCorrect1), IsCorrect2: bool(x.IsCorrect2),
		IsCorrect3: bool(x.IsCorrect3), IsCorrect4: bool(x.IsCorrect4),
		Possibility1: x.Possibility1,
		HelpShow:     x.HelpShow, HelpType: x.HelpType, HelpText: SanitizeHTML(x.HelpText),
	}
	quiz := quizRows(&x.HelpQuiz)
	if err := validateQuestion(q, quiz); err != nil {
		return nil, err
	}
	v := QuestionView{
		Question: q.Question, Type: q.Type,
		Option1: q.Option1, Option2: q.Option2, Option3: q.Option3, Option4: q.Option4,
		Multiple: q.Multiple, HelpShow: q.HelpShow, HelpType: q.HelpType, HelpQuiz: []models.HelpQuiz{},
	}
	if q.HelpShow != "Do not show" {
		v.HelpText, v.HelpQuiz, v.HelpMinimumReadingTime = q.HelpText, quiz, practiceReadingSeconds
	}
	var correct []string
	for i, ok := range q.Correct() {
		if ok {
			correct = append(correct, string(rune('1'+i)))
		}
	}
	return &PracticeQuestion{QuestionView: v, Correct: strings.Join(correct, ",")}, nil
}
