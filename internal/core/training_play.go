package core

import (
	"database/sql"
	"errors"
	"sort"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// Taking a training. A learner is someone the training is assigned to
// (directly or through a batch), or anyone signed in when it takes self
// enrolment. Staff who may change a training and are not assigned it open
// it as a preview: every slide is open and nothing is recorded.
//
// What makes a slide done is checked here, never by the page: time on it
// (measured between the page's beats), every page of a PDF seen, a video
// played to its end, a statement acknowledged, and each quiz question
// answered, or answered right, as the training says. In a training taken
// in order, a slide takes nothing until the ones before it are done.

// Enrolment statuses, and the status of a training not yet opened.
const (
	TrainingNotStarted = "Not started"
	TrainingInProgress = "In progress"
	TrainingCompleted  = "Completed"
)

// maxBeat is the most time one beat can add: the page beats every few
// seconds while it is in view, so a longer gap is time away.
const maxBeat = 15 * time.Second

// enrolment is a learner's attempt at a training.
type enrolment struct {
	ID          int64      `db:"id"`
	TrainingID  string     `db:"training_id"`
	UserID      int64      `db:"user_id"`
	Attempt     int        `db:"attempt"`
	Status      string     `db:"status"`
	StartedAt   time.Time  `db:"started_at"`
	CompletedAt *time.Time `db:"completed_at"`
	ExpiresAt   *time.Time `db:"expires_at"`
	LastSlideID *string    `db:"last_slide_id"`
	UpdatedAt   time.Time  `db:"updated_at"`
}

// slideProgress is what a learner has done on one slide.
type slideProgress struct {
	EnrolmentID    int64         `db:"enrolment_id"`
	SlideID        string        `db:"slide_id"`
	FirstSeenAt    time.Time     `db:"first_seen_at"`
	LastBeatAt     time.Time     `db:"last_beat_at"`
	SecondsSpent   int           `db:"seconds_spent"`
	PagesSeen      pq.Int64Array `db:"pages_seen"`
	VideoDone      bool          `db:"video_done"`
	VideoSelfSaid  bool          `db:"video_self_said"`
	AcknowledgedAt *time.Time    `db:"acknowledged_at"`
	AcknowledgedIP *string       `db:"acknowledged_ip"`
	CompletedAt    *time.Time    `db:"completed_at"`
}

// quizAnswer is a learner's answer to one quiz question.
type quizAnswer struct {
	EnrolmentID int64         `db:"enrolment_id"`
	QuizID      string        `db:"quiz_id"`
	Answer      pq.Int64Array `db:"answer"`
	IsCorrect   bool          `db:"is_correct"`
	EverCorrect bool          `db:"ever_correct"`
	Tries       int           `db:"tries"`
	AnsweredAt  time.Time     `db:"answered_at"`
}

// LearnerQuiz is a quiz question as the learner sees it. The right options
// and the explanation come once the question is answered (right, when the
// training asks for the right answer).
type LearnerQuiz struct {
	ID          string   `json:"id"`
	Question    string   `json:"question"`
	Options     []string `json:"options"`
	Multiple    bool     `json:"multiple"`
	Answer      []int    `json:"answer"`
	Answered    bool     `json:"answered"`
	Correct     bool     `json:"correct"`
	Tries       int      `json:"tries"`
	Right       []int    `json:"right,omitempty"`
	Explanation string   `json:"explanation,omitempty"`
}

// SlideProgress is a learner's progress on a slide.
type SlideProgress struct {
	Seen         bool  `json:"seen"`
	Seconds      int   `json:"seconds"`
	PagesSeen    []int `json:"pages_seen"`
	VideoDone    bool  `json:"video_done"`
	Acknowledged bool  `json:"acknowledged"`
	Completed    bool  `json:"completed"`
}

// LearnerSlide is a slide as the learner sees it.
type LearnerSlide struct {
	ID         string        `json:"id"`
	Title      string        `json:"title"`
	Kind       string        `json:"kind"`
	Body       string        `json:"body"`
	YouTubeID  string        `json:"youtube_id,omitempty"`
	Pages      int           `json:"pages"`
	MinSeconds int           `json:"min_seconds"`
	Quiz       []LearnerQuiz `json:"quiz"`
	Progress   SlideProgress `json:"progress"`
}

// LearnerTraining is a training as the learner takes it.
type LearnerTraining struct {
	Name             string     `json:"name"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	ShortUUID        string     `json:"short_uuid"`
	Sequential       bool       `json:"sequential"`
	QuizGate         string     `json:"quiz_gate"`
	EstimatedMinutes int        `json:"estimated_minutes"`
	Preview          bool       `json:"preview"`
	Status           string     `json:"status"`
	Attempt          int        `json:"attempt"`
	StartedAt        *time.Time `json:"started_at,omitempty"`
	CompletedAt      *time.Time `json:"completed_at,omitempty"`
	ExpiresAt        *time.Time `json:"expires_at,omitempty"`
	DueAt            *time.Time `json:"due_at,omitempty"`
	Certificate      string     `json:"certificate,omitempty"`
	// Current is the slide to open: the last one the learner was on.
	Current int            `json:"current"`
	Done    int            `json:"done"`
	Total   int            `json:"total"`
	Slides  []LearnerSlide `json:"slides"`
}

// TrainingEvent is something a learner did on a slide. Kind is "beat" (the
// page is on the slide and in view), "pages" (Pages, numbered from 0, came
// into view), "video" (the video ended; SelfSaid when the learner said so,
// the player having told nothing), "ack" (the statement was acknowledged)
// or "answer" (Answer, options 1 to 4, to quiz question Quiz).
type TrainingEvent struct {
	Slide    string `json:"slide"`
	Kind     string `json:"kind"`
	Pages    []int  `json:"pages"`
	SelfSaid bool   `json:"self_said"`
	Quiz     string `json:"quiz"`
	Answer   []int  `json:"answer"`
	// IP is the learner's address, kept with an acknowledgement.
	IP string `json:"-"`
}

// TrainingEventResult is the slide after an event, and where the training
// stands.
type TrainingEventResult struct {
	Slide       LearnerSlide `json:"slide"`
	Status      string       `json:"status"`
	Done        int          `json:"done"`
	Total       int          `json:"total"`
	CompletedAt *time.Time   `json:"completed_at,omitempty"`
	Certificate string       `json:"certificate,omitempty"`
}

// trainingMode is how a user opens a training.
type trainingMode int

const (
	modeLearner trainingMode = iota
	modePreview
)

// openTraining finds a training by its link code and how u may open it.
func (c *Core) openTraining(u *models.User, uuid string) (*Training, trainingMode, error) {
	if u == nil {
		return nil, 0, Forbidden("")
	}
	var t Training
	if err := c.q.GetTrainingByUUID.Get(&t, uuid); err != nil {
		return nil, 0, notFoundOr(err, "Training")
	}
	if err := c.loadSlides(&t); err != nil {
		return nil, 0, err
	}
	live := t.Status == TrainingPublished && t.Archived == false
	assigned, _, err := c.assignedTo(t.ID, u.ID)
	if err != nil {
		return nil, 0, err
	}
	var enrolled bool
	if err := c.q.TrainingEnrolled.Get(&enrolled, t.ID, u.ID); err != nil {
		return nil, 0, err
	}
	staff := staffOf(u, t.TeamID)
	switch {
	case live && (assigned || enrolled || t.SelfEnroll):
		return &t, modeLearner, nil
	case staff:
		return &t, modePreview, nil
	case !live:
		return nil, 0, NotFound("Training")
	}
	return nil, 0, Forbidden("This training has not been assigned to you")
}

// latestEnrolment is the learner's latest attempt, or nil.
func (c *Core) latestEnrolment(q sqlx.Queryer, training string, user int64) (*enrolment, error) {
	var e enrolment
	if err := sqlx.Get(q, &e, `SELECT * FROM training_enrolments WHERE training_id = $1 AND user_id = $2
		ORDER BY attempt DESC LIMIT 1`, training, user); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &e, nil
}

// enrol returns the learner's current attempt, starting one when there is
// none, or when their completion has run out.
func (c *Core) enrol(t *Training, user int64) (*enrolment, error) {
	e, err := c.latestEnrolment(c.db, t.ID, user)
	if err != nil {
		return nil, err
	}
	now := c.now()
	if e != nil && !(e.ExpiresAt != nil && !e.ExpiresAt.After(now)) {
		return e, nil
	}
	attempt := 1
	if e != nil {
		attempt = e.Attempt + 1
	}
	var out enrolment
	err = c.db.Get(&out, `INSERT INTO training_enrolments (training_id, user_id, attempt, status, started_at, updated_at)
		VALUES ($1, $2, $3, 'In progress', $4, $4)
		ON CONFLICT (training_id, user_id, attempt) DO UPDATE SET updated_at = training_enrolments.updated_at
		RETURNING *`, t.ID, user, attempt, now)
	if err != nil {
		return nil, err
	}
	c.As(Actor{UserID: user}).event(KindTraining, "start_training", t.ID, map[string]any{"attempt": attempt})
	return &out, nil
}

func (c *Core) progressOf(q sqlx.Queryer, enrolmentID int64) (map[string]*slideProgress, map[string]*quizAnswer, error) {
	var ps []slideProgress
	if err := sqlx.Select(q, &ps, `SELECT * FROM training_slide_progress WHERE enrolment_id = $1`, enrolmentID); err != nil {
		return nil, nil, err
	}
	var as []quizAnswer
	if err := sqlx.Select(q, &as, `SELECT * FROM training_quiz_answers WHERE enrolment_id = $1`, enrolmentID); err != nil {
		return nil, nil, err
	}
	pm := map[string]*slideProgress{}
	for i := range ps {
		pm[ps[i].SlideID] = &ps[i]
	}
	am := map[string]*quizAnswer{}
	for i := range as {
		am[as[i].QuizID] = &as[i]
	}
	return pm, am, nil
}

// OpenTraining is a training as u takes it, from its link code. A learner's
// attempt starts when they first open it.
func (c *Core) OpenTraining(u *models.User, uuid string) (*LearnerTraining, error) {
	t, mode, err := c.openTraining(u, uuid)
	if err != nil {
		return nil, err
	}
	out := &LearnerTraining{Name: t.ID, Title: t.Title, Description: t.Description, ShortUUID: t.ShortUUID,
		Sequential: t.Sequential, QuizGate: t.QuizGate, EstimatedMinutes: t.EstimatedMinutes,
		Preview: mode == modePreview, Status: TrainingNotStarted, Total: len(t.Slides), Slides: []LearnerSlide{}}
	progress, answers := map[string]*slideProgress{}, map[string]*quizAnswer{}
	if mode == modeLearner {
		e, err := c.enrol(t, u.ID)
		if err != nil {
			return nil, err
		}
		if progress, answers, err = c.progressOf(c.db, e.ID); err != nil {
			return nil, err
		}
		out.Status, out.Attempt, out.StartedAt, out.CompletedAt, out.ExpiresAt = e.Status, e.Attempt, &e.StartedAt, e.CompletedAt, e.ExpiresAt
		_, out.DueAt, err = c.assignedTo(t.ID, u.ID)
		if err != nil {
			return nil, err
		}
		if out.Certificate, err = c.trainingCertificate(e.ID); err != nil {
			return nil, err
		}
		for i, s := range t.Slides {
			if e.LastSlideID != nil && *e.LastSlideID == s.ID {
				out.Current = i
			}
		}
	}
	for i := range t.Slides {
		ls := learnerSlide(&t.Slides[i], progress[t.Slides[i].ID], answers, t.QuizGate, mode == modePreview)
		if ls.Progress.Completed {
			out.Done++
		}
		out.Slides = append(out.Slides, ls)
	}
	return out, nil
}

// learnerSlide is a slide as the learner sees it, with their progress.
func learnerSlide(s *TrainingSlide, p *slideProgress, answers map[string]*quizAnswer, gate string, preview bool) LearnerSlide {
	ls := LearnerSlide{ID: s.ID, Title: s.Title, Kind: s.Kind, Body: s.Body, YouTubeID: s.YouTubeID, Pages: len(s.PDFPages),
		MinSeconds: s.MinSeconds, Quiz: []LearnerQuiz{}, Progress: SlideProgress{PagesSeen: []int{}}}
	if p != nil {
		ls.Progress = SlideProgress{Seen: true, Seconds: p.SecondsSpent, PagesSeen: ints(p.PagesSeen), VideoDone: p.VideoDone,
			Acknowledged: p.AcknowledgedAt != nil, Completed: p.CompletedAt != nil}
	}
	for i := range s.Quiz {
		ls.Quiz = append(ls.Quiz, learnerQuiz(&s.Quiz[i], answers[s.Quiz[i].ID], gate, preview))
	}
	return ls
}

func learnerQuiz(q *TrainingQuiz, a *quizAnswer, gate string, preview bool) LearnerQuiz {
	lq := LearnerQuiz{ID: q.ID, Question: q.Question, Options: []string{}, Multiple: bool(q.Multiple), Answer: []int{}}
	for _, o := range q.options() {
		if o != "" {
			lq.Options = append(lq.Options, o)
		}
	}
	if a != nil {
		lq.Answer, lq.Answered, lq.Tries = ints(a.Answer), true, a.Tries
		lq.Correct = a.IsCorrect || (gate == GateCorrect && a.EverCorrect)
	}
	if preview || (lq.Answered && (gate == GateAnswer || lq.Correct)) {
		lq.Right, lq.Explanation = rightOptions(q), q.Explanation
	}
	return lq
}

func rightOptions(q *TrainingQuiz) []int {
	out := []int{}
	for i, ok := range q.correct() {
		if ok {
			out = append(out, i+1)
		}
	}
	return out
}

func ints(a pq.Int64Array) []int {
	out := make([]int, len(a))
	for i, v := range a {
		out[i] = int(v)
	}
	return out
}

// gradeAnswer checks picked options (1 to 4) against a question's key. The
// options must be ones the question has, one unless it allows several.
func gradeAnswer(q *TrainingQuiz, picked []int) ([]int, bool, error) {
	opts := q.options()
	seen := map[int]bool{}
	var clean []int
	for _, n := range picked {
		if n < 1 || n > 4 || opts[n-1] == "" {
			return nil, false, Invalid("That is not an option of the question")
		}
		if !seen[n] {
			seen[n] = true
			clean = append(clean, n)
		}
	}
	if len(clean) == 0 {
		return nil, false, Invalid("Pick an answer")
	}
	if len(clean) > 1 && !q.Multiple {
		return nil, false, Invalid("Pick one answer")
	}
	sort.Ints(clean)
	right := rightOptions(q)
	if len(right) != len(clean) {
		return clean, false, nil
	}
	for i := range right {
		if right[i] != clean[i] {
			return clean, false, nil
		}
	}
	return clean, true, nil
}

// slideDone reports whether a learner has done everything a slide asks.
func slideDone(s *TrainingSlide, p *slideProgress, answers map[string]*quizAnswer, gate string) bool {
	if p == nil || p.SecondsSpent < s.MinSeconds {
		return false
	}
	switch s.Kind {
	case SlidePDF:
		seen := map[int64]bool{}
		for _, n := range p.PagesSeen {
			seen[n] = true
		}
		for i := range s.PDFPages {
			if !seen[int64(i)] {
				return false
			}
		}
	case SlideYouTube:
		if !p.VideoDone {
			return false
		}
	case SlideAcknowledge:
		if p.AcknowledgedAt == nil {
			return false
		}
	}
	for _, q := range s.Quiz {
		a := answers[q.ID]
		if a == nil || (gate == GateCorrect && !a.EverCorrect) {
			return false
		}
	}
	return true
}

// RecordTraining records what u did on a slide and answers with the slide
// as it now stands. In a preview only a quiz answer does anything: it is
// checked, and nothing is kept.
func (c *Core) RecordTraining(u *models.User, uuid string, ev TrainingEvent) (*TrainingEventResult, error) {
	t, mode, err := c.openTraining(u, uuid)
	if err != nil {
		return nil, err
	}
	idx := -1
	for i := range t.Slides {
		if t.Slides[i].ID == ev.Slide {
			idx = i
		}
	}
	if idx < 0 {
		return nil, NotFound("Slide")
	}
	s := &t.Slides[idx]
	var quiz *TrainingQuiz
	if ev.Kind == "answer" {
		for i := range s.Quiz {
			if s.Quiz[i].ID == ev.Quiz {
				quiz = &s.Quiz[i]
			}
		}
		if quiz == nil {
			return nil, NotFound("Question")
		}
	}
	switch ev.Kind {
	case "beat", "pages", "answer":
	case "video":
		if s.Kind != SlideYouTube {
			return nil, Invalid("This slide has no video")
		}
	case "ack":
		if s.Kind != SlideAcknowledge {
			return nil, Invalid("This slide has nothing to acknowledge")
		}
	default:
		return nil, Invalid("Unknown event %q", ev.Kind)
	}

	if mode == modePreview {
		res := &TrainingEventResult{Slide: learnerSlide(s, nil, nil, t.QuizGate, true), Status: TrainingNotStarted, Total: len(t.Slides)}
		if quiz != nil {
			picked, right, err := gradeAnswer(quiz, ev.Answer)
			if err != nil {
				return nil, err
			}
			a := &quizAnswer{QuizID: quiz.ID, Answer: int64s(picked), IsCorrect: right, EverCorrect: right, Tries: 1}
			res.Slide = learnerSlide(s, nil, map[string]*quizAnswer{quiz.ID: a}, t.QuizGate, true)
		}
		return res, nil
	}

	e, err := c.enrol(t, u.ID)
	if err != nil {
		return nil, err
	}
	var out *TrainingEventResult
	completed := false
	err = c.inTx(func(tx *sqlx.Tx) error {
		var locked enrolment
		if err := tx.Get(&locked, `SELECT * FROM training_enrolments WHERE id = $1 FOR UPDATE`, e.ID); err != nil {
			return err
		}
		progress, answers, err := c.progressOf(tx, e.ID)
		if err != nil {
			return err
		}
		if t.Sequential && locked.Status != TrainingCompleted {
			for i := 0; i < idx; i++ {
				if p := progress[t.Slides[i].ID]; p == nil || p.CompletedAt == nil {
					return Conflict("Finish slide %d first", i+1)
				}
			}
		}
		now := c.now()
		p := progress[s.ID]
		if p == nil {
			p = &slideProgress{EnrolmentID: e.ID, SlideID: s.ID, FirstSeenAt: now, LastBeatAt: now, PagesSeen: pq.Int64Array{}}
			progress[s.ID] = p
		}
		switch ev.Kind {
		case "beat":
			if gap := now.Sub(p.LastBeatAt); gap > 0 {
				p.SecondsSpent += int(min(gap, maxBeat) / time.Second)
			}
			p.LastBeatAt = now
		case "pages":
			seen := map[int64]bool{}
			for _, n := range p.PagesSeen {
				seen[n] = true
			}
			for _, n := range ev.Pages {
				if n >= 0 && n < len(s.PDFPages) && !seen[int64(n)] {
					seen[int64(n)] = true
					p.PagesSeen = append(p.PagesSeen, int64(n))
				}
			}
			sort.Slice(p.PagesSeen, func(i, j int) bool { return p.PagesSeen[i] < p.PagesSeen[j] })
		case "video":
			if !p.VideoDone {
				p.VideoDone, p.VideoSelfSaid = true, ev.SelfSaid
			}
		case "ack":
			if p.AcknowledgedAt == nil {
				p.AcknowledgedAt, p.AcknowledgedIP = &now, nullStr(ev.IP)
			}
		case "answer":
			a := answers[quiz.ID]
			if a != nil && t.QuizGate == GateCorrect && a.EverCorrect {
				break // answered right already; later tries change nothing
			}
			picked, right, err := gradeAnswer(quiz, ev.Answer)
			if err != nil {
				return err
			}
			if a == nil {
				a = &quizAnswer{EnrolmentID: e.ID, QuizID: quiz.ID}
				answers[quiz.ID] = a
			}
			a.Answer, a.IsCorrect, a.EverCorrect, a.Tries, a.AnsweredAt = int64s(picked), right, a.EverCorrect || right, a.Tries+1, now
			if _, err := tx.NamedExec(`INSERT INTO training_quiz_answers (enrolment_id, quiz_id, answer, is_correct, ever_correct, tries, answered_at)
				VALUES (:enrolment_id, :quiz_id, :answer, :is_correct, :ever_correct, :tries, :answered_at)
				ON CONFLICT (enrolment_id, quiz_id) DO UPDATE SET answer = EXCLUDED.answer, is_correct = EXCLUDED.is_correct,
					ever_correct = EXCLUDED.ever_correct, tries = EXCLUDED.tries, answered_at = EXCLUDED.answered_at`, a); err != nil {
				return err
			}
		}
		if p.CompletedAt == nil && slideDone(s, p, answers, t.QuizGate) {
			p.CompletedAt = &now
		}
		if _, err := tx.NamedExec(`INSERT INTO training_slide_progress (enrolment_id, slide_id, first_seen_at, last_beat_at,
				seconds_spent, pages_seen, video_done, video_self_said, acknowledged_at, acknowledged_ip, completed_at)
			VALUES (:enrolment_id, :slide_id, :first_seen_at, :last_beat_at, :seconds_spent, :pages_seen, :video_done,
				:video_self_said, :acknowledged_at, :acknowledged_ip, :completed_at)
			ON CONFLICT (enrolment_id, slide_id) DO UPDATE SET last_beat_at = EXCLUDED.last_beat_at,
				seconds_spent = EXCLUDED.seconds_spent, pages_seen = EXCLUDED.pages_seen, video_done = EXCLUDED.video_done,
				video_self_said = EXCLUDED.video_self_said, acknowledged_at = EXCLUDED.acknowledged_at,
				acknowledged_ip = EXCLUDED.acknowledged_ip, completed_at = EXCLUDED.completed_at`, p); err != nil {
			return err
		}

		done := 0
		for i := range t.Slides {
			if q := progress[t.Slides[i].ID]; q != nil && q.CompletedAt != nil {
				done++
			}
		}
		status, at, expires := locked.Status, locked.CompletedAt, locked.ExpiresAt
		if status != TrainingCompleted && done == len(t.Slides) {
			status, at, completed = TrainingCompleted, &now, true
			if t.ValidForDays > 0 {
				x := now.AddDate(0, 0, t.ValidForDays)
				expires = &x
			}
		}
		if _, err := tx.Exec(`UPDATE training_enrolments SET last_slide_id = $2, status = $3, completed_at = $4,
			expires_at = $5, updated_at = $6 WHERE id = $1`, e.ID, s.ID, status, at, expires, now); err != nil {
			return err
		}
		out = &TrainingEventResult{Slide: learnerSlide(s, p, answers, t.QuizGate, false), Status: status, Done: done,
			Total: len(t.Slides), CompletedAt: at}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if completed {
		c.As(Actor{UserID: u.ID}).event(KindTraining, "complete_training", t.ID, map[string]any{"attempt": e.Attempt})
		if out.Certificate, err = c.completeTraining(t, u, e.ID); err != nil {
			c.logf("error: training %s: completing for user %d: %v", t.ID, u.ID, err)
		}
	}
	return out, nil
}

func int64s(a []int) pq.Int64Array {
	out := make(pq.Int64Array, len(a))
	for i, v := range a {
		out[i] = int64(v)
	}
	return out
}

// TrainingPage returns page n (from 0) of a PDF slide to someone who may
// open the training.
func (c *Core) TrainingPage(u *models.User, uuid, slide string, n int) ([]byte, string, error) {
	t, _, err := c.openTraining(u, uuid)
	if err != nil {
		return nil, "", err
	}
	for _, s := range t.Slides {
		if s.ID == slide && s.Kind == SlidePDF && n >= 0 && n < len(s.PDFPages) {
			if c.uploadStore() == nil {
				break
			}
			data, err := c.uploadStore().Get(s.PDFPages[n])
			if err != nil {
				return nil, "", err
			}
			return data, "image/jpeg", nil
		}
	}
	return nil, "", NotFound("Page")
}

// MyTraining is a training in a learner's list.
type MyTraining struct {
	Name             string     `db:"id" json:"name"`
	Title            string     `db:"title" json:"title"`
	ShortUUID        string     `db:"short_uuid" json:"short_uuid"`
	Description      string     `db:"description" json:"description"`
	EstimatedMinutes int        `db:"estimated_minutes" json:"estimated_minutes"`
	TotalSlides      int        `db:"total_slides" json:"total_slides"`
	Assigned         bool       `db:"assigned" json:"assigned"`
	DueAt            *time.Time `db:"due_at" json:"due_at"`
	Status           string     `db:"status" json:"status"`
	Attempt          int        `db:"attempt" json:"attempt"`
	StartedAt        *time.Time `db:"started_at" json:"started_at"`
	CompletedAt      *time.Time `db:"completed_at" json:"completed_at"`
	ExpiresAt        *time.Time `db:"expires_at" json:"expires_at"`
	SlidesDone       int        `db:"slides_done" json:"slides_done"`
	Certificate      *string    `db:"certificate" json:"certificate,omitempty"`
	// Overdue: due and not completed (or its completion ran out).
	Overdue bool `db:"-" json:"overdue"`
	// Expired: completed once, and the completion has run out.
	Expired bool `db:"-" json:"expired"`
	// Percent of the slides done.
	Percent int `db:"-" json:"percent"`
}

// MyTrainings lists the trainings u is assigned or has taken: what is to
// do first, by due date, then what is done.
func (c *Core) MyTrainings(u *models.User) ([]MyTraining, error) {
	if u == nil {
		return nil, Forbidden("")
	}
	out := []MyTraining{}
	if err := c.q.QueryMyTrainings.Select(&out, u.ID); err != nil {
		return nil, err
	}
	now := c.now()
	for i := range out {
		m := &out[i]
		if m.ExpiresAt != nil && !m.ExpiresAt.After(now) {
			m.Expired = true
		}
		if m.Status == "" {
			m.Status = TrainingNotStarted
		}
		if m.Expired {
			m.Status, m.SlidesDone = TrainingNotStarted, 0
		}
		if m.TotalSlides > 0 {
			m.Percent = min(100, m.SlidesDone*100/m.TotalSlides)
		}
		m.Overdue = m.DueAt != nil && m.DueAt.Before(now) && m.Status != TrainingCompleted
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Status == TrainingCompleted) != (b.Status == TrainingCompleted) {
			return b.Status == TrainingCompleted
		}
		if (a.DueAt == nil) != (b.DueAt == nil) {
			return a.DueAt != nil
		}
		if a.DueAt != nil && !a.DueAt.Equal(*b.DueAt) {
			return a.DueAt.Before(*b.DueAt)
		}
		return false
	})
	return out, nil
}
