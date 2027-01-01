package core_test

import (
	"context"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
)

// tq is a single-answer slide quiz question whose right answer is option
// right.
func tq(text string, right int) core.TrainingQuiz {
	q := core.TrainingQuiz{Question: text, Option1: "one", Option2: "two", Option3: "three"}
	q.IsCorrect1, q.IsCorrect2, q.IsCorrect3 = right == 1, right == 2, right == 3
	return q
}

func textSlide(title, body string, quiz ...core.TrainingQuiz) core.TrainingSlide {
	return core.TrainingSlide{Title: title, Kind: core.SlideText, Body: body, Quiz: quiz}
}

// mkTraining saves a published training of a text slide with a quiz, a
// video and a statement to acknowledge.
func mkTraining(t *testing.T, c *core.Core, sc core.Scope, title string, tweak func(*core.TrainingInput)) *core.Training {
	t.Helper()
	slides := []core.TrainingSlide{
		textSlide("Why", "<p>Because.</p>", tq("Why?", 2)),
		{Title: "Watch", Kind: core.SlideYouTube, YouTubeURL: "https://youtu.be/dQw4w9WgXcQ"},
		{Title: "Agree", Kind: core.SlideAcknowledge, Body: "<p>I will behave.</p>"},
	}
	in := core.TrainingInput{Title: sp(title), Status: sp(core.TrainingPublished), Slides: &slides}
	if tweak != nil {
		tweak(&in)
	}
	tr, err := c.SaveTraining(sc, in)
	noErr(t, err)
	return tr
}

