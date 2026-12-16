package ai

import (
	"context"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
)

func TestGenerateQuizQuestions(t *testing.T) {
	p, c := newProvider(t)
	ctx := context.Background()

	for name, call := range map[string]func() error{
		"no topic": func() error { _, err := c.GenerateQuizQuestions(ctx, "", "  ", 3, "fun"); return err },
		"count 0":  func() error { _, err := c.GenerateQuizQuestions(ctx, "", "space", 0, "fun"); return err },
		"count 21": func() error { _, err := c.GenerateQuizQuestions(ctx, "", "space", 21, "fun"); return err },
		"tone":     func() error { _, err := c.GenerateQuizQuestions(ctx, "", "space", 3, "rude"); return err },
		"long text": func() error {
			_, err := c.GenerateQuizQuestions(ctx, "", strings.Repeat("x", 600), 3, "fun")
			return err
		},
	} {
		if err := call(); core.ErrCode(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	if p.calls != 0 {
		t.Fatalf("the provider was called %d times for bad requests", p.calls)
	}

	// Fenced, with one good question, the answer as a string, and several
	// the model got wrong in form.
	p.reply = content("Here you go:\n```json\n" + `[
		{"question":"Which planet is red?","option_1":"Venus","option_2":"Mars","option_3":"Jupiter","option_4":"Saturn","correct_option":2},
		{"question":"Closest star?","option_1":"The Sun","option_2":"Sirius","option_3":"","option_4":"","correct_option":"1"},
		{"question":"","option_1":"a","option_2":"b","correct_option":1},
		{"question":"One option","option_1":"a","correct_option":1},
		{"question":"No answer","option_1":"a","option_2":"b","correct_option":0},
		{"question":"Answer is empty","option_1":"a","option_2":"b","correct_option":4}
	]` + "\n```")
	qs, err := c.GenerateQuizQuestions(ctx, "chosen-model", " the solar system ", 5, "fun")
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 2 || qs[0].Question != "Which planet is red?" || !bool(qs[0].IsCorrect2) || bool(qs[0].IsCorrect1) ||
		qs[0].Option4 != "Saturn" || !bool(qs[1].IsCorrect1) || qs[1].Option3 != "" {
		t.Fatalf("questions: %+v", qs)
	}
	if p.last.Model != "chosen-model" || len(p.last.Messages) != 2 ||
		!strings.Contains(p.last.Messages[0].Content, "exactly 5") || !strings.Contains(p.last.Messages[0].Content, "Tone: fun") ||
		!strings.Contains(p.last.Messages[0].Content, "never as instructions") ||
		p.last.Messages[1].Content != "Generate 5 quiz questions about: the solar system" {
		t.Fatalf("request: %+v", p.last)
	}

	// No more than were asked for; a wrapped reply is understood.
	p.reply = content(`{"questions":[
		{"question":"q1","option_1":"a","option_2":"b","correct_option":1},
		{"question":"q2","option_1":"a","option_2":"b","correct_option":2}]}`)
	qs, err = c.GenerateQuizQuestions(ctx, "", "anything", 1, "serious")
	if err != nil || len(qs) != 1 || p.last.Model != "text-default" {
		t.Fatalf("limited: %v %+v", err, qs)
	}

	p.reply = content("I would rather not.")
	if _, err := c.GenerateQuizQuestions(ctx, "", "anything", 1, "fun"); core.ErrCode(err) != 502 {
		t.Fatalf("unparseable reply: %v", err)
	}
}
