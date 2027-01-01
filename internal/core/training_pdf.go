package core

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// PDF slides. A PDF is not shown as a PDF: when it is uploaded, Typst (which
// also draws certificates, in the same offline sandbox) draws each page as
// an image, and learners see the images. So no PDF viewer, and none of the
// scripts a PDF may carry, ever runs in a browser, and the page knows which
// pages were seen.

const (
	// MaxPDFBytes is the size limit of an uploaded PDF.
	// It stays under the server's 25 MB body limit (web.App).
	MaxPDFBytes = 20 << 20
	// pdfPageWidth is how wide a page is drawn, in pixels.
	pdfPageWidth = 1400
	// pdfJPEGQuality is the quality the page images are saved at.
	pdfJPEGQuality = 85
	// pdfDrawTimeout bounds the run that draws every page.
	pdfDrawTimeout = 3 * time.Minute
	// maxPDFPageBytes bounds one drawn page.
	maxPDFPageBytes = 20 << 20
)

// TrainingPDF is an uploaded PDF: the stored file and the images of its
// pages, in order, as a slide names them.
type TrainingPDF struct {
	PDFFile string   `json:"pdf_file"`
	Pages   []string `json:"pages"`
}

// ReadPDFUpload reads at most MaxPDFBytes+1 bytes of an uploaded body, so
// the caller can refuse an oversize file without buffering it whole.
func ReadPDFUpload(r io.Reader) ([]byte, error) {
	return io.ReadAll(io.LimitReader(r, MaxPDFBytes+1))
}

// SaveTrainingPDF stores an uploaded PDF and the images of its pages, for
// a slide to name. Nothing shows them until a training is saved with them.
func (c *Core) SaveTrainingPDF(ctx context.Context, sc Scope, data []byte) (*TrainingPDF, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	if c.uploadStore() == nil {
		return nil, Invalid("File uploads are not configured")
	}
	if !c.TypstEnabled() {
		return nil, Unavailable("PDF slides cannot be made: Typst is not installed on this server")
	}
	switch {
	case len(data) == 0:
		return nil, Invalid("The file is empty")
	case len(data) > MaxPDFBytes:
		return nil, Invalid("The PDF is larger than %d MB", MaxPDFBytes>>20)
	case !bytes.HasPrefix(data, []byte("%PDF-")):
		return nil, Invalid("That is not a PDF")
	}
	pages, err := c.drawPDF(ctx, data)
	if err != nil {
		return nil, err
	}

	out := &TrainingPDF{PDFFile: "tp" + NewID(20) + ".pdf", Pages: make([]string, len(pages))}
	stored := []string{}
	put := func(name string, b []byte, mime string) error {
		if err := c.uploadStore().Put(name, b, mime); err != nil {
			return err
		}
		stored = append(stored, name)
		var by *int64
		if sc.UserID != 0 {
			by = &sc.UserID
		}
		_, err := c.q.InsertUpload.Exec(name, mime, len(b), c.uploadStore().Provider(), by)
		return err
	}
	err = put(out.PDFFile, data, "application/pdf")
	for i := 0; err == nil && i < len(pages); i++ {
		out.Pages[i] = "tp" + NewID(20) + ".jpg"
		err = put(out.Pages[i], pages[i], "image/jpeg")
	}
	if err != nil {
		for _, name := range stored {
			if e := c.deleteTrainingFile(name); e != nil {
				c.logf("error: training file %s: %v", name, e)
			}
		}
		return nil, err
	}
	c.event(KindTraining, "upload_training_pdf", "", map[string]any{"pages": len(pages), "bytes": len(data)})
	return out, nil
}

// drawPDF draws every page of a PDF as a JPEG, in order.
func (c *Core) drawPDF(ctx context.Context, pdf []byte) ([][]byte, error) {
	select {
	case c.typstRuns <- struct{}{}:
		defer func() { <-c.typstRuns }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "invigil-pdf-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	if err := os.WriteFile(filepath.Join(dir, "in.pdf"), pdf, 0o600); err != nil {
		return nil, err
	}

	n, err := c.pdfPageCount(ctx, dir)
	if err != nil {
		return nil, err
	}
	src := fmt.Sprintf(`#set page(width: auto, height: auto, margin: 0pt, fill: white)
#for i in range(1, %d) {
  if i > 1 { pagebreak() }
  image("in.pdf", page: i, width: %dpt)
}
`, n+1, pdfPageWidth)
	if err := os.WriteFile(filepath.Join(dir, typstMain), []byte(src), 0o600); err != nil {
		return nil, err
	}
	args := c.typstArgs(dir, "png", "--ppi", "72")
	args = append(args, filepath.Join(dir, typstMain), filepath.Join(dir, "page-{0p}.png"))
	if _, err := c.execTypst(ctx, dir, args, nil, pdfDrawTimeout); err != nil {
		return nil, pdfError(err)
	}

	out := make([][]byte, n)
	width := len(strconv.Itoa(n))
	for i := range n {
		name := filepath.Join(dir, fmt.Sprintf("page-%0*d.png", width, i+1))
		st, err := os.Stat(name)
		if err != nil {
			return nil, fmt.Errorf("pdf: page %d was not drawn: %w", i+1, err)
		}
		if st.Size() > maxPDFPageBytes {
			return nil, Invalid("Page %d of the PDF is too large to show", i+1)
		}
		b, err := os.ReadFile(name)
		if err != nil {
			return nil, err
		}
		if out[i], err = pngToJPEG(b); err != nil {
			return nil, fmt.Errorf("pdf: page %d: %w", i+1, err)
		}
	}
	return out, nil
}

