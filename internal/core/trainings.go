package core

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// Trainings: unscored decks of slides, each of which may carry a short quiz
// that must be answered before the learner moves on. This file is the
// authoring side (the studio's Trainings tab). Trainings are for staff: an
// admin sees every one, a manager those of their teams and of no team.

// Training statuses, slide kinds and quiz gates.
const (
	TrainingDraft     = "Draft"
	TrainingPublished = "Published"

	SlideText        = "Text"
	SlideYouTube     = "YouTube"
	SlidePDF         = "PDF"
	SlideAcknowledge = "Acknowledge"

	// GateAnswer lets the learner on once every quiz question of a slide is
	// answered; GateCorrect once each is answered right.
	GateAnswer  = "Answer"
	GateCorrect = "Correct"
)

// Limits on a training.
const (
	MaxTrainingSlides   = 200
	MaxSlideQuiz        = 5
	MaxPDFPages         = 200
	maxTrainingTitle    = 140
	maxTrainingDesc     = 5000
	maxSlideTitle       = 140
	maxSlideBody        = 200_000
	maxSlideQuizText    = 1000
	maxSlideQuizOption  = 300
	maxSlideExplanation = 2000
)

var (
	youtubeIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)
	// Training files are kept in the upload store under names the public
	// /uploads route refuses (uploadNameRe), so only trainingFile serves them.
	trainingPDFRe  = regexp.MustCompile(`^tp[A-Za-z0-9]{20}\.pdf$`)
	trainingPageRe = regexp.MustCompile(`^tp[A-Za-z0-9]{20}\.jpg$`)
)

// TrainingQuiz is one question of a slide's quiz, with its answer key.
type TrainingQuiz struct {
	ID          string   `db:"id" json:"id"`
	SlideID     string   `db:"slide_id" json:"-"`
	Idx         int      `db:"idx" json:"-"`
	Question    string   `db:"question" json:"question"`
	Option1     string   `db:"option_1" json:"option_1"`
	Option2     string   `db:"option_2" json:"option_2"`
	Option3     string   `db:"option_3" json:"option_3"`
	Option4     string   `db:"option_4" json:"option_4"`
	IsCorrect1  FlexBool `db:"is_correct_1" json:"is_correct_1"`
	IsCorrect2  FlexBool `db:"is_correct_2" json:"is_correct_2"`
	IsCorrect3  FlexBool `db:"is_correct_3" json:"is_correct_3"`
	IsCorrect4  FlexBool `db:"is_correct_4" json:"is_correct_4"`
	Multiple    FlexBool `db:"multiple" json:"multiple"`
	Explanation string   `db:"explanation" json:"explanation"`
}

func (q *TrainingQuiz) options() [4]string {
	return [4]string{q.Option1, q.Option2, q.Option3, q.Option4}
}

func (q *TrainingQuiz) correct() [4]bool {
	return [4]bool{bool(q.IsCorrect1), bool(q.IsCorrect2), bool(q.IsCorrect3), bool(q.IsCorrect4)}
}

// TrainingSlide is one slide of a training.
type TrainingSlide struct {
	ID         string `db:"id" json:"id"`
	TrainingID string `db:"training_id" json:"-"`
	Idx        int    `db:"idx" json:"-"`
	Title      string `db:"title" json:"title"`
	Kind       string `db:"kind" json:"kind"`
	Body       string `db:"body" json:"body"`
	YouTubeID  string `db:"youtube_id" json:"youtube_id"`
	// YouTubeURL is what the studio sends: any YouTube link, read into
	// YouTubeID.
	YouTubeURL string         `db:"-" json:"youtube_url,omitempty"`
	PDFFile    string         `db:"pdf_file" json:"pdf_file"`
	PDFPages   pq.StringArray `db:"pdf_pages" json:"pdf_pages"`
	MinSeconds int            `db:"min_seconds" json:"min_seconds"`
	UpdatedAt  time.Time      `db:"updated_at" json:"-"`
	Quiz       []TrainingQuiz `db:"-" json:"quiz"`
}

