package ops

import (
	"strconv"

	"github.com/lebmatter/invigil/internal/core"
)

// Question categories, questions and exams.

type searchArgs struct {
	Search string `json:"search" desc:"Text to look for; empty lists everything" max:"100"`
	Limit  int    `json:"limit" desc:"Most rows to return (default 50)" min:"0" max:"200"`
}

type categoryArgs struct {
	Category string `json:"category" desc:"The category's id (its title)" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
}

func (a categoryArgs) target() string { return a.Category }

type idArgs struct {
	ID string `json:"id" desc:"The record's id" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
}

func (a idArgs) target() string { return a.ID }

type examArgs struct {
	Exam string `json:"exam" desc:"The exam's id (its slug, from list_exams)" req:"1" max:"140" pattern:"^[^\\x00-\\x1f\\x7f]+$"`
}

func (a examArgs) target() string { return a.Exam }

type optionArgs struct {
	Text        string `json:"text" desc:"The option's text (HTML allowed)" req:"1" max:"5000"`
	IsCorrect   bool   `json:"is_correct" desc:"Whether this option is right"`
	Explanation string `json:"explanation" desc:"Why it is right or wrong, shown after the exam" max:"5000"`
}

// questionFields are the editable fields of a question. Images, help
// quizzes and help links are left to the studio.
type questionFields struct {
	Question        *string      `json:"question" desc:"The question (HTML allowed; scripts are removed)" max:"20000"`
	Type            *string      `json:"type" desc:"Choices (options) or User Input (typed answer)" enum:"Choices|User Input"`
	Mark            *int         `json:"mark" desc:"Marks for a right answer" min:"1" max:"100"`
	Difficulty      *string      `json:"difficulty" enum:"Simple|Medium|Hard"`
	Options         []optionArgs `json:"options" desc:"For Choices: two to four options, at least one right" max:"4"`
	PossibleAnswers []string     `json:"possible_answers" desc:"For User Input: up to four reference answers for the evaluator" max:"4" itemmax:"5000"`
	HelpText        *string      `json:"help_text" desc:"Help shown with the question in training mode" max:"20000"`
}

func (f questionFields) input() core.QuestionInput {
	in := core.QuestionInput{Question: f.Question, Difficulty: f.Difficulty, PossibleAnswers: f.PossibleAnswers, HelpText: f.HelpText}
	if f.Type != nil {
		in.Type = *f.Type
	}
	if f.Mark != nil {
		m := core.FlexInt(*f.Mark)
		in.Mark = &m
	}
	for _, o := range f.Options {
		in.Options = append(in.Options, core.QuestionOption{Text: o.Text, IsCorrect: core.FlexBool(o.IsCorrect), Explanation: o.Explanation})
	}
	return in
}

type newQuestionArgs struct {
	Category string `json:"category" desc:"The category's id (its title)" req:"1" max:"140"`
	questionFields
}

type createQuestionsArgs struct {
	Questions []newQuestionArgs `json:"questions" desc:"The questions to add" req:"1" max:"50"`
}

func (a createQuestionsArgs) target() string {
	if len(a.Questions) > 0 {
		return a.Questions[0].Category
	}
	return ""
}

type updateQuestionArgs struct {
	ID string `json:"id" desc:"The question's id" req:"1" max:"140"`
	questionFields
}

func (a updateQuestionArgs) target() string { return a.ID }

type readingTimeArgs struct {
	Category string `json:"category" desc:"The category's id (its title)" req:"1" max:"140"`
	Seconds  int    `json:"seconds" desc:"Least time on a question's help text in training mode" min:"0" max:"3600"`
}

func (a readingTimeArgs) target() string { return a.Category }

