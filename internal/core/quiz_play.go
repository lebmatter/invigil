package core

import (
	"crypto/subtle"
	"math"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Playing and hosting a quick quiz.
//
// A participant may be a guest, so a place in a quiz is held by a random
// token handed out when joining; only its hash is stored. Every later call
// (answer, finish, results) presents the token.
//
// In a hosted (Kahoot) quiz the server decides which question is open and
// measures answer times itself. An answer, once given, stands.

// Quiz submission statuses.
const (
	QuizSubWaiting    = "Waiting"
	QuizSubInProgress = "In Progress"
	QuizSubCompleted  = "Completed"
	QuizSubAbandoned  = "Abandoned"
)

const (
	// MaxQuizParticipants caps one round of a quiz.
	MaxQuizParticipants = 2000
	maxParticipantName  = 50
	// answerGrace allows for the network between the timer running out on
	// a participant's screen and their answer arriving.
	answerGrace     = 2 * time.Second
	pinTriesPerMin  = 10
	joinsPerMin     = 300
	quizBoardRows   = 20
	quizResultsRows = 10
)

// QuizTopic is the realtime topic of a quiz's room.
func QuizTopic(uuid string) string { return "quiz:" + uuid }

func (c *Core) send(topic, event string, data any) {
	if c.opt.Notify != nil {
		c.opt.Notify.Send(topic, event, data)
	}
}

// publishedQuiz loads a quiz people can reach, with its questions.
func (c *Core) publishedQuiz(uuid string) (*Quiz, error) {
	var q Quiz
	if err := c.q.GetQuizByUUID.Get(&q, uuid); err != nil {
		return nil, notFoundOr(err, "Quiz")
	}
	if q.Status != QuizPublished {
		return nil, NotFound("Quiz")
	}
	var err error
	if q.Questions, err = c.quizQuestions(q.ID); err != nil {
		return nil, err
	}
	return &q, nil
}

// canHost reports whether the user may run the quiz: staff, or a member of
// the partner that owns it.
func canHost(u *models.User, q *Quiz) bool {
	sc, err := ScopeFor(u)
	return err == nil && sc.owns(q.PartnerID, nil)
}

func (c *Core) hostedQuiz(u *models.User, uuid string) (*Quiz, error) {
	if u == nil {
		return nil, Forbidden("")
	}
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return nil, err
	}
	if !canHost(u, q) {
		return nil, Forbidden("You are not authorized to perform this action")
	}
	return q, nil
}

// QuizInfo is what anyone with the link may know about a quiz.
type QuizInfo struct {
	Title                  string `json:"title"`
	Description            string `json:"description"`
	Image                  string `json:"image"`
	QuizMode               string `json:"quiz_mode"`
	AccessType             string `json:"access_type"`
	Theme                  string `json:"theme"`
	TotalQuestions         int    `json:"total_questions"`
	TimerEnabled           bool   `json:"timer_enabled"`
	TimerSeconds           int    `json:"timer_seconds"`
	ShowCorrectAfterAnswer bool   `json:"show_correct_after_answer"`
	AllowMultipleAttempts  bool   `json:"allow_multiple_attempts"`
	ShowLeaderboard        bool   `json:"show_leaderboard"`
	// PinCode is only filled for those who may host the quiz.
	PinCode string `json:"pin_code,omitempty"`
	// HasAttempted is set for signed-in users.
	HasAttempted *bool `json:"has_attempted,omitempty"`
}