// Training is a training with its slides and their answer keys, as the
// studio edits it.
type Training struct {
	ID                    string    `db:"id" json:"name"`
	Title                 string    `db:"title" json:"title"`
	ShortUUID             string    `db:"short_uuid" json:"short_uuid"`
	Status                string    `db:"status" json:"status"`
	Description           string    `db:"description" json:"description"`
	Image                 string    `db:"image" json:"image"`
	Sequential            bool      `db:"sequential" json:"sequential"`
	QuizGate              string    `db:"quiz_gate" json:"quiz_gate"`
	EstimatedMinutes      int       `db:"estimated_minutes" json:"estimated_minutes"`
	ValidForDays          int       `db:"valid_for_days" json:"valid_for_days"`
	EnableCertificate     bool      `db:"enable_certificate" json:"enable_certificate"`
	CertificateTemplateID *string   `db:"certificate_template_id" json:"certificate_template"`
	SelfEnroll            bool      `db:"self_enroll" json:"self_enroll"`
	TotalSlides           int       `db:"total_slides" json:"total_slides"`
	TeamID                *string   `db:"team_id" json:"team"`
	CreatedBy             *int64    `db:"created_by" json:"-"`
	CreatedAt             time.Time `db:"created_at" json:"-"`
	UpdatedAt             time.Time `db:"updated_at" json:"modified"`
	models.Archive
	// Access is models.AccessManage: only those who may change a training
	// can open it in the studio.
	Access string          `db:"-" json:"access"`
	Slides []TrainingSlide `db:"-" json:"slides"`
}

// TrainingListItem is a training in the studio's list.
type TrainingListItem struct {
	ID               string     `db:"id" json:"name"`
	Title            string     `db:"title" json:"title"`
	ShortUUID        string     `db:"short_uuid" json:"short_uuid"`
	Status           string     `db:"status" json:"status"`
	TotalSlides      int        `db:"total_slides" json:"total_slides"`
	EstimatedMinutes int        `db:"estimated_minutes" json:"estimated_minutes"`
	TeamID           *string    `db:"team_id" json:"team"`
	UpdatedAt        time.Time  `db:"updated_at" json:"modified"`
	Archived         bool       `db:"archived" json:"archived"`
	ArchivedOn       *time.Time `db:"archived_on" json:"archived_on,omitempty"`
}

// TrainingInput is what the studio sends to create or change a training. A
// field left out keeps its value (or takes the default on a new one);
// Slides, when sent, replace the slides: a slide or quiz question sent with
// the id it has keeps it, anything else is new.
type TrainingInput struct {
	Name                string           `json:"name"`
	Title               *string          `json:"title"`
	Status              *string          `json:"status"`
	Description         *string          `json:"description"`
	Image               *string          `json:"image"`
	Sequential          *FlexBool        `json:"sequential"`
	QuizGate            *string          `json:"quiz_gate"`
	EstimatedMinutes    *FlexInt         `json:"estimated_minutes"`
	ValidForDays        *FlexInt         `json:"valid_for_days"`
	EnableCertificate   *FlexBool        `json:"enable_certificate"`
	CertificateTemplate *string          `json:"certificate_template"`
	SelfEnroll          *FlexBool        `json:"self_enroll"`
	Team                *string          `json:"team"`
	Slides              *[]TrainingSlide `json:"slides"`
}

// Trainings lists the trainings the caller may change.
func (c *Core) Trainings(sc Scope, af ArchiveFilter) ([]TrainingListItem, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	out := []TrainingListItem{}
	narrow, teams := sc.teamFilter("")
	if err := c.q.QueryTrainings.Select(&out, narrow, teams, af); err != nil {
		return nil, err
	}
	return out, nil
}

// getTraining reads a training with its slides and quizzes.
func (c *Core) getTraining(id string) (*Training, error) {
	var t Training
	if err := c.q.GetTraining.Get(&t, id); err != nil {
		return nil, notFoundOr(err, "Training")
	}
	return &t, c.loadSlides(&t)
}

func (c *Core) loadSlides(t *Training) error {
	t.Slides = []TrainingSlide{}
	if err := c.q.GetTrainingSlides.Select(&t.Slides, t.ID); err != nil {
		return err
	}
	var qs []TrainingQuiz
	if err := c.q.GetTrainingQuiz.Select(&qs, t.ID); err != nil {
		return err
	}
	at := map[string]int{}
	for i := range t.Slides {
		t.Slides[i].Quiz = []TrainingQuiz{}
		if t.Slides[i].PDFPages == nil {
			t.Slides[i].PDFPages = pq.StringArray{}
		}
		at[t.Slides[i].ID] = i
	}
	for _, q := range qs {
		if i, ok := at[q.SlideID]; ok {
			t.Slides[i].Quiz = append(t.Slides[i].Quiz, q)
		}
	}
	return nil
}