func questionTools() []*Op {
	return []*Op{
		tool("list_categories", "List question categories", core.PermQuestionsRead, read,
			"The team's question categories, with their question counts.",
			func(x *Ctx, in *searchArgs) (any, error) {
				return x.core.QueryCategories(x.scope, in.Search, limit(in.Limit, 50, 200), core.Live)
			}),
		tool("list_questions", "List a category's questions", core.PermQuestionsRead, read,
			"Every question of one category, with its options, right answers and explanations.",
			func(x *Ctx, in *categoryArgs) (any, error) {
				return x.core.CategoryQuestions(x.scope, in.Category)
			}),
		tool("get_question", "Get a question", core.PermQuestionsRead, read,
			"One question by id.",
			func(x *Ctx, in *idArgs) (any, error) {
				return x.core.ViewQuestion(x.scope, in.ID)
			}),
		tool("question_breakdown", "Count questions", core.PermQuestionsRead, read,
			"How many questions the team has per category, type and mark: what an exam can draw.",
			func(x *Ctx, _ *none) (any, error) {
				return x.core.QuestionBreakdown(x.scope)
			}),

		tool("create_category", "Create a question category", core.PermQuestionsWrite, write,
			"Adds a question category to the team. Its title is its id.",
			func(x *Ctx, in *categoryArgs) (any, error) {
				return x.core.CreateCategory(x.scope, in.Category, nil)
			}),
		tool("create_questions", "Add questions", core.PermQuestionsWrite, write,
			"Adds up to 50 questions to the team's categories. Each needs category, question and type; "+
				"a Choices question needs two to four options with at least one right. Reports how many were "+
				"created and why any failed.",
			func(x *Ctx, in *createQuestionsArgs) (any, error) {
				ins := make([]core.QuestionInput, len(in.Questions))
				for i, q := range in.Questions {
					if q.Question == nil || q.Type == nil {
						return nil, ArgError{"questions[" + strconv.Itoa(i) + "] needs question and type"}
					}
					ins[i] = q.input()
					ins[i].Category = q.Category
				}
				return x.core.CreateQuestions(x.scope, ins), nil
			}),
		tool("update_question", "Edit a question", core.PermQuestionsWrite, idempotent,
			"Changes the fields given of one question; the others stay. Options, when given, replace all of them.",
			func(x *Ctx, in *updateQuestionArgs) (any, error) {
				return x.core.UpdateQuestion(x.scope, in.ID, in.input())
			}),
		tool("set_reading_time", "Set a category's reading time", core.PermQuestionsWrite, idempotent,
			"Sets the least time, in seconds, a candidate spends on help text in training mode.",
			func(x *Ctx, in *readingTimeArgs) (any, error) {
				if err := x.core.SetCategoryReadingTime(x.scope, in.Category, in.Seconds); err != nil {
					return nil, err
				}
				return map[string]any{"category": in.Category, "seconds": in.Seconds}, nil
			}),
	}
}

type selectionArgs struct {
	Category        string `json:"question_category" desc:"A category's id" req:"1" max:"140"`
	NoOfQuestions   int    `json:"no_of_questions" desc:"How many questions to draw from it" min:"1" max:"500"`
	MarkPerQuestion int    `json:"mark_per_question" desc:"Draw only questions of this mark" min:"1" max:"100"`
}

// examFields are the exam settings an agent may set. Publishing, payment,
// certificates, partners, teams and proctoring are left to the studio.
type examFields struct {
	Title              *string         `json:"title" max:"140"`
	Description        *string         `json:"description" desc:"HTML allowed" max:"20000"`
	Instructions       *string         `json:"instructions" desc:"HTML allowed" max:"20000"`
	ExamMode           *string         `json:"exam_mode" desc:"Exam, or Training (unscored practice with help text)" enum:"Exam|Training"`
	QuestionType       *string         `json:"question_type" enum:"Choices|User Input|Mixed"`
	Duration           *int            `json:"duration" desc:"Minutes" min:"1" max:"1440"`
	PassPercentage     *float64        `json:"pass_percentage" min:"0" max:"100"`
	RandomizeQuestions *bool           `json:"randomize_questions"`
	QuestionSubset     *int            `json:"question_subset" desc:"With randomize_questions, how many questions each candidate gets, the same number from each category; 0 = all. Every question must carry the same mark" min:"0" max:"10000"`
	ShowResult         *string         `json:"show_result" enum:"After Schedule Completion|After Exam Submission|Do Not Show Score"`
	AllowAnswerReview  *bool           `json:"allow_answer_review" desc:"Once their score is shown, candidates can open their paper and see each question with their answer, the correct one and the mark"`
	MaxWarningCount    *int            `json:"max_warning_count" desc:"Warnings before the attempt is ended" min:"1" max:"100"`
	SelectQuestions    []selectionArgs `json:"select_questions" desc:"Where the paper's questions are drawn from; replaces the whole table" max:"50"`
}