// typstArgs are the arguments every PDF run starts with.
func (c *Core) typstArgs(dir, format string, extra ...string) []string {
	args := []string{"compile", "--root", dir, "--diagnostic-format", "short", "--format", format, "--jobs", "2",
		"--creation-timestamp", strconv.FormatInt(c.now().Unix(), 10)}
	if c.opt.TypstFonts != "" {
		args = append(args, "--font-path", c.opt.TypstFonts)
	}
	return append(args, extra...)
}

// pdfPageCount finds how many pages the PDF in dir has, by asking Typst
// whether a page exists: doubling, then halving. A PDF of more than
// MaxPDFPages pages is refused.
func (c *Core) pdfPageCount(ctx context.Context, dir string) (int, error) {
	has := func(page int) (bool, error) {
		src := fmt.Sprintf("#set page(width: auto, height: auto, margin: 0pt)\n#image(\"in.pdf\", page: %d, width: 8pt)\n", page)
		name := fmt.Sprintf("probe-%d.typ", page)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o600); err != nil {
			return false, err
		}
		args := c.typstArgs(dir, "svg")
		args = append(args, filepath.Join(dir, name), "-")
		_, err := c.execTypst(ctx, dir, args, &capWriter{max: 1 << 20}, typstTimeout)
		var te *TemplateError
		if errors.As(err, &te) {
			for _, d := range te.Diagnostics {
				if strings.Contains(d.Message, "does not exist") {
					return false, nil
				}
			}
			return false, pdfError(err)
		}
		return err == nil, err
	}
	if ok, err := has(1); err != nil || !ok {
		if err == nil {
			err = Invalid("The PDF has no pages")
		}
		return 0, err
	}
	lo, hi := 1, 2 // page lo exists; hi is the next to try
	for {
		if hi > MaxPDFPages {
			ok, err := has(MaxPDFPages + 1)
			if err != nil {
				return 0, err
			}
			if ok {
				return 0, Invalid("The PDF has more than %d pages", MaxPDFPages)
			}
			hi = MaxPDFPages + 1
			break
		}
		ok, err := has(hi)
		if err != nil {
			return 0, err
		}
		if !ok {
			break
		}
		lo, hi = hi, hi*2
	}
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		ok, err := has(mid)
		if err != nil {
			return 0, err
		}
		if ok {
			lo = mid
		} else {
			hi = mid
		}
	}
	return lo, nil
}

// pdfError says that a PDF could not be read, keeping Typst's reason for
// the log only.
func pdfError(err error) error {
	var te *TemplateError
	if errors.As(err, &te) {
		msg := te.Error()
		if strings.Contains(msg, "encrypted") || strings.Contains(msg, "password") {
			return Invalid("The PDF is protected by a password. Upload a copy without one")
		}
		return Invalid("That PDF could not be read (%s)", strings.TrimPrefix(msg, "failed to load PDF "))
	}
	return err
}

// pngToJPEG re-encodes a page drawn as PNG as a JPEG, on white: far smaller
// for pages that hold photos, and still sharp for text at this size.
func pngToJPEG(b []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	flat := image.NewRGBA(img.Bounds())
	draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, flat, &jpeg.Options{Quality: pdfJPEGQuality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// TrainingFile returns a stored training file (a PDF page) to someone who
// may see it: staff who may change a training that shows it, or who
// uploaded it and have yet to save it into a slide. Learners get pages
// through their training (TrainingPage).
func (c *Core) TrainingFile(sc Scope, name string) ([]byte, string, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, "", err
	}
	if !trainingPageRe.MatchString(name) || c.uploadStore() == nil {
		return nil, "", NotFound("File")
	}
	var row struct {
		ContentType string `db:"content_type"`
		CreatedBy   *int64 `db:"created_by"`
	}
	if err := c.db.Get(&row, `SELECT content_type, created_by FROM uploads WHERE filename = $1`, name); err != nil {
		return nil, "", notFoundOr(err, "File")
	}
	if row.CreatedBy == nil || *row.CreatedBy != sc.UserID || sc.UserID == 0 {
		var teams []string
		if err := c.db.Select(&teams, `SELECT COALESCE(t.team_id, '') FROM training_slides s
			JOIN trainings t ON t.id = s.training_id WHERE $1 = ANY(s.pdf_pages)`, name); err != nil {
			return nil, "", err
		}
		seen := false
		for _, team := range teams {
			if sc.owns(nil, nullStr(team)) {
				seen = true
				break
			}
		}
		if !seen {
			return nil, "", NotFound("File")
		}
	}
	data, err := c.uploadStore().Get(name)
	if err != nil {
		return nil, "", err
	}
	return data, row.ContentType, nil
}