// GetTraining returns a training the caller may change, with its slides
// and answer keys. One out of scope looks like one that does not exist.
func (c *Core) GetTraining(sc Scope, id string) (*Training, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	t, err := c.getTraining(id)
	if err != nil {
		return nil, err
	}
	if !sc.owns(nil, t.TeamID) {
		return nil, NotFound("Training")
	}
	t.Access = models.AccessManage
	return t, nil
}

// slideComplete says what a slide still lacks before the training can be
// published, or "".
func slideComplete(s *TrainingSlide) string {
	switch s.Kind {
	case SlideText:
		if strings.TrimSpace(plainText(s.Body)) == "" && !strings.Contains(s.Body, "<img") {
			return "has no text"
		}
	case SlideYouTube:
		if s.YouTubeID == "" {
			return "has no video"
		}
	case SlidePDF:
		if s.PDFFile == "" || len(s.PDFPages) == 0 {
			return "has no PDF"
		}
	case SlideAcknowledge:
		if strings.TrimSpace(plainText(s.Body)) == "" {
			return "has no statement to acknowledge"
		}
	}
	return ""
}

// plainText is the text of a piece of sanitised HTML, tags dropped.
func plainText(html string) string {
	return tagRe.ReplaceAllString(html, " ")
}

var tagRe = regexp.MustCompile(`<[^>]*>`)

// checkSlideQuiz normalises a slide's quiz and checks each question has two
// to four options and its right answers among them.
func checkSlideQuiz(n int, qs []TrainingQuiz) error {
	if len(qs) > MaxSlideQuiz {
		return Invalid("Slide %d: a quiz can have at most %d questions", n, MaxSlideQuiz)
	}
	for i := range qs {
		q := &qs[i]
		q.Idx = i
		q.Question = cleanLine(q.Question, maxSlideQuizText)
		q.Option1, q.Option2 = cleanLine(q.Option1, maxSlideQuizOption), cleanLine(q.Option2, maxSlideQuizOption)
		q.Option3, q.Option4 = cleanLine(q.Option3, maxSlideQuizOption), cleanLine(q.Option4, maxSlideQuizOption)
		q.Explanation = cleanLine(q.Explanation, maxSlideExplanation)
		switch {
		case q.Question == "":
			return Invalid("Slide %d, question %d has no text", n, i+1)
		case q.Option1 == "" || q.Option2 == "":
			return Invalid("Slide %d, question %d needs at least two options", n, i+1)
		case q.Option3 == "" && q.Option4 != "":
			return Invalid("Slide %d, question %d: fill option 3 before option 4", n, i+1)
		}
		right := 0
		opts := q.options()
		for k, ok := range q.correct() {
			if !ok {
				continue
			}
			if opts[k] == "" {
				return Invalid("Slide %d, question %d: a correct answer is an empty option", n, i+1)
			}
			right++
		}
		switch {
		case right == 0:
			return Invalid("Slide %d, question %d has no correct answer", n, i+1)
		case right > 1 && !bool(q.Multiple):
			return Invalid("Slide %d, question %d has more than one correct answer: allow several answers, or keep one", n, i+1)
		}
	}
	return nil
}