// QuizInfo describes a published quiz. u is nil for a guest.
func (c *Core) QuizInfo(u *models.User, uuid string) (*QuizInfo, error) {
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return nil, err
	}
	info := &QuizInfo{Title: q.Title, Description: q.Description, Image: q.Image, QuizMode: q.QuizMode,
		AccessType: q.AccessType, Theme: q.Theme, TotalQuestions: q.TotalQuestions, TimerEnabled: q.TimerEnabled,
		TimerSeconds: q.TimerSeconds, ShowCorrectAfterAnswer: q.ShowCorrectAfterAnswer,
		AllowMultipleAttempts: q.AllowMultipleAttempts, ShowLeaderboard: q.ShowLeaderboard}
	if u != nil {
		if canHost(u, q) {
			info.PinCode = q.PinCode
		}
		var done bool
		if err := c.q.QuizUserAttempted.Get(&done, q.ID, u.ID); err != nil {
			return nil, err
		}
		info.HasAttempted = &done
	}
	return info, nil
}

// CanHostQuiz reports whether the user may run a published quiz.
func (c *Core) CanHostQuiz(u *models.User, uuid string) (bool, error) {
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return false, err
	}
	return u != nil && canHost(u, q), nil
}

// QuizAccess reports how a published quiz is entered ("PIN" or "Auth").
func (c *Core) QuizAccess(uuid string) (string, error) {
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return "", err
	}
	return q.AccessType, nil
}

// QuizPaperQuestion is a question as a participant sees it: no answer key.
type QuizPaperQuestion struct {
	Index         int    `json:"index"`
	Question      string `json:"question"`
	QuestionImage string `json:"question_image"`
	Option1       string `json:"option_1"`
	Option2       string `json:"option_2"`
	Option3       string `json:"option_3"`
	Option4       string `json:"option_4"`
	Points        int    `json:"points"`
	// CorrectOption is only filled for the host.
	CorrectOption int `json:"correct_option,omitempty"`
}

func (q *Quiz) paperQuestion(i int, key bool) QuizPaperQuestion {
	qq := q.Questions[i]
	p := QuizPaperQuestion{Index: i, Question: qq.Question, QuestionImage: qq.QuestionImage, Option1: qq.Option1,
		Option2: qq.Option2, Option3: qq.Option3, Option4: qq.Option4, Points: q.MarksPerQuestion}
	if key {
		p.CorrectOption = qq.correct()
	}
	return p
}

// QuizLiveQuestion is the question a hosted quiz has on screen.
type QuizLiveQuestion struct {
	QuestionIdx    int    `json:"question_idx"`
	Question       string `json:"question"`
	QuestionImage  string `json:"question_image"`
	Option1        string `json:"option_1"`
	Option2        string `json:"option_2"`
	Option3        string `json:"option_3"`
	Option4        string `json:"option_4"`
	Points         int    `json:"points"`
	TotalQuestions int    `json:"total_questions"`
	TimerSeconds   int    `json:"timer_seconds,omitempty"`
}

func (q *Quiz) liveQuestion(i int) *QuizLiveQuestion {
	if i < 0 || i >= len(q.Questions) {
		return nil
	}
	qq := q.Questions[i]
	l := &QuizLiveQuestion{QuestionIdx: i, Question: qq.Question, QuestionImage: qq.QuestionImage, Option1: qq.Option1,
		Option2: qq.Option2, Option3: qq.Option3, Option4: qq.Option4, Points: q.MarksPerQuestion, TotalQuestions: len(q.Questions)}
	if q.TimerEnabled {
		l.TimerSeconds = q.TimerSeconds
	}
	return l
}

// QuizJoin is a participant's place in a quiz.
type QuizJoin struct {
	// SubmissionID is the participant's token: the credential for every
	// later call. It is shown once, here.
	SubmissionID string              `json:"submission_id"`
	ShortUUID    string              `json:"short_uuid"`
	QuizMode     string              `json:"quiz_mode"`
	Questions    []QuizPaperQuestion `json:"questions"`
	// LiveQuestion is the question on screen when joining a hosted quiz
	// that is already under way.
	LiveQuestion *QuizLiveQuestion `json:"live_question,omitempty"`
}

