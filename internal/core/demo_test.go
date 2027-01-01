package core_test

import (
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

func TestDemoExamsImportOnce(t *testing.T) {
	c := setup(t)

	if _, err := c.DemoExams(core.Scope{Partner: "p"}); core.ErrCode(err) != 403 {
		t.Fatalf("partner listing demo exams: %v", err)
	}
	list, err := c.DemoExams(staff)
	noErr(t, err)
	if len(list) != 2 || list[0].Key != "world_capitals_quiz" || list[0].QuestionType != models.TypeMixed ||
		list[0].Questions != 5 || list[0].Bank != 14 || list[1].Questions != 5 || list[0].Imported || list[1].Imported {
		t.Fatalf("demo exams: %+v", list)
	}

	if _, _, err := c.ImportDemoExam(staff, "nope"); core.ErrCode(err) != 404 {
		t.Fatalf("unknown demo exam: %v", err)
	}

	for _, d := range list {
		e, created, err := c.ImportDemoExam(staff, d.Key)
		noErr(t, err)
		// The title is the demo exam's own, without "(Imported)".
		if !created || e.Title != d.Title || e.TotalQuestions != 5 || e.QuestionType != d.QuestionType {
			t.Fatalf("%s: created=%v %+v", d.Key, created, e)
		}
		// A second import adds nothing and returns the same exam.
		again, created, err := c.ImportDemoExam(staff, d.Key)
		noErr(t, err)
		if created || again.ID != e.ID {
			t.Fatalf("%s imported twice: created=%v %s != %s", d.Key, created, again.ID, e.ID)
		}
	}
	exams, err := c.QueryExams(staff, "", 50, core.Live)
	noErr(t, err)
	if len(exams) != 2 {
		t.Fatalf("%d exams after importing both twice", len(exams))
	}
	qs, err := c.CategoryQuestions(staff, "World Capitals")
	noErr(t, err)
	if len(qs) != 14 {
		t.Fatalf("%d questions in World Capitals", len(qs))
	}

	// Still the same exam after it is renamed; importable again once deleted.
	list, err = c.DemoExams(staff)
	noErr(t, err)
	if !list[0].Imported || list[0].Exam == "" || !list[1].Imported {
		t.Fatalf("not marked imported: %+v", list)
	}
	title := "Capitals, renamed"
	_, err = c.SaveExam(staff, list[0].Exam, core.ExamInput{Title: &title})
	noErr(t, err)
	if _, created, err := c.ImportDemoExam(staff, list[0].Key); err != nil || created {
		t.Fatalf("renamed demo exam imported again: %v %v", created, err)
	}
	list, err = c.DemoExams(staff)
	noErr(t, err)
	if list[0].ExamTitle != title {
		t.Fatalf("exam title: %q", list[0].ExamTitle)
	}
	noErr(t, c.DeleteExam(staff, list[0].Exam))
	if _, created, err := c.ImportDemoExam(staff, list[0].Key); err != nil || !created {
		t.Fatalf("import after delete: %v %v", created, err)
	}
}

func TestDemoQuizzesImportOnce(t *testing.T) {
	c := setup(t)

	if _, err := c.DemoQuizzes(core.Scope{Partner: "p"}); core.ErrCode(err) != 403 {
		t.Fatalf("partner listing demo quizzes: %v", err)
	}
	list, err := c.DemoQuizzes(staff)
	noErr(t, err)
	if len(list) != 2 || list[0].QuizMode != core.QuizSimple || list[0].Questions != 5 ||
		list[1].QuizMode != core.QuizKahoot || list[1].Questions != 11 || list[0].Imported || list[1].Imported {
		t.Fatalf("demo quizzes: %+v", list)
	}
	if _, _, _, err := c.ImportDemoQuiz(staff, "world_capitals_quiz"); core.ErrCode(err) != 404 {
		t.Fatalf("an exam's key as a quiz: %v", err)
	}

	for _, d := range list {
		id, title, created, err := c.ImportDemoQuiz(staff, d.Key)
		noErr(t, err)
		if !created || title != d.Title {
			t.Fatalf("%s: created=%v %q", d.Key, created, title)
		}
		q, err := c.GetQuiz(staff, id)
		noErr(t, err)
		// A draft with a PIN of its own, one right answer per question.
		if q.QuizMode != d.QuizMode || q.Status != core.QuizDraft || len(q.PinCode) != 6 || len(q.Questions) != d.Questions {
			t.Fatalf("%s: %+v", d.Key, q)
		}
		again, _, created, err := c.ImportDemoQuiz(staff, d.Key)
		noErr(t, err)
		if created || again != id {
			t.Fatalf("%s imported twice: created=%v %s != %s", d.Key, created, again, id)
		}
		// It can be published as it is.
		pub := core.QuizPublished
		_, err = c.SaveQuiz(staff, core.QuizInput{Name: id, Status: &pub})
		noErr(t, err)
		// A copy is an ordinary quiz and does not stand in for the import.
		_, err = c.DuplicateQuiz(staff, id)
		noErr(t, err)
	}
	all, err := c.Quizzes(staff, core.WithArchived)
	noErr(t, err)
	if len(all) != 4 {
		t.Fatalf("%d quizzes after importing both twice and copying each", len(all))
	}
	list, err = c.DemoQuizzes(staff)
	noErr(t, err)
	if !list[0].Imported || !list[1].Imported || list[1].Quiz == "" {
		t.Fatalf("not marked imported: %+v", list)
	}
}

func TestDemoTrainingImportOnce(t *testing.T) {
	c := setup(t)

	if _, err := c.DemoTrainings(core.Scope{Partner: "p"}); core.ErrCode(err) != 403 {
		t.Fatalf("partner listing demo trainings: %v", err)
	}
	list, err := c.DemoTrainings(staff)
	noErr(t, err)
	if len(list) != 1 || list[0].Key != "training_infosec" || list[0].Slides != 7 || list[0].Questions != 7 || list[0].Imported {
		t.Fatalf("demo trainings: %+v", list)
	}
	if _, _, _, err := c.ImportDemoTraining(staff, "quiz_simple"); core.ErrCode(err) != 404 {
		t.Fatalf("a quiz's key as a training: %v", err)
	}

	id, title, created, err := c.ImportDemoTraining(staff, "training_infosec")
	noErr(t, err)
	if !created || title != "Information security essentials" {
		t.Fatalf("created=%v %q", created, title)
	}
	tr, err := c.GetTraining(staff, id)
	noErr(t, err)
	// A draft of no team, every slide complete, the last one to acknowledge.
	if tr.Status != core.TrainingDraft || tr.TeamID != nil || len(tr.Slides) != 7 || tr.Slides[6].Kind != core.SlideAcknowledge {
		t.Fatalf("imported: %+v", tr)
	}
	again, _, created, err := c.ImportDemoTraining(staff, "training_infosec")
	noErr(t, err)
	if created || again != id {
		t.Fatalf("imported twice: created=%v %s != %s", created, again, id)
	}
	// It can be published as it is; a copy does not stand in for the import.
	pub := core.TrainingPublished
	_, err = c.SaveTraining(staff, core.TrainingInput{Name: id, Status: &pub})
	noErr(t, err)
	_, err = c.DuplicateTraining(staff, id)
	noErr(t, err)
	list, err = c.DemoTrainings(staff)
	noErr(t, err)
	if !list[0].Imported || list[0].Training != id {
		t.Fatalf("not marked imported: %+v", list)
	}
}
