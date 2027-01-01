package core_test

import (
	"bytes"
	"context"
	stdjpeg "image/jpeg"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
)

// pdfSlide uploads a PDF of n pages and returns a slide that shows it.
func pdfSlide(t *testing.T, c *core.Core, sc core.Scope, n int) core.TrainingSlide {
	t.Helper()
	pdf, err := c.SaveTrainingPDF(context.Background(), sc, testutil.PDF(t, n))
	noErr(t, err)
	return core.TrainingSlide{Kind: core.SlidePDF, Title: "Deck", PDFFile: pdf.PDFFile, PDFPages: pdf.Pages}
}

func TestTrainingPDF(t *testing.T) {
	c := setup(t)
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	blue := scopeOf(t, c, mkTeam(t, c, "blue"))
	ctx := context.Background()

	pdf, err := c.SaveTrainingPDF(ctx, red, testutil.PDF(t, 3))
	noErr(t, err)
	if len(pdf.Pages) != 3 || files.Len() != 4 {
		t.Fatalf("pages %v, files %d", pdf.Pages, files.Len())
	}
	page, err := stdjpeg.Decode(bytes.NewReader(files.Files[pdf.Pages[0]]))
	noErr(t, err)
	if page.Bounds().Dx() != 1400 {
		t.Fatalf("page is %d wide", page.Bounds().Dx())
	}
	// Not served as a public upload.
	_, _, err = c.GetUpload(pdf.Pages[0])
	wantCode(t, err, 404)
	_, _, err = c.GetUpload(pdf.PDFFile)
	wantCode(t, err, 404)

	// Its uploader sees a page before it is in a slide; others do not.
	data, ctype, err := c.TrainingFile(red, pdf.Pages[1])
	noErr(t, err)
	if ctype != "image/jpeg" || !bytes.Equal(data, files.Files[pdf.Pages[1]]) {
		t.Fatalf("page: %s", ctype)
	}
	_, _, err = c.TrainingFile(blue, pdf.Pages[1])
	wantCode(t, err, 404)
	_, _, err = c.TrainingFile(red, pdf.PDFFile)
	wantCode(t, err, 404)

	bad := func(name string, b []byte, want int) {
		t.Helper()
		if _, err := c.SaveTrainingPDF(ctx, red, b); core.ErrCode(err) != want {
			t.Errorf("%s: %v", name, err)
		}
	}
	bad("empty", nil, 400)
	bad("not a pdf", testutil.PNG, 400)
	bad("broken", []byte("%PDF-1.7\nnothing here"), 400)
	bad("huge", append([]byte("%PDF-"), make([]byte, core.MaxPDFBytes)...), 400)
	bad("too many pages", testutil.PDF(t, core.MaxPDFPages+1), 400)
	if _, err := c.SaveTrainingPDF(ctx, mkPartner(t, c, "Acme"), testutil.PDF(t, 1)); core.ErrCode(err) != 403 {
		t.Errorf("partner: %v", err)
	}

	// In a slide: the team sees it, publishing works.
	slides := []core.TrainingSlide{{Kind: core.SlidePDF, PDFFile: pdf.PDFFile, PDFPages: pdf.Pages}}
	tr, err := c.SaveTraining(red, core.TrainingInput{Title: sp("Deck"), Status: sp(core.TrainingPublished), Slides: &slides})
	noErr(t, err)
	if len(tr.Slides[0].PDFPages) != 3 {
		t.Fatalf("slide: %+v", tr.Slides[0])
	}
	_, _, err = c.TrainingFile(staff, pdf.Pages[2])
	noErr(t, err)

	// A copy shows the same files; replacing the PDF of the original keeps
	// them while the copy shows them, and deleting the copy drops them.
	dup, err := c.DuplicateTraining(red, tr.ID)
	noErr(t, err)
	fresh := pdfSlide(t, c, red, 1)
	slides = []core.TrainingSlide{fresh}
	_, err = c.SaveTraining(red, core.TrainingInput{Name: tr.ID, Slides: &slides})
	noErr(t, err)
	if _, ok := files.Files[pdf.Pages[0]]; !ok {
		t.Fatal("a page the copy still shows was deleted")
	}
	noErr(t, c.Delete(ctx, red, core.KindTraining, dup.ID))
	for _, name := range append([]string{pdf.PDFFile}, pdf.Pages...) {
		if _, ok := files.Files[name]; ok {
			t.Fatalf("%s outlived the last slide that showed it", name)
		}
	}
	// Deleting the training drops its files too.
	noErr(t, c.Delete(ctx, red, core.KindTraining, tr.ID))
	if files.Len() != 0 {
		t.Fatalf("%d files left", files.Len())
	}
}