// JoinQuiz gives the caller a place in a published quiz. u is nil for a
// guest, who can only enter a PIN quiz. ip is used to ration PIN guesses.
func (c *Core) JoinQuiz(u *models.User, uuid, name, pin, ip string) (*QuizJoin, error) {
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return nil, err
	}
	if !c.limit.Allow("quizjoin:"+ip, joinsPerMin, time.Minute) {
		return nil, TooMany()
	}
	switch q.AccessType {
	case QuizAccessPIN:
		// Only wrong guesses are counted, so a whole class behind one
		// address can join, but the PIN cannot be searched for.
		key := "quizpin:" + q.ID + ":" + ip
		if c.limit.Full(key, pinTriesPerMin, time.Minute) {
			return nil, TooMany()
		}
		if q.PinCode == "" || subtle.ConstantTimeCompare([]byte(strings.TrimSpace(pin)), []byte(q.PinCode)) != 1 {
			c.limit.Allow(key, pinTriesPerMin, time.Minute)
			return nil, Invalid("Invalid PIN")
		}
	default:
		if u == nil {
			return nil, Errorf(401, "You must be logged in to join this quiz")
		}
	}

	name = cleanLine(name, maxParticipantName)
	var (
		email  string
		userID *int64
	)
	if u != nil {
		email, userID = u.Email, &u.ID
		// A signed-in participant plays under their own name.
		if q.AccessType == QuizAccessAuth || name == "" {
			name = cleanLine(u.FullName, maxParticipantName)
		}
		if name == "" {
			name = u.Email
		}
		if !q.AllowMultipleAttempts {
			var done bool
			if err := c.q.QuizUserAttempted.Get(&done, q.ID, u.ID); err != nil {
				return nil, err
			}
			if done {
				return nil, Conflict("You have already attempted this quiz")
			}
		}
	}
	if name == "" {
		return nil, Invalid("Please enter your name")
	}
	var n int
	if err := c.q.CountQuizParticipants.Get(&n, q.ID); err != nil {
		return nil, err
	}
	if n >= MaxQuizParticipants {
		return nil, Conflict("This quiz is full")
	}

	// A quiz played alone starts at once; a hosted one starts with the
	// host, or at once for someone arriving after the start.
	now := c.now()
	status, started := QuizSubInProgress, &now
	live := q.QuizMode == QuizKahoot && q.LiveQuestionIdx >= 0
	if q.QuizMode == QuizKahoot && !live {
		status, started = QuizSubWaiting, nil
	}
	token := NewToken()
	out := &QuizJoin{SubmissionID: token, ShortUUID: NewShortUUID(), QuizMode: q.QuizMode, Questions: []QuizPaperQuestion{}}
	var id int64
	if err := c.q.InsertQuizSubmission.Get(&id, q.ID, out.ShortUUID, HashToken(token), q.QuizMode, status, name, email, userID,
		len(q.Questions), started, now); err != nil {
		return nil, err
	}

	if q.QuizMode == QuizKahoot {
		// The host puts the questions up one by one; handing them out now
		// would let a participant read ahead.
		for i := range q.Questions {
			out.Questions = append(out.Questions, QuizPaperQuestion{Index: i, Points: q.MarksPerQuestion})
		}
		if live {
			out.LiveQuestion = q.liveQuestion(q.LiveQuestionIdx)
		}
		c.send(QuizTopic(q.ShortUUID), "quiz_participant_joined", map[string]any{"short_uuid": q.ShortUUID})
		return out, nil
	}
	order := make([]int, len(q.Questions))
	for i := range order {
		order[i] = i
	}
	if q.RandomizeQuestions {
		rand.Shuffle(len(order), func(i, j int) { order[i], order[j] = order[j], order[i] })
	}
	for _, i := range order {
		out.Questions = append(out.Questions, q.paperQuestion(i, false))
	}
	return out, nil
}