type saveExamArgs struct {
	Exam string `json:"exam" desc:"The exam's id to edit; leave out to create an exam" max:"140"`
	examFields
}

func (a saveExamArgs) target() string { return a.Exam }

func (f examFields) input() core.ExamInput {
	in := core.ExamInput{Title: f.Title, Description: f.Description, Instructions: f.Instructions,
		ExamMode: f.ExamMode, QuestionType: f.QuestionType, ShowResult: f.ShowResult}
	if f.Duration != nil {
		v := core.FlexInt(*f.Duration)
		in.Duration = &v
	}
	if f.PassPercentage != nil {
		v := core.FlexFloat(*f.PassPercentage)
		in.PassPercentage = &v
	}
	if f.RandomizeQuestions != nil {
		v := core.FlexBool(*f.RandomizeQuestions)
		in.RandomizeQuestions = &v
	}
	if f.AllowAnswerReview != nil {
		v := core.FlexBool(*f.AllowAnswerReview)
		in.AllowAnswerReview = &v
	}
	if f.QuestionSubset != nil {
		v := core.FlexInt(*f.QuestionSubset)
		in.QuestionSubset = &v
	}
	if f.MaxWarningCount != nil {
		v := core.FlexInt(*f.MaxWarningCount)
		in.MaxWarningCount = &v
	}
	if f.SelectQuestions != nil {
		rows := make([]core.CategorySettingInput, len(f.SelectQuestions))
		for i, r := range f.SelectQuestions {
			rows[i] = core.CategorySettingInput{QuestionCategory: r.Category,
				NoOfQuestions: core.FlexInt(r.NoOfQuestions), MarkPerQuestion: core.FlexInt(r.MarkPerQuestion)}
		}
		in.SelectQuestions = &rows
	}
	return in
}

func examTools() []*Op {
	return []*Op{
		tool("list_exams", "List exams", core.PermExamsRead, read,
			"The team's exams. Search matches the title.",
			func(x *Ctx, in *searchArgs) (any, error) {
				return x.core.QueryExams(x.scope, in.Search, limit(in.Limit, 50, 200), core.Live)
			}),
		tool("get_exam", "Get an exam", core.PermExamsRead, read,
			"One exam's settings and its question selection table.",
			func(x *Ctx, in *examArgs) (any, error) {
				return x.core.ViewExam(x.scope, in.Exam)
			}),
		tool("get_exam_questions", "List an exam's questions", core.PermExamsRead, read,
			"The questions an exam's paper is drawn from.",
			func(x *Ctx, in *examArgs) (any, error) {
				return x.core.ExamQuestions(x.scope, in.Exam)
			}),

		tool("save_exam", "Create or edit an exam", core.PermExamsWrite, write,
			"Creates an exam in the team (leave exam out; title, duration and question_type are then needed) "+
				"or changes the fields given of one. Publishing, payment, certificates and proctoring stay in the studio.",
			func(x *Ctx, in *saveExamArgs) (any, error) {
				if in.Exam == "" && (in.Title == nil || in.Duration == nil || in.QuestionType == nil) {
					return nil, ArgError{"A new exam needs title, duration and question_type"}
				}
				return x.core.SaveExam(x.scope, in.Exam, in.input())
			}),
		tool("duplicate_exam", "Duplicate an exam", core.PermExamsWrite, write,
			"Copies an exam, settings and question selection, into a new draft exam of the team.",
			func(x *Ctx, in *examArgs) (any, error) {
				return x.core.DuplicateExam(x.scope, in.Exam)
			}),
	}
}