// checkSlides normalises the slides and checks what each holds. Slides may
// be incomplete in a draft; slideComplete is checked on publishing.
func checkSlides(slides []TrainingSlide) error {
	if len(slides) > MaxTrainingSlides {
		return Invalid("A training can have at most %d slides", MaxTrainingSlides)
	}
	for i := range slides {
		s := &slides[i]
		n := i + 1
		s.Idx = i
		s.Title = cleanLine(s.Title, maxSlideTitle)
		s.Body = SanitizeHTML(s.Body)
		if len(s.Body) > maxSlideBody {
			return Invalid("Slide %d: the text is too long", n)
		}
		if s.MinSeconds < 0 || s.MinSeconds > 3600 {
			return Invalid("Slide %d: the least time on it must be between 0 and 3600 seconds", n)
		}
		if s.PDFPages == nil {
			s.PDFPages = pq.StringArray{}
		}
		switch s.Kind {
		case SlideText, SlideAcknowledge:
			s.YouTubeID, s.PDFFile, s.PDFPages = "", "", pq.StringArray{}
		case SlideYouTube:
			s.PDFFile, s.PDFPages = "", pq.StringArray{}
			if u := strings.TrimSpace(s.YouTubeURL); u != "" {
				if s.YouTubeID = YouTubeID(u); s.YouTubeID == "" {
					return Invalid("Slide %d: that is not a YouTube video link", n)
				}
			} else if s.YouTubeID = strings.TrimSpace(s.YouTubeID); s.YouTubeID != "" && !youtubeIDRe.MatchString(s.YouTubeID) {
				return Invalid("Slide %d: that is not a YouTube video", n)
			}
		case SlidePDF:
			s.YouTubeID = ""
			if s.PDFFile != "" && !trainingPDFRe.MatchString(s.PDFFile) {
				return Invalid("Slide %d: the PDF must be one uploaded here", n)
			}
			if len(s.PDFPages) > MaxPDFPages {
				return Invalid("Slide %d: a PDF can have at most %d pages", n, MaxPDFPages)
			}
			for _, p := range s.PDFPages {
				if !trainingPageRe.MatchString(p) {
					return Invalid("Slide %d: the PDF must be one uploaded here", n)
				}
			}
			if (s.PDFFile == "") != (len(s.PDFPages) == 0) {
				return Invalid("Slide %d: upload the PDF again", n)
			}
		default:
			return Invalid("Slide %d: unknown kind %q", n, s.Kind)
		}
		s.YouTubeURL = ""
		if s.Quiz == nil {
			s.Quiz = []TrainingQuiz{}
		}
		if err := checkSlideQuiz(n, s.Quiz); err != nil {
			return err
		}
	}
	return nil
}

// apply lays the input over the training and validates the result.
func (in *TrainingInput) apply(t *Training) error {
	setStr(&t.Title, in.Title)
	setStr(&t.Status, in.Status)
	setStr(&t.Image, in.Image)
	setStr(&t.QuizGate, in.QuizGate)
	if in.Description != nil {
		t.Description = strings.TrimSpace(*in.Description)
	}
	setBool(&t.Sequential, in.Sequential)
	setBool(&t.EnableCertificate, in.EnableCertificate)
	setBool(&t.SelfEnroll, in.SelfEnroll)
	setInt(&t.EstimatedMinutes, in.EstimatedMinutes)
	setInt(&t.ValidForDays, in.ValidForDays)
	if in.CertificateTemplate != nil {
		t.CertificateTemplateID = optStr(in.CertificateTemplate)
	}
	if in.Slides != nil {
		t.Slides = *in.Slides
	}

	t.Title = cleanLine(t.Title, maxTrainingTitle)
	switch {
	case t.Title == "":
		return Invalid("Title is required")
	case utf8.RuneCountInString(t.Description) > maxTrainingDesc:
		return Invalid("The description is too long")
	case t.Status != TrainingDraft && t.Status != TrainingPublished:
		return Invalid("Unknown status: %s", t.Status)
	case t.QuizGate != GateAnswer && t.QuizGate != GateCorrect:
		return Invalid("Unknown quiz rule: %s", t.QuizGate)
	case !ValidImageRef(t.Image):
		return Invalid("The image must be an uploaded image")
	case t.EstimatedMinutes < 0 || t.EstimatedMinutes > 10000:
		return Invalid("The estimated time must be between 0 and 10000 minutes")
	case t.ValidForDays < 0 || t.ValidForDays > 3650:
		return Invalid("A completion can count for at most 3650 days (0 is for good)")
	}
	if err := checkSlides(t.Slides); err != nil {
		return err
	}
	if t.Status == TrainingPublished {
		if len(t.Slides) == 0 {
			return Invalid("Add a slide before publishing the training")
		}
		for i := range t.Slides {
			if why := slideComplete(&t.Slides[i]); why != "" {
				return Invalid("Slide %d %s", i+1, why)
			}
		}
	}
	t.TotalSlides = len(t.Slides)
	return nil
}

func (c *Core) uniqueTrainingID(tx *sqlx.Tx, title string) (string, error) {
	base := Slug(title)
	id := base
	for i := 2; ; i++ {
		var exists bool
		if err := tx.Stmtx(c.q.TrainingIDExists).Get(&exists, id); err != nil {
			return "", err
		}
		if !exists {
			return id, nil
		}
		id = fmt.Sprintf("%s-%d", base, i)
	}
}