// quizSubmission is a participant's paper.
type quizSubmission struct {
	ID               int64      `db:"id"`
	QuizID           string     `db:"quiz_id"`
	ShortUUID        string     `db:"short_uuid"`
	TokenHash        string     `db:"token_hash"`
	QuizMode         string     `db:"quiz_mode"`
	Status           string     `db:"status"`
	Archived         bool       `db:"archived"`
	ParticipantName  string     `db:"participant_name"`
	ParticipantEmail string     `db:"participant_email"`
	UserID           *int64     `db:"user_id"`
	Score            int        `db:"score"`
	TotalPoints      int        `db:"total_points"`
	CorrectCount     int        `db:"correct_count"`
	TotalQuestions   int        `db:"total_questions"`
	StartedAt        *time.Time `db:"started_at"`
	CompletedAt      *time.Time `db:"completed_at"`
	TimeTakenSeconds float64    `db:"time_taken_seconds"`
	CreatedAt        time.Time  `db:"created_at"`
}

func (s *quizSubmission) active() bool {
	return s.Status == QuizSubWaiting || s.Status == QuizSubInProgress
}

// paper finds the submission a token stands for, and its quiz.
func (c *Core) paper(token string) (*quizSubmission, *Quiz, error) {
	if token == "" {
		return nil, nil, NotFound("Submission")
	}
	var s quizSubmission
	if err := c.q.GetQuizSubmissionByToken.Get(&s, HashToken(token)); err != nil {
		return nil, nil, notFoundOr(err, "Submission")
	}
	var q Quiz
	if err := c.q.GetQuiz.Get(&q, s.QuizID); err != nil {
		return nil, nil, notFoundOr(err, "Quiz")
	}
	var err error
	if q.Questions, err = c.quizQuestions(q.ID); err != nil {
		return nil, nil, err
	}
	return &s, &q, nil
}

// QuizAnswerResult is what a participant learns on answering.
type QuizAnswerResult struct {
	PointsEarned int `json:"points_earned"`
	// IsCorrect and CorrectOption are only told when the quiz shows the
	// right answer after each question.
	IsCorrect     *bool `json:"is_correct,omitempty"`
	CorrectOption *int  `json:"correct_option,omitempty"`
}

// kahootPoints scores a right answer in a timed hosted quiz: half the marks
// for being right, the rest for speed, never less than one point.
func kahootPoints(marks int, elapsed, limit time.Duration) int {
	left := 1 - float64(elapsed)/float64(limit)
	left = math.Max(0, math.Min(1, left))
	return int(math.Max(1, math.Ceil(float64(marks)*(0.5+0.5*left))))
}