func TestSaveTraining(t *testing.T) {
	c := setup(t)

	tr, err := c.SaveTraining(staff, core.TrainingInput{Title: sp("  Code   of conduct ")})
	noErr(t, err)
	if tr.ID != "code-of-conduct" || tr.Title != "Code of conduct" || tr.Status != core.TrainingDraft ||
		tr.QuizGate != core.GateCorrect || !tr.Sequential || len(tr.ShortUUID) != 8 || tr.TeamID != nil ||
		len(tr.Slides) != 0 || tr.Access != "manage" {
		t.Fatalf("new training: %+v", tr)
	}
	again, err := c.SaveTraining(staff, core.TrainingInput{Title: sp("Code of conduct")})
	noErr(t, err)
	if again.ID != "code-of-conduct-2" {
		t.Fatalf("second id %s", again.ID)
	}

	// A draft may hold incomplete slides; publishing needs them complete.
	slides := []core.TrainingSlide{textSlide("", ""), {Kind: core.SlideYouTube}, {Kind: core.SlidePDF}, {Kind: core.SlideAcknowledge}}
	tr, err = c.SaveTraining(staff, core.TrainingInput{Name: tr.ID, Slides: &slides})
	noErr(t, err)
	if tr.TotalSlides != 4 || len(tr.Slides) != 4 {
		t.Fatalf("draft slides: %+v", tr.Slides)
	}
	_, err = c.SaveTraining(staff, core.TrainingInput{Name: tr.ID, Status: sp(core.TrainingPublished)})
	wantCode(t, err, 400)

	bad := func(name string, in core.TrainingInput) {
		t.Helper()
		if _, err := c.SaveTraining(staff, in); core.ErrCode(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	with := func(s ...core.TrainingSlide) *[]core.TrainingSlide { return &s }
	two := tq("q", 1)
	two.IsCorrect2 = true
	empty := core.TrainingQuiz{Question: "q", Option1: "a", Option2: "b", IsCorrect3: true}
	gap := core.TrainingQuiz{Question: "q", Option1: "a", Option2: "b", Option4: "d", IsCorrect1: true}
	six := []core.TrainingQuiz{tq("1", 1), tq("2", 1), tq("3", 1), tq("4", 1), tq("5", 1), tq("6", 1)}
	bad("no title", core.TrainingInput{Title: sp(" ")})
	bad("status", core.TrainingInput{Title: sp("x"), Status: sp("Live")})
	bad("gate", core.TrainingInput{Title: sp("x"), QuizGate: sp("Never")})
	bad("image", core.TrainingInput{Title: sp("x"), Image: sp("https://elsewhere.example.com/a.png")})
	bad("minutes", core.TrainingInput{Title: sp("x"), EstimatedMinutes: fi(-1)})
	bad("validity", core.TrainingInput{Title: sp("x"), ValidForDays: fi(4000)})
	bad("published empty", core.TrainingInput{Title: sp("x"), Status: sp(core.TrainingPublished)})
	bad("kind", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: "Poll"})})
	bad("youtube link", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlideYouTube, YouTubeURL: "https://vimeo.com/1"})})
	bad("youtube id", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlideYouTube, YouTubeID: "<script>"})})
	bad("pdf name", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlidePDF, PDFFile: "../etc/passwd", PDFPages: []string{"x"}})})
	bad("pdf unknown", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlidePDF,
		PDFFile: "tpAAAAAAAAAAAAAAAAAAAA.pdf", PDFPages: []string{"tpBBBBBBBBBBBBBBBBBBBB.jpg"}})})
	bad("pdf no pages", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlidePDF, PDFFile: "tpAAAAAAAAAAAAAAAAAAAA.pdf"})})
	bad("min seconds", core.TrainingInput{Title: sp("x"), Slides: with(core.TrainingSlide{Kind: core.SlideText, MinSeconds: 4000})})
	bad("quiz no answer", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", tq("q", 0)))})
	bad("quiz two answers", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", two))})
	bad("quiz empty answer", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", empty))})
	bad("quiz gap", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", gap))})
	bad("quiz too long", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", six...))})
	bad("quiz no text", core.TrainingInput{Title: sp("x"), Slides: with(textSlide("", "t", tq(" ", 1)))})

	// Several right answers are fine when the question allows them.
	two.Multiple = true
	_, err = c.SaveTraining(staff, core.TrainingInput{Title: sp("multi"), Slides: with(textSlide("", "t", two))})
	noErr(t, err)

	// Slide text is sanitised, the video link read into its id, and fields
	// of other kinds dropped.
	pub := mkTraining(t, c, staff, "Safety", func(in *core.TrainingInput) {
		(*in.Slides)[0].Body = `<p onclick="x()">Hi<script>alert(1)</script></p>`
		(*in.Slides)[0].YouTubeID = "dQw4w9WgXcQ"
	})
	if s := pub.Slides[0]; s.Body != "<p>Hi</p>" || s.YouTubeID != "" {
		t.Fatalf("text slide: %+v", s)
	}
	if s := pub.Slides[1]; s.YouTubeID != "dQw4w9WgXcQ" || s.YouTubeURL != "" {
		t.Fatalf("video slide: %+v", s)
	}
	if pub.Status != core.TrainingPublished || pub.TotalSlides != 3 || len(pub.Slides[0].Quiz) != 1 {
		t.Fatalf("published: %+v", pub)
	}
}

func TestTrainingSlideIDs(t *testing.T) {
	c := setup(t)
	a := mkTraining(t, c, staff, "A", nil)
	b := mkTraining(t, c, staff, "B", nil)
	first, video, ack := a.Slides[0], a.Slides[1], a.Slides[2]
	qid := first.Quiz[0].ID
	if first.ID == "" || qid == "" || first.ID == video.ID {
		t.Fatalf("ids: %+v", a.Slides)
	}

	// Reordered and edited: slides and questions keep their ids; one sent
	// without an id is new; a question moved to another slide is new there.
	first.Title = "Why, again"
	first.Quiz[0].Question = "Why, really?"
	moved := first.Quiz[0]
	ack.Quiz = []core.TrainingQuiz{moved}
	fresh := textSlide("New", "<p>n</p>")
	slides := []core.TrainingSlide{video, first, fresh, ack}
	got, err := c.SaveTraining(staff, core.TrainingInput{Name: a.ID, Slides: &slides})
	noErr(t, err)
	if got.Slides[0].ID != video.ID || got.Slides[1].ID != first.ID || got.Slides[3].ID != ack.ID {
		t.Fatalf("reordered: %+v", got.Slides)
	}
	if got.Slides[1].Title != "Why, again" || got.Slides[1].Quiz[0].ID != qid || got.Slides[1].Quiz[0].Question != "Why, really?" {
		t.Fatalf("edited: %+v", got.Slides[1])
	}
	if got.Slides[2].ID == "" || got.Slides[2].ID == first.ID {
		t.Fatalf("new slide id %q", got.Slides[2].ID)
	}
	if q := got.Slides[3].Quiz[0]; q.ID == qid {
		t.Fatalf("a question copied to another slide took over the id")
	}

	// Ids of another training's slides are not taken over.
	bSlide, bQuiz := b.Slides[0].ID, b.Slides[0].Quiz[0].ID
	steal := []core.TrainingSlide{b.Slides[0]}
	steal[0].Quiz = append([]core.TrainingQuiz{}, b.Slides[0].Quiz...)
	got, err = c.SaveTraining(staff, core.TrainingInput{Name: a.ID, Slides: &steal})
	noErr(t, err)
	if got.Slides[0].ID == bSlide || got.Slides[0].Quiz[0].ID == bQuiz {
		t.Fatalf("took over another training's ids")
	}
	bb, err := c.GetTraining(staff, b.ID)
	noErr(t, err)
	if len(bb.Slides) != 3 || bb.Slides[0].Title != "Why" || len(bb.Slides[0].Quiz) != 1 {
		t.Fatalf("other training changed: %+v", bb.Slides)
	}

	// Saving without slides leaves them alone.
	got, err = c.SaveTraining(staff, core.TrainingInput{Name: a.ID, Title: sp("A2")})
	noErr(t, err)
	if len(got.Slides) != 1 || got.Title != "A2" {
		t.Fatalf("settings only: %+v", got)
	}
}

func TestTrainingScope(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	blue := scopeOf(t, c, mkTeam(t, c, "blue"))
	acme := mkPartner(t, c, "Acme")

	mine := mkTraining(t, c, red, "Red onboarding", nil)
	if mine.TeamID == nil || *mine.TeamID != "red" {
		t.Fatalf("team: %v", mine.TeamID)
	}
	open := mkTraining(t, c, staff, "Everyone", nil)

	_, err := c.GetTraining(blue, mine.ID)
	wantCode(t, err, 404)
	_, err = c.SaveTraining(blue, core.TrainingInput{Name: mine.ID, Title: sp("mine now")})
	wantCode(t, err, 404)
	_, err = c.SaveTraining(red, core.TrainingInput{Name: mine.ID, Team: sp("blue")})
	wantCode(t, err, 403)
	_, err = c.SaveTraining(acme, core.TrainingInput{Title: sp("partner")})
	wantCode(t, err, 403)
	_, err = c.Trainings(acme, core.Live)
	wantCode(t, err, 403)

	list, err := c.Trainings(blue, core.Live)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != open.ID {
		t.Fatalf("blue sees %+v", list)
	}
	list, err = c.Trainings(staff, core.Live)
	noErr(t, err)
	if len(list) != 2 {
		t.Fatalf("admin sees %+v", list)
	}

	// Archive, list, delete.
	noErr(t, c.SetArchived(red, core.KindTraining, mine.ID, true))
	list, err = c.Trainings(red, core.Live)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != open.ID {
		t.Fatalf("live after archive: %+v", list)
	}
	list, err = c.Trainings(red, core.OnlyArchived)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != mine.ID || !list[0].Archived {
		t.Fatalf("archived: %+v", list)
	}
	wantCode(t, c.Delete(context.Background(), blue, core.KindTraining, mine.ID), 404)
	noErr(t, c.Delete(context.Background(), red, core.KindTraining, mine.ID))
	_, err = c.GetTraining(staff, mine.ID)
	wantCode(t, err, 404)
}

func TestDuplicateTraining(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	src := mkTraining(t, c, red, "Onboarding", func(in *core.TrainingInput) {
		in.ValidForDays, in.EstimatedMinutes = fi(365), fi(20)
	})
	dup, err := c.DuplicateTraining(red, src.ID)
	noErr(t, err)
	if dup.ID == src.ID || dup.Title != "Onboarding (Copy)" || dup.Status != core.TrainingDraft ||
		dup.ValidForDays != 365 || dup.EstimatedMinutes != 20 || dup.TeamID == nil || *dup.TeamID != "red" ||
		len(dup.Slides) != 3 || dup.ShortUUID == src.ShortUUID {
		t.Fatalf("copy: %+v", dup)
	}
	if dup.Slides[0].ID == src.Slides[0].ID || dup.Slides[0].Quiz[0].ID == src.Slides[0].Quiz[0].ID ||
		dup.Slides[0].Quiz[0].Question != "Why?" || dup.Slides[1].YouTubeID != src.Slides[1].YouTubeID {
		t.Fatalf("copied slides: %+v", dup.Slides)
	}
}