// keepIDs gives every slide and quiz question of t an id: the one sent,
// when it is one the training already has (old), or a new one. An id from
// elsewhere is never taken over.
func keepIDs(t *Training, old []TrainingSlide) {
	slides := map[string]bool{}
	quiz := map[string]string{}
	for _, s := range old {
		slides[s.ID] = true
		for _, q := range s.Quiz {
			quiz[q.ID] = s.ID
		}
	}
	seen := map[string]bool{}
	for i := range t.Slides {
		s := &t.Slides[i]
		if !slides[s.ID] || seen[s.ID] {
			s.ID = NewID(16)
		}
		seen[s.ID] = true
		for j := range s.Quiz {
			q := &s.Quiz[j]
			if quiz[q.ID] != s.ID || seen[q.ID] {
				q.ID = NewID(16)
			}
			seen[q.ID] = true
		}
	}
}

// writeSlides replaces the training's slides and their quizzes.
func (c *Core) writeSlides(tx *sqlx.Tx, t *Training) error {
	ids := make(pq.StringArray, 0, len(t.Slides))
	for _, s := range t.Slides {
		ids = append(ids, s.ID)
	}
	if _, err := tx.Stmtx(c.q.DeleteTrainingSlidesExcept).Exec(t.ID, ids); err != nil {
		return err
	}
	slide := tx.NamedStmt(c.q.UpsertTrainingSlide)
	quiz := tx.NamedStmt(c.q.UpsertTrainingQuiz)
	dropQuiz := tx.Stmtx(c.q.DeleteTrainingQuizExcept)
	now := c.now()
	for i := range t.Slides {
		s := &t.Slides[i]
		s.TrainingID, s.UpdatedAt = t.ID, now
		if _, err := slide.Exec(s); err != nil {
			return err
		}
		qids := make(pq.StringArray, 0, len(s.Quiz))
		for _, q := range s.Quiz {
			qids = append(qids, q.ID)
		}
		if _, err := dropQuiz.Exec(s.ID, qids); err != nil {
			return err
		}
		for j := range s.Quiz {
			s.Quiz[j].SlideID = s.ID
			if _, err := quiz.Exec(&s.Quiz[j]); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkTrainingFiles makes sure every PDF a slide names was uploaded here.
func (c *Core) checkTrainingFiles(slides []TrainingSlide, old []TrainingSlide) error {
	had := map[string]bool{}
	for _, s := range old {
		had[s.PDFFile] = true
	}
	var names pq.StringArray
	for _, s := range slides {
		if s.PDFFile != "" && !had[s.PDFFile] {
			names = append(names, s.PDFFile)
			names = append(names, s.PDFPages...)
		}
	}
	if len(names) == 0 {
		return nil
	}
	var n int
	if err := c.db.Get(&n, `SELECT COUNT(DISTINCT filename) FROM uploads WHERE filename = ANY($1)`, names); err != nil {
		return err
	}
	if n != len(dedupe(names)) {
		return Invalid("A PDF is missing: upload it again")
	}
	return nil
}

func dedupe(list []string) []string {
	seen := map[string]bool{}
	out := list[:0:0]
	for _, s := range list {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// SaveTraining creates a training, or changes the one named in the input.
func (c *Core) SaveTraining(sc Scope, in TrainingInput) (*Training, error) {
	if err := sc.requireStaff(); err != nil {
		return nil, err
	}
	isNew := in.Name == ""
	var t *Training
	var old []TrainingSlide
	if isNew {
		t = &Training{Status: TrainingDraft, QuizGate: GateCorrect, Sequential: true, Slides: []TrainingSlide{}}
	} else {
		var err error
		if t, err = c.GetTraining(sc, in.Name); err != nil {
			return nil, err
		}
		old = t.Slides
	}
	team, err := sc.team(in.Team, t.TeamID, isNew)
	if err != nil {
		return nil, err
	}
	t.TeamID = team
	if err := in.apply(t); err != nil {
		return nil, err
	}
	if err := c.checkTrainingFiles(t.Slides, old); err != nil {
		return nil, err
	}
	keepIDs(t, old)
	t.UpdatedAt = c.now()

	tr := c.track("training", "save_training", t.ID)
	if isNew {
		tr.ch.action = "create_training"
	}
	err = c.inTx(func(tx *sqlx.Tx) error {
		if isNew {
			var err error
			if t.ID, err = c.uniqueTrainingID(tx, t.Title); err != nil {
				return err
			}
			t.ShortUUID = NewShortUUID()
			if sc.UserID != 0 {
				by := sc.UserID
				t.CreatedBy = &by
			}
			if _, err := tx.NamedStmt(c.q.InsertTraining).Exec(t); err != nil {
				return trainingWriteErr(err)
			}
		} else if _, err := tx.NamedStmt(c.q.UpdateTraining).Exec(t); err != nil {
			return trainingWriteErr(err)
		}
		if isNew || in.Slides != nil {
			return c.writeSlides(tx, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	tr.setID(t.ID)
	tr.done(nil)
	c.dropTrainingFiles(old)
	return c.GetTraining(sc, t.ID)
}

func trainingWriteErr(err error) error {
	if isForeignKeyViolation(err) {
		return Invalid("The team or certificate template does not exist")
	}
	return err
}

// dropTrainingFiles deletes the PDFs (and their pages) of slides that are
// gone, unless another slide (of a copy) still shows them.
func (c *Core) dropTrainingFiles(slides []TrainingSlide) {
	for _, s := range slides {
		if s.PDFFile == "" {
			continue
		}
		var used bool
		if err := c.db.Get(&used, `SELECT EXISTS (SELECT 1 FROM training_slides WHERE pdf_file = $1)`, s.PDFFile); err != nil || used {
			continue
		}
		for _, name := range append([]string{s.PDFFile}, s.PDFPages...) {
			if err := c.deleteTrainingFile(name); err != nil {
				c.logf("error: training file %s: %v", name, err)
			}
		}
	}
}

// deleteTrainingFile removes one stored training file.
func (c *Core) deleteTrainingFile(name string) error {
	if c.uploadStore() == nil {
		return nil
	}
	if _, err := c.q.DeleteUpload.Exec(name); err != nil {
		return err
	}
	return c.uploadStore().Delete(name)
}

// DuplicateTraining copies a training, as a draft, with its slides. The
// copy shows the same PDF files; they are deleted when no slide shows them.
func (c *Core) DuplicateTraining(sc Scope, id string) (*Training, error) {
	src, err := c.GetTraining(sc, id)
	if err != nil {
		return nil, err
	}
	slides := make([]TrainingSlide, len(src.Slides))
	for i, s := range src.Slides {
		s.ID = ""
		qs := make([]TrainingQuiz, len(s.Quiz))
		for j, q := range s.Quiz {
			q.ID = ""
			qs[j] = q
		}
		s.Quiz = qs
		slides[i] = s
	}
	title := cleanLine(src.Title, maxTrainingTitle-7) + " (Copy)"
	draft := TrainingDraft
	minutes, days := FlexInt(src.EstimatedMinutes), FlexInt(src.ValidForDays)
	seq, cert, self := FlexBool(src.Sequential), FlexBool(src.EnableCertificate), FlexBool(src.SelfEnroll)
	tmpl := ""
	if src.CertificateTemplateID != nil {
		tmpl = *src.CertificateTemplateID
	}
	team := ""
	if src.TeamID != nil {
		team = *src.TeamID
	}
	dup, err := c.SaveTraining(sc, TrainingInput{Title: &title, Status: &draft, Description: &src.Description,
		Image: &src.Image, Sequential: &seq, QuizGate: &src.QuizGate, EstimatedMinutes: &minutes,
		ValidForDays: &days, EnableCertificate: &cert, CertificateTemplate: &tmpl, SelfEnroll: &self, Team: &team, Slides: &slides})
	if err != nil {
		return nil, err
	}
	return dup, nil
}

// deleteTraining deletes a training with its slides, then the PDFs no
// other slide shows.
func (c *Core) deleteTraining(id string) error {
	t, err := c.getTraining(id)
	if err != nil {
		return err
	}
	tr := c.track(KindTraining, "delete_training", id)
	err = execOne(c.q.DeleteTraining, "Training", id)
	tr.done(err)
	if err == nil {
		c.dropTrainingFiles(t.Slides)
	}
	return err
}