// SubmitQuizAnswer records the answer to one question. selected is the
// option number, or 0 when the time ran out. The first answer to a question
// stands: answering again returns the outcome of the first.
func (c *Core) SubmitQuizAnswer(token string, idx, selected, clientMs int) (*QuizAnswerResult, error) {
	s, q, err := c.paper(token)
	if err != nil {
		return nil, err
	}
	if !s.active() || q.Status != QuizPublished {
		return nil, Conflict("This submission is no longer active")
	}
	if idx < 0 || idx >= len(q.Questions) {
		return nil, Invalid("Invalid question index: %d", idx)
	}
	qq := q.Questions[idx]
	if selected < 0 || selected > 4 || selected > 0 && qq.options()[selected-1] == "" {
		return nil, Invalid("Invalid option: %d", selected)
	}

	now := c.now()
	ms := max(0, min(clientMs, 3600_000))
	timed := q.QuizMode == QuizKahoot
	var elapsed time.Duration
	if timed {
		// Only the question on screen can be answered, and the server's
		// clock decides how long it took.
		if q.LiveQuestionIdx != idx || q.LiveQuestionAt == nil {
			return nil, Conflict("This question is not open")
		}
		elapsed = max(0, now.Sub(*q.LiveQuestionAt))
		ms = int(elapsed / time.Millisecond)
		if q.TimerEnabled && elapsed > time.Duration(q.TimerSeconds)*time.Second+answerGrace {
			selected = 0
		}
	}
	right := qq.correct()
	correct := selected != 0 && selected == right
	points := 0
	if correct {
		points = q.MarksPerQuestion
		if timed && q.TimerEnabled {
			points = kahootPoints(q.MarksPerQuestion, elapsed, time.Duration(q.TimerSeconds)*time.Second)
		}
	}

	tx, err := c.db.Beginx()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Stmtx(c.q.InsertQuizAnswer).Exec(s.ID, idx, selected, correct, points, ms, now)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// Answered before: report that answer, change nothing.
		var prev struct {
			Selected int  `db:"selected_option"`
			Correct  bool `db:"is_correct"`
			Points   int  `db:"points_earned"`
		}
		if err := tx.Stmtx(c.q.GetQuizAnswer).Get(&prev, s.ID, idx); err != nil {
			return nil, err
		}
		correct, points = prev.Correct, prev.Points
	} else {
		one := 0
		if correct {
			one = 1
		}
		if _, err := tx.Stmtx(c.q.AddQuizScore).Exec(s.ID, points, one); err != nil {
			return nil, err
		}
		// A paper played alone that was somehow still waiting starts now.
		if _, err := tx.Stmtx(c.q.StartQuizSubmission).Exec(s.ID, now); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	if timed {
		c.send(QuizTopic(q.ShortUUID), "quiz_answer_count", map[string]any{"question_idx": idx, "count": c.quizAnswerCounts(q.ID)[idx]})
	}
	out := &QuizAnswerResult{PointsEarned: points}
	if q.ShowCorrectAfterAnswer {
		out.IsCorrect, out.CorrectOption = &correct, &right
	}
	return out, nil
}

// quizAnswerCounts counts the answers to each question from those still
// playing. A failure to count is not worth failing an answer for.
func (c *Core) quizAnswerCounts(quiz string) map[int]int {
	var rows []struct {
		Idx   int `db:"question_idx"`
		Count int `db:"cnt"`
	}
	out := map[int]int{}
	if err := c.q.CountQuizAnswers.Select(&rows, quiz); err != nil {
		return out
	}
	for _, r := range rows {
		out[r.Idx] = r.Count
	}
	return out
}

// FinishQuiz closes a participant's paper. Finishing twice is harmless:
// participants do it when the host ends the quiz, which closes papers too.
func (c *Core) FinishQuiz(token string) error {
	s, q, err := c.paper(token)
	if err != nil {
		return err
	}
	_, err = c.q.CompleteQuizSubmission.Exec(s.ID, c.now(), len(q.Questions), q.MarksPerQuestion*len(q.Questions))
	return err
}

func publicStandings(rows []QuizStanding, limit int) []QuizStanding {
	if len(rows) > limit {
		rows = rows[:limit]
	}
	out := make([]QuizStanding, len(rows))
	for i, r := range rows {
		// Names and scores only: no emails, no times of day.
		out[i] = QuizStanding{ParticipantName: r.ParticipantName, Score: r.Score, TotalPoints: r.TotalPoints,
			CorrectCount: r.CorrectCount, TotalQuestions: r.TotalQuestions, TimeTakenSeconds: r.TimeTakenSeconds}
	}
	return out
}

func (c *Core) quizBoard(quiz string, limit int) ([]QuizStanding, error) {
	rows, err := c.quizStandings(quiz, QuizSubInProgress, QuizSubCompleted)
	if err != nil {
		return nil, err
	}
	return publicStandings(rows, limit), nil
}

