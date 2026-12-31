package core_test

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

func dataURL(mime string, b []byte) string {
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b)
}

func TestUploads(t *testing.T) {
	c := setup(t)
	u := mkUser(t, c, "up@example.com")

	for name, data := range map[string][]byte{
		"empty": {},
		"html":  []byte("<html><script>alert(1)</script></html>"),
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"text":  []byte("just text"),
		"big":   append(append([]byte{}, testutil.PNG...), make([]byte, core.MaxUploadBytes)...),
	} {
		if _, err := c.SaveUpload(u.ID, data); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}
	if files.Len() != 0 {
		t.Fatal("a rejected upload was stored")
	}

	url, err := c.SaveUpload(u.ID, testutil.PNG)
	noErr(t, err)
	if !strings.HasPrefix(url, "/uploads/") || !strings.HasSuffix(url, ".png") || len(url) != len("/uploads/")+24 {
		t.Fatalf("url = %q", url)
	}
	data, mime, err := c.GetUpload(url)
	noErr(t, err)
	if mime != "image/png" || string(data) != string(testutil.PNG) {
		t.Fatalf("GetUpload = %q, %s", data, mime)
	}
	// By bare name too.
	_, _, err = c.GetUpload(strings.TrimPrefix(url, "/uploads/"))
	noErr(t, err)

	for _, bad := range []string{"", "/uploads/../schema.sql", "/uploads/x.png", "/uploads/" + strings.Repeat("a", 20) + ".exe", "/uploads/" + strings.Repeat("a", 20) + ".png"} {
		if _, _, err := c.GetUpload(bad); core.ErrCode(err) != 404 {
			t.Errorf("GetUpload(%q) = %v, want 404", bad, err)
		}
	}

	types := map[string][]byte{
		"jpg":  []byte("\xff\xd8\xff\xe0 jpeg"),
		"gif":  []byte("GIF89a gif"),
		"webp": []byte("RIFF\x00\x00\x00\x00WEBPVP8 "),
	}
	for ext, b := range types {
		got, err := c.SaveUpload(0, b)
		noErr(t, err)
		if !strings.HasSuffix(got, "."+ext) {
			t.Errorf("%s stored as %s", ext, got)
		}
	}

	noErr(t, c.DeleteUpload(url))
	_, _, err = c.GetUpload(url)
	wantCode(t, err, 404)
	noErr(t, c.DeleteUpload(url))
	noErr(t, c.DeleteUpload("not-ours"))
	if files.Len() != 3 {
		t.Fatalf("%d files left, want 3", files.Len())
	}

	// A storage failure leaves no database row behind.
	files.FailPut = true
	_, err = c.SaveUpload(u.ID, testutil.PNG)
	if err == nil {
		t.Fatal("storage failure not reported")
	}
	var n int
	noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM uploads`))
	if n != 3 {
		t.Fatalf("%d upload rows, want 3", n)
	}

	// Without a store, uploads are refused cleanly.
	off := core.New(tdb.DB, tdb.Queries, core.Opt{})
	_, err = off.SaveUpload(u.ID, testutil.PNG)
	wantCode(t, err, 400)
	_, _, err = off.GetUpload(url)
	wantCode(t, err, 404)
	noErr(t, off.DeleteUpload(url))
}

func TestDecodeImageDataURL(t *testing.T) {
	raw, err := core.DecodeImageDataURL(dataURL("image/png", testutil.PNG))
	noErr(t, err)
	if string(raw) != string(testutil.PNG) {
		t.Fatal("decoded bytes differ")
	}
	bad := map[string]string{
		"not a data url":    "https://example.com/a.png",
		"no comma":          "data:image/png;base64",
		"not base64":        "data:image/png," + string(testutil.PNG),
		"disallowed type":   dataURL("image/svg+xml", []byte("<svg/>")),
		"html":              dataURL("text/html", []byte("<script>")),
		"type mismatch":     dataURL("image/jpeg", testutil.PNG),
		"content not image": dataURL("image/png", []byte("<script>alert(1)</script>")),
		"bad base64":        "data:image/png;base64,@@@@",
		"too big":           "data:image/png;base64," + strings.Repeat("A", core.MaxUploadBytes*2),
	}
	for name, s := range bad {
		if _, err := core.DecodeImageDataURL(s); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}
}

func TestDrafts(t *testing.T) {
	c := setup(t)
	a := mkUser(t, c, "a@example.com")
	b := mkUser(t, c, "b@example.com")

	got, err := c.GetDraft(a.ID, "studio")
	noErr(t, err)
	if got != nil {
		t.Fatalf("draft before saving: %s", got)
	}
	noErr(t, c.SetDraft(a.ID, "studio", json.RawMessage(`{"tab":"exams"}`)))
	noErr(t, c.SetDraft(a.ID, "studio", json.RawMessage(`{"tab":"questions"}`)))
	noErr(t, c.SetDraft(a.ID, "quiz", json.RawMessage(`[1,2]`)))
	got, _ = c.GetDraft(a.ID, "studio")
	var v map[string]string
	noErr(t, json.Unmarshal(got, &v))
	if v["tab"] != "questions" {
		t.Fatalf("draft = %s", got)
	}
	// Drafts are per user and per kind.
	other, _ := c.GetDraft(b.ID, "studio")
	if other != nil {
		t.Fatal("one user's draft is visible to another")
	}
	wantCode(t, c.SetDraft(a.ID, "studio", json.RawMessage(`{broken`)), 400)
	wantCode(t, c.SetDraft(a.ID, "studio", json.RawMessage(`"`+strings.Repeat("x", core.MaxDraftBytes)+`"`)), 400)

	noErr(t, c.ClearDraft(a.ID, "studio"))
	got, _ = c.GetDraft(a.ID, "studio")
	quiz, _ := c.GetDraft(a.ID, "quiz")
	if got != nil || quiz == nil {
		t.Fatal("clearing one kind affected the wrong draft")
	}
}

func TestExportImportRoundTrip(t *testing.T) {
	c := setup(t)
	admin := mkUser(t, c, "admin@example.com", models.RoleAdmin)
	sc, err := core.ScopeFor(admin)
	noErr(t, err)

	mkCategory(t, c, sc, "Net")
	mkCategory(t, c, sc, "Sec")
	img, err := c.SaveUpload(admin.ID, testutil.PNG)
	noErr(t, err)
	hq := []core.HelpQuizInput{{QuizQuestion: "quick?", Choice1: "a", Choice2: "b", Choice3: "c", CorrectChoice: 3}}
	rich := choiceQ("Net", "<p>With image</p>", 2)
	rich.DescriptionImage, rich.Difficulty = &img, sp("Hard")
	rich.Options = []core.QuestionOption{{Text: "yes", IsCorrect: true, Explanation: "because", Image: img}, {Text: "no"}, {Text: "maybe", IsCorrect: true}}
	rich.HelpShow, rich.HelpType, rich.HelpLink, rich.HelpQuiz = sp("Before question"), sp("YouTube Video"), sp("https://youtu.be/dQw4w9WgXcQ"), &hq
	_, err = c.CreateQuestion(sc, rich)
	noErr(t, err)
	fill(t, c, sc, "Net", 3, 2)
	for i := 0; i < 3; i++ {
		_, err := c.CreateQuestion(sc, inputQ("Sec", fmt.Sprintf("explain %d", i), 5))
		noErr(t, err)
	}
	_, err = c.CreatePartner(core.PartnerInput{Name: "Acme"})
	noErr(t, err)

	in := examIn("Finals", row("Net", 3, 2), row("Sec", 2, 5))
	in.QuestionType, in.PassPercentage, in.Image = sp(models.TypeMixed), ff(65), &img
	in.Instructions, in.EnableChat, in.Leaderboard = sp("Be calm"), fb(true), sp("Exam Level")
	in.Partner, in.IsPublic, in.EnablePayment, in.Price = sp("Acme"), fb(true), fb(true), ff(499)
	in.FullscreenExitTerminate, in.MaxFullscreenExits, in.NoFaceTerminate, in.NoFaceSeconds = fb(true), fi(4), fb(false), fi(90)
	src, err := c.SaveExam(sc, "", in)
	noErr(t, err)

	exp, err := c.ExportExam(sc, src.ID)
	noErr(t, err)
	if exp.FormatVersion != "1.0" || len(exp.Categories) != 2 || len(exp.Questions) != 7 || len(exp.SelectQuestions) != 2 {
		t.Fatalf("export shape: v=%s cats=%d qs=%d rows=%d", exp.FormatVersion, len(exp.Categories), len(exp.Questions), len(exp.SelectQuestions))
	}
	if !strings.HasPrefix(exp.Exam.ImageData, "data:image/png;base64,") {
		t.Fatal("exam image not embedded")
	}
	doc, err := json.Marshal(exp)
	noErr(t, err)
	// Tenant links and commercial settings stay behind.
	var raw struct {
		Exam map[string]any `json:"exam"`
	}
	noErr(t, json.Unmarshal(doc, &raw))
	for _, k := range []string{"partner", "price", "enable_payment", "is_public", "certificate_template", "image"} {
		if raw.Exam[k] != nil {
			t.Errorf("export carries %s = %v", k, raw.Exam[k])
		}
	}

	filesBefore := files.Len()
	imp, err := c.ImportExam(sc, doc, "")
	noErr(t, err)
	if imp.Title != "Finals (Imported)" || imp.ID != "finals-imported" || imp.ID == src.ID {
		t.Fatalf("imported identity: %q %q", imp.ID, imp.Title)
	}
	if imp.QuestionType != models.TypeMixed || imp.PassPercentage != 65 || imp.Instructions != "Be calm" || !imp.EnableChat ||
		imp.Leaderboard != "Exam Level" || imp.TotalQuestions != 5 || imp.TotalMarks != 16 || imp.Duration != 60 {
		t.Fatalf("imported settings: %+v", imp)
	}
	if imp.PartnerID != nil || imp.IsPublic || imp.EnablePayment || imp.Price != 0 {
		t.Fatalf("import carried tenant or payment settings: %+v", imp)
	}
	if imp.ProctorRules != src.ProctorRules {
		t.Fatalf("proctoring rules: %+v, want %+v", imp.ProctorRules, src.ProctorRules)
	}
	if imp.Image == "" || imp.Image == src.Image {
		t.Fatalf("exam image not copied: %q", imp.Image)
	}
	// Existing categories are left alone; the import gets its own.
	if imp.SelectQuestions[0].QuestionCategory != "Net (Imported)" || imp.SelectQuestions[1].QuestionCategory != "Sec (Imported)" {
		t.Fatalf("category table: %+v", imp.SelectQuestions)
	}
	orig, _ := c.CategoryQuestions(sc, "Net")
	if len(orig) != 4 {
		t.Fatalf("import added questions to an existing category: %d", len(orig))
	}
	copied, err := c.CategoryQuestions(sc, "Net (Imported)")
	noErr(t, err)
	if len(copied) != 4 {
		t.Fatalf("%d questions imported into Net, want 4", len(copied))
	}
	var r *models.Question
	for i := range copied {
		if strings.Contains(copied[i].Question, "With image") {
			r = &copied[i]
		}
	}
	if r == nil {
		t.Fatal("rich question missing after import")
	}
	if r.Mark != 2 || r.Difficulty != "Hard" || !r.Multiple || r.Option3 != "maybe" || !r.IsCorrect3 || r.Explanation1 != "because" ||
		r.HelpShow != "Before question" || r.HelpType != "YouTube Video" || r.HelpLink != "https://youtu.be/dQw4w9WgXcQ" ||
		len(r.HelpQuiz) != 1 || r.HelpQuiz[0].CorrectChoice != 3 {
		t.Fatalf("rich question lost data: %+v", r)
	}
	if r.DescriptionImage == "" || r.DescriptionImage == img || r.Option1Image == "" {
		t.Fatalf("question images not copied: %q %q", r.DescriptionImage, r.Option1Image)
	}
	data, _, err := c.GetUpload(r.DescriptionImage)
	noErr(t, err)
	if string(data) != string(testutil.PNG) {
		t.Fatal("imported image content differs")
	}
	if files.Len() != filesBefore+3 {
		t.Fatalf("%d new files, want 3 (exam, description, option)", files.Len()-filesBefore)
	}

	// A second import gets fresh names again.
	imp2, err := c.ImportExam(sc, doc, "")
	noErr(t, err)
	if imp2.ID != "finals-imported-2" || imp2.SelectQuestions[0].QuestionCategory != "Net (Imported 2)" {
		t.Fatalf("second import: %q %+v", imp2.ID, imp2.SelectQuestions)
	}

	// Staff only.
	acme := mkPartner(t, c, "Beta")
	_, err = c.ExportExam(acme, src.ID)
	wantCode(t, err, 403)
	_, err = c.ImportExam(acme, doc, "")
	wantCode(t, err, 403)
	_, err = c.ExportExam(sc, "ghost")
	wantCode(t, err, 404)
}

func TestImportExamproFormat(t *testing.T) {
	c := setup(t)
	// The shape exampro writes: 0/1 flags, string numbers, legacy fields.
	doc := `{
	  "format_version": "1.0",
	  "exported_at": "2026-01-01 10:00:00",
	  "exam": {"title": "Legacy", "description": "<p>Old</p><script>x</script>", "instructions": "Go", "duration": 45,
	           "pass_percentage": 40.0, "start_time_type": "Fixed", "flexible_time_ends_in": null,
	           "enable_video_proctoring": 1, "enable_calculator": 0, "enable_chat": 1, "max_warning_count": 5,
	           "show_result": "After Exam Submission", "show_result_after_date": null, "leaderboard": "No Leaderboard",
	           "leaderboard_rows": 10, "question_type": "Choices", "randomize_questions": 1, "evaluation_required": 0,
	           "evaluation_ends_in_days": 2, "enable_certification": 0, "expiry": 0, "certificate_template": "Ghost Template"},
	  "categories": [{"name": "Legacy Cat", "title": "Legacy Cat"}],
	  "select_questions": [{"question_category": "Legacy Cat", "no_of_questions": 2, "mark_per_question": 1}],
	  "questions": [
	    {"question": "<p>Q1</p>", "category": "Legacy Cat", "mark": 1, "type": "Choices",
	     "option_1": "a<img src=x onerror=alert(1)>", "option_2": "b", "option_3": null, "option_4": null,
	     "explanation_1": "<b>why</b><script>alert(2)</script>",
	     "is_correct_1": 1, "is_correct_2": 0, "is_correct_3": 0, "is_correct_4": 0, "multiple": 0,
	     "help_show": "Do not show", "help_text": null,
	     "help_quiz": [{"quiz_question": "hq", "choice_1": "x", "choice_2": "y", "choice_3": null, "correct_choice": "2"}]},
	    {"question": "Q2", "category": "Legacy Cat", "mark": "1", "type": "Choices",
	     "option_1": "a", "option_2": "b", "is_correct_1": 0, "is_correct_2": 1, "help_quiz": []}
	  ]
	}`
	e, err := c.ImportExam(staff, []byte(doc), "")
	noErr(t, err)
	if e.Title != "Legacy (Imported)" || e.Duration != 45 || e.PassPercentage != 40 || !e.EnableVideoProctoring || e.EnableCalculator ||
		e.MaxWarningCount != 5 || e.ShowResult != models.ShowAfterSubmission || !e.RandomizeQuestions || e.TotalQuestions != 2 ||
		e.ProctorRules != models.DefaultProctorRules {
		t.Fatalf("legacy import: %+v", e)
	}
	if strings.Contains(e.Description, "script") || e.CertificateTemplateID != nil {
		t.Fatalf("description not sanitised or template carried: %q %v", e.Description, e.CertificateTemplateID)
	}
	// The category did not exist, so it keeps its name.
	qs, err := c.CategoryQuestions(staff, "Legacy Cat")
	noErr(t, err)
	if len(qs) != 2 {
		t.Fatalf("%d questions", len(qs))
	}
	for _, q := range qs {
		if q.Question == "<p>Q1</p>" && (len(q.HelpQuiz) != 1 || q.HelpQuiz[0].CorrectChoice != 2 || !q.IsCorrect1) {
			t.Fatalf("Q1 wrong: %+v", q)
		}
		// Options and explanations reach the exam page and the studio as HTML.
		for _, f := range []string{q.Option1, q.Option2, q.Explanation1} {
			if strings.Contains(f, "onerror") || strings.Contains(f, "script") {
				t.Fatalf("option or explanation not sanitised: %q", f)
			}
		}
		if q.Question == "<p>Q1</p>" && (!strings.HasPrefix(q.Option1, "a") || q.Explanation1 != "<b>why</b>") {
			t.Fatalf("Q1 text lost: %q %q", q.Option1, q.Explanation1)
		}
	}
}

func TestImportRejectsAndRollsBack(t *testing.T) {
	c := setup(t)
	q := func(cat string) map[string]any {
		return map[string]any{"question": "Q", "category": cat, "mark": 1, "type": "Choices",
			"option_1": "a", "option_2": "b", "is_correct_1": true,
			"description_image_data": dataURL("image/png", testutil.PNG)}
	}
	build := func(mutate func(d map[string]any)) []byte {
		d := map[string]any{
			"format_version":   "1.0",
			"exam":             map[string]any{"title": "T", "duration": 30},
			"categories":       []any{map[string]any{"name": "C"}},
			"select_questions": []any{map[string]any{"question_category": "C", "no_of_questions": 1, "mark_per_question": 1}},
			"questions":        []any{q("C"), q("C")},
		}
		mutate(d)
		b, err := json.Marshal(d)
		noErr(t, err)
		return b
	}

	bad := map[string][]byte{
		"not json":      []byte("{nope"),
		"wrong version": build(func(d map[string]any) { d["format_version"] = "2.0" }),
		"no title":      build(func(d map[string]any) { d["exam"] = map[string]any{"duration": 30} }),
		"no duration":   build(func(d map[string]any) { d["exam"] = map[string]any{"title": "T"} }),
		"question without category": build(func(d map[string]any) {
			d["questions"] = []any{q("")}
		}),
		"invalid question (last)": build(func(d map[string]any) {
			broken := q("C")
			broken["is_correct_1"] = false
			d["questions"] = []any{q("C"), q("C"), broken}
		}),
		"bad question type": build(func(d map[string]any) {
			broken := q("C")
			broken["type"] = "Essay"
			d["questions"] = []any{q("C"), broken}
		}),
		"image is not an image": build(func(d map[string]any) {
			broken := q("C")
			broken["description_image_data"] = dataURL("image/png", []byte("<script>alert(1)</script>"))
			d["questions"] = []any{q("C"), broken}
		}),
		"bad exam image": build(func(d map[string]any) {
			d["exam"] = map[string]any{"title": "T", "duration": 30, "image_data": dataURL("image/svg+xml", []byte("<svg/>"))}
		}),
		"row names a category not in the file": build(func(d map[string]any) {
			d["select_questions"] = []any{map[string]any{"question_category": "Elsewhere", "no_of_questions": 1, "mark_per_question": 1}}
		}),
		"asks for more questions than supplied": build(func(d map[string]any) {
			d["select_questions"] = []any{map[string]any{"question_category": "C", "no_of_questions": 9, "mark_per_question": 1}}
		}),
		"long category name": build(func(d map[string]any) {
			d["questions"] = []any{q(strings.Repeat("c", 121))}
		}),
	}
	for name, doc := range bad {
		if _, err := c.ImportExam(staff, doc, ""); core.ErrCode(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}

	// Nothing may be left behind by a failed import: no rows, no files.
	for _, table := range []string{"exams", "question_categories", "questions", "uploads"} {
		var n int
		noErr(t, tdb.Get(&n, `SELECT COUNT(*) FROM `+table))
		if n != 0 {
			t.Errorf("%d rows left in %s by failed imports", n, table)
		}
	}
	if files.Len() != 0 {
		t.Errorf("%d image files left behind by failed imports", files.Len())
	}

	tooMany := build(func(d map[string]any) {
		qs := make([]any, core.MaxImportQuestions+1)
		for i := range qs {
			qs[i] = map[string]any{"question": "Q", "category": "C"}
		}
		d["questions"] = qs
	})
	_, err := c.ImportExam(staff, tooMany, "")
	wantCode(t, err, 400)

	// The valid document imports.
	_, err = c.ImportExam(staff, build(func(map[string]any) {}), "")
	noErr(t, err)
}