// QuizResults is a participant's outcome.
type QuizResults struct {
	QuizMode string `json:"quiz_mode"`
	Status   string `json:"status,omitempty"`
	// The rest is for hosted quizzes.
	Score            *int           `json:"score,omitempty"`
	TotalPoints      *int           `json:"total_points,omitempty"`
	CorrectCount     *int           `json:"correct_count,omitempty"`
	TotalQuestions   *int           `json:"total_questions,omitempty"`
	TimeTakenSeconds *float64       `json:"time_taken_seconds,omitempty"`
	Rank             *int           `json:"rank,omitempty"`
	Leaderboard      []QuizStanding `json:"leaderboard,omitempty"`
}

// QuizResults returns the outcome of a finished paper.
func (c *Core) QuizResults(token string) (*QuizResults, error) {
	s, q, err := c.paper(token)
	if err != nil {
		return nil, err
	}
	if s.Status != QuizSubCompleted {
		return nil, Conflict("Quiz has not been completed yet")
	}
	if s.QuizMode != QuizKahoot {
		return &QuizResults{QuizMode: QuizSimple, Status: QuizSubCompleted}, nil
	}
	rows, err := c.quizStandings(q.ID, QuizSubInProgress, QuizSubCompleted)
	if err != nil {
		return nil, err
	}
	rank := 1
	for i, r := range rows {
		if r.ID == s.ID {
			rank = i + 1
			break
		}
		if r.Score > s.Score {
			rank = i + 2
		}
	}
	return &QuizResults{QuizMode: QuizKahoot, Score: &s.Score, TotalPoints: &s.TotalPoints, CorrectCount: &s.CorrectCount,
		TotalQuestions: &s.TotalQuestions, TimeTakenSeconds: &s.TimeTakenSeconds, Rank: &rank,
		Leaderboard: publicStandings(rows, quizResultsRows)}, nil
}

// QuizLeaderboard is the public leaderboard of a quiz that has one.
func (c *Core) QuizLeaderboard(uuid string) ([]QuizStanding, error) {
	q, err := c.publishedQuiz(uuid)
	if err != nil {
		return nil, err
	}
	if !q.ShowLeaderboard {
		return nil, Forbidden("Leaderboard is not enabled for this quiz")
	}
	return c.quizBoard(q.ID, quizBoardRows)
}

// QuizLiveState is what a participant's page asks for when it cannot rely
// on pushed events: where the hosted quiz is now.
type QuizLiveState struct {
	Status string `json:"status"`
	// Question is the question on screen, if there is one.
	Question *QuizLiveQuestion `json:"question,omitempty"`
	// Answered is true when the participant has answered it.
	Answered bool `json:"answered"`
}

// QuizLiveState reports the state of a participant's hosted quiz.
func (c *Core) QuizLiveState(token string) (*QuizLiveState, error) {
	s, q, err := c.paper(token)
	if err != nil {
		return nil, err
	}
	out := &QuizLiveState{Status: s.Status}
	if !s.active() || q.QuizMode != QuizKahoot || q.Status != QuizPublished {
		return out, nil
	}
	if out.Question = q.liveQuestion(q.LiveQuestionIdx); out.Question != nil {
		var prev struct {
			Selected int  `db:"selected_option"`
			Correct  bool `db:"is_correct"`
			Points   int  `db:"points_earned"`
		}
		err := c.q.GetQuizAnswer.Get(&prev, s.ID, q.LiveQuestionIdx)
		out.Answered = err == nil
	}
	return out, nil
}

// --- hosting ---------------------------------------------------------------

func (c *Core) showQuestion(q *Quiz, idx int) error {
	if idx < 0 || idx >= len(q.Questions) {
		return Invalid("Invalid question index: %d", idx)
	}
	if _, err := c.q.SetQuizLive.Exec(q.ID, idx, c.now()); err != nil {
		return err
	}
	c.send(QuizTopic(q.ShortUUID), "quiz_question", q.liveQuestion(idx))
	return nil
}

// QuizStart is what the host gets on starting: the questions with keys.
type QuizStart struct {
	Started          bool                `json:"started"`
	ParticipantCount int                 `json:"participant_count"`
	Questions        []QuizPaperQuestion `json:"questions"`
}

// HostStartQuiz starts a hosted quiz: everyone waiting begins, and the
// first question goes up.
func (c *Core) HostStartQuiz(u *models.User, uuid string) (*QuizStart, error) {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return nil, err
	}
	if len(q.Questions) == 0 {
		return nil, Invalid("This quiz has no questions")
	}
	res, err := c.q.StartQuizSubmissions.Exec(q.ID, c.now())
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if err := c.showQuestion(q, 0); err != nil {
		return nil, err
	}
	out := &QuizStart{Started: true, ParticipantCount: int(n), Questions: []QuizPaperQuestion{}}
	for i := range q.Questions {
		out.Questions = append(out.Questions, q.paperQuestion(i, true))
	}
	return out, nil
}

// HostNextQuestion puts a question up for everyone.
func (c *Core) HostNextQuestion(u *models.User, uuid string, idx int) error {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return err
	}
	if q.LiveQuestionIdx < 0 {
		return Conflict("The quiz has not been started")
	}
	return c.showQuestion(q, idx)
}

// HostShowLeaderboard shows the current standings to everyone.
func (c *Core) HostShowLeaderboard(u *models.User, uuid string) ([]QuizStanding, error) {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return nil, err
	}
	board, err := c.quizBoard(q.ID, quizBoardRows)
	if err != nil {
		return nil, err
	}
	c.send(QuizTopic(q.ShortUUID), "quiz_leaderboard", map[string]any{"leaderboard": board})
	return board, nil
}

// HostEndQuiz ends a hosted quiz: every open paper is closed and the final
// standings go out.
func (c *Core) HostEndQuiz(u *models.User, uuid string) ([]QuizStanding, error) {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return nil, err
	}
	if _, err := c.q.CompleteQuizSubmissions.Exec(q.ID, c.now(), len(q.Questions), q.MarksPerQuestion*len(q.Questions)); err != nil {
		return nil, err
	}
	if _, err := c.q.SetQuizLive.Exec(q.ID, -1, nil); err != nil {
		return nil, err
	}
	board, err := c.quizBoard(q.ID, quizBoardRows)
	if err != nil {
		return nil, err
	}
	c.send(QuizTopic(q.ShortUUID), "quiz_ended", map[string]any{"leaderboard": board})
	return board, nil
}

// HostRestartQuiz clears the room for another round. The finished round's
// papers are kept, out of play, rather than deleted.
func (c *Core) HostRestartQuiz(u *models.User, uuid string) error {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return err
	}
	if _, err := c.q.ArchiveQuizSubmissions.Exec(q.ID); err != nil {
		return err
	}
	_, err = c.q.SetQuizLive.Exec(q.ID, -1, nil)
	return err
}

// QuizParticipant is a participant as the host's lobby shows them.
type QuizParticipant struct {
	ParticipantName string `db:"participant_name" json:"participant_name"`
	Status          string `db:"status" json:"status"`
	Score           int    `db:"score" json:"score"`
}

// QuizRoom is the host's view of who is in the quiz.
type QuizRoom struct {
	Participants     []QuizParticipant `json:"participants"`
	ParticipantCount int               `json:"participant_count"`
	AnswerCounts     map[int]int       `json:"answer_counts"`
}

// QuizParticipants lists who is in the quiz, for its host.
func (c *Core) QuizParticipants(u *models.User, uuid string) (*QuizRoom, error) {
	q, err := c.hostedQuiz(u, uuid)
	if err != nil {
		return nil, err
	}
	out := &QuizRoom{Participants: []QuizParticipant{}}
	if err := c.q.QueryQuizParticipants.Select(&out.Participants, q.ID); err != nil {
		return nil, err
	}
	out.ParticipantCount = len(out.Participants)
	out.AnswerCounts = c.quizAnswerCounts(q.ID)
	return out, nil
}
