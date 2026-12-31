package core_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// paper creates an exam of two one-mark choice questions (answer "1" is
// right, "2" wrong) that anyone passes with one of them. tweak may adjust it.
func paper(t *testing.T, c *core.Core, title string, tweak func(*core.ExamInput)) *models.Exam {
	t.Helper()
	cat := "Cat for " + title
	mkCategory(t, c, staff, cat)
	fill(t, c, staff, cat, 2, 1)
	in := examIn(title, row(cat, 2, 1))
	in.PassPercentage = ff(50)
	if tweak != nil {
		tweak(&in)
	}
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	return e
}

// enrol registers a new user for a schedule and returns them with their
// submission id.
func enrol(t *testing.T, c *core.Core, schedule, email string) (*models.User, string) {
	t.Helper()
	mkUser(t, c, email)
	res, err := c.AddCandidates(staff, schedule, []string{email}, "")
	noErr(t, err)
	if res.Added != 1 {
		t.Fatalf("enrol %s: %+v", email, res)
	}
	u, err := c.GetUserByEmail(email)
	noErr(t, err)
	list, err := c.ScheduleCandidates(staff, schedule)
	noErr(t, err)
	for _, r := range list {
		if r.Candidate == email && r.Status == models.SubRegistered {
			return u, r.ID
		}
	}
	t.Fatalf("no submission for %s", email)
	return nil, ""
}

// boss is a staff user, used to read submissions back.
func boss(t *testing.T, c *core.Core) *models.User {
	t.Helper()
	u, err := c.GetUserByEmail("boss@example.com")
	if err != nil {
		u = mkUser(t, c, "boss@example.com", models.RoleManager)
	}
	return u
}

func sub(t *testing.T, c *core.Core, id string) *models.Submission {
	t.Helper()
	s, err := c.Submission(boss(t, c), id)
	noErr(t, err)
	return s
}

func wantMsg(t *testing.T, err error, code int, part string) {
	t.Helper()
	wantCode(t, err, code)
	if !strings.Contains(err.Error(), part) {
		t.Fatalf("error %q does not mention %q", err, part)
	}
}

// --- pure rules ------------------------------------------------------------

func TestSubmissionEnd(t *testing.T) {
	start := time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)
	began := start.Add(26 * time.Hour)
	fixed := &models.Schedule{StartDateTime: models.NewDateTime(start), Duration: 60, ScheduleType: models.ScheduleFixed}
	flex := &models.Schedule{StartDateTime: models.NewDateTime(start), Duration: 60, ScheduleType: models.ScheduleFlexible, ScheduleExpireInDays: 2}

	for _, tc := range []struct {
		name string
		s    *models.Schedule
		sub  models.Submission
		want time.Time
	}{
		{"fixed, registered", fixed, models.Submission{Status: models.SubRegistered}, start.Add(time.Hour)},
		// Starting late on a Fixed schedule does not buy more time.
		{"fixed, started late", fixed, models.Submission{Status: models.SubStarted, ExamStartedTime: &began}, start.Add(time.Hour)},
		{"fixed, extra time", fixed, models.Submission{Status: models.SubStarted, AdditionalTimeGiven: 15}, start.Add(75 * time.Minute)},
		// A Flexible registration is good until the window closes.
		{"flexible, registered", flex, models.Submission{Status: models.SubRegistered}, start.Add(49 * time.Hour)},
		// Once started, the candidate's own clock runs.
		{"flexible, started", flex, models.Submission{Status: models.SubStarted, ExamStartedTime: &began}, began.Add(time.Hour)},
		{"flexible, started, extra", flex, models.Submission{Status: models.SubStarted, ExamStartedTime: &began, AdditionalTimeGiven: 10}, began.Add(70 * time.Minute)},
	} {
		if got := core.SubmissionEnd(&tc.sub, tc.s); !got.Equal(tc.want) {
			t.Errorf("%s: end = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestGradeAndNormalizeChoice(t *testing.T) {
	single := &models.Question{Option1: "a", Option2: "b", Option3: "c", IsCorrect2: true, Mark: 3}
	multi := &models.Question{Option1: "a", Option2: "b", Option3: "c", Option4Image: "/uploads/x.png", IsCorrect1: true, IsCorrect3: true, Mark: 2, Multiple: true}

	for _, tc := range []struct {
		q       *models.Question
		in      string
		norm    string
		invalid bool
		correct bool
		mark    float64
	}{
		{single, "2", "2", false, true, 3},
		{single, " 2 ", "2", false, true, 3},
		{single, "1", "1", false, false, 0},
		{single, "", "", false, false, 0},
		{single, "1,2", "", true, false, 0}, // one answer only
		{single, "4", "", true, false, 0},   // no such option
		{single, "5", "", true, false, 0},
		{single, "x", "", true, false, 0},
		{single, "12", "", true, false, 0},
		{multi, "3,1", "1,3", false, true, 2},
		{multi, "1,3,1", "1,3", false, true, 2},
		{multi, "1", "1", false, false, 0}, // partly right is wrong
		{multi, "1,2,3", "1,2,3", false, false, 0},
		{multi, "4", "4", false, false, 0}, // an image-only option exists
		{multi, "1,,3", "", true, false, 0},
	} {
		got, err := core.NormalizeChoiceAnswer(tc.q, tc.in)
		if tc.invalid {
			wantCode(t, err, 400)
			continue
		}
		noErr(t, err)
		if got != tc.norm {
			t.Errorf("normalize(%q) = %q, want %q", tc.in, got, tc.norm)
		}
		if ok, mark := core.GradeChoice(tc.q, got); ok != tc.correct || mark != tc.mark {
			t.Errorf("grade(%q) = %v, %v; want %v, %v", tc.in, ok, mark, tc.correct, tc.mark)
		}
	}
}

func TestScoreAnswers(t *testing.T) {
	exam := &models.Exam{TotalMarks: 10, PassPercentage: 60}
	ans := func(status string, correct bool, mark float64) models.Answer {
		return models.Answer{EvaluationStatus: status, IsCorrect: correct, Mark: mark}
	}
	for _, tc := range []struct {
		name    string
		answers []models.Answer
		want    core.Score
	}{
		{"nothing answered", []models.Answer{ans(models.AnswerNotAttempted, false, 0)},
			core.Score{TotalMarks: 0, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultFailed}},
		{"auto, passed on the mark", []models.Answer{ans(models.AnswerAuto, true, 6), ans(models.AnswerAuto, false, 0)},
			core.Score{TotalMarks: 6, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultPassed}},
		{"auto, failed", []models.Answer{ans(models.AnswerAuto, true, 5)},
			core.Score{TotalMarks: 5, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultFailed}},
		// A mark on an answer graded wrong never counts.
		{"wrong auto answer with a stray mark", []models.Answer{ans(models.AnswerAuto, false, 9)},
			core.Score{TotalMarks: 0, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultFailed}},
		{"awaiting evaluation, undecided", []models.Answer{ans(models.AnswerAuto, true, 4), ans(models.AnswerPending, false, 0)},
			core.Score{TotalMarks: 4, EvaluationStatus: models.EvalPending, ResultStatus: models.ResultNA}},
		{"awaiting evaluation, already passed", []models.Answer{ans(models.AnswerAuto, true, 7), ans(models.AnswerPending, false, 0)},
			core.Score{TotalMarks: 7, EvaluationStatus: models.EvalPending, ResultStatus: models.ResultPassed}},
		{"evaluated", []models.Answer{ans(models.AnswerAuto, true, 4), ans(models.AnswerDone, false, 2.5)},
			core.Score{TotalMarks: 6.5, EvaluationStatus: models.EvalNA, ResultStatus: models.ResultPassed}},
	} {
		if got := core.ScoreAnswers(exam, tc.answers); got != tc.want {
			t.Errorf("%s: %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestAttentionScore(t *testing.T) {
	hour := time.Hour
	for _, tc := range []struct {
		name             string
		elapsed          time.Duration
		away, distracted float64
		changes          int
		want             int
	}{
		{"perfect", hour, 0, 0, 0, 100},
		{"within every tolerance", hour, 180, 720, 3, 100}, // 5% away, 20% distracted, 3 changes/h
		{"away 15%", hour, 540, 0, 0, 78},                  // (15-5)*5 = 50 off away: 50*.45 + 30 + 25
		{"always away", hour, 3600, 0, 0, 55},              // away score floors at 0
		{"many face changes", hour, 0, 0, 13, 70},          // (13-3)*15 = 150 off: floors at 0 → 45 + 0 + 25
		{"distracted half the time", hour, 0, 1800, 0, 85}, // (50-20)*2 = 60 off: 45 + 30 + 10
		{"everything bad", hour, 3600, 3600, 100, 0},
		{"no time elapsed", 0, 10, 10, 1, 0},
		{"clock went backwards", -time.Minute, 0, 0, 0, 0},
		// The same counters weigh more in a shorter sitting.
		{"short sitting", 10 * time.Minute, 90, 0, 0, 78},
	} {
		if got := core.AttentionScore(tc.elapsed, tc.away, tc.distracted, tc.changes); got != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestHelpEmbedURL(t *testing.T) {
	for _, tc := range []struct{ kind, link, want string }{
		{"YouTube Video", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"},
		{"YouTube Video", "https://youtu.be/dQw4w9WgXcQ/", "https://www.youtube-nocookie.com/embed/dQw4w9WgXcQ"},
		{"YouTube Video", "https://example.com/video", ""},
		{"Google Slides", "https://docs.google.com/presentation/d/abc/edit", "https://docs.google.com/presentation/d/abc/embed"},
		{"Google Slides", "https://docs.google.com/presentation/d/abc/embed", "https://docs.google.com/presentation/d/abc/embed"},
		// Only Google's own presentation URLs may be framed.
		{"Google Slides", "https://evil.example/presentation/d/abc/edit", ""},
		{"Google Slides", "javascript:alert(1)", ""},
		{"Text", "https://www.youtube.com/watch?v=dQw4w9WgXcQ", ""},
		{"YouTube Video", "", ""},
	} {
		q := &models.Question{HelpType: tc.kind, HelpLink: tc.link}
		if got := core.HelpEmbedURL(q); got != tc.want {
			t.Errorf("%s %q: %q, want %q", tc.kind, tc.link, got, tc.want)
		}
	}
}

// --- lifecycle -------------------------------------------------------------

func TestStartExam(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, otherID := enrol(t, c, s.ID, "b@example.com")

	// Not before the schedule opens.
	_, err = c.StartExam(u, id)
	wantMsg(t, err, 400, "can be started only after")
	// Not someone else's submission, and not an unknown one.
	_, err = c.StartExam(other, id)
	wantCode(t, err, 403)
	_, err = c.StartExam(u, "nope")
	wantCode(t, err, 404)
	// Nothing can be read or answered before starting.
	_, err = c.PaperQuestion(u, id, 1)
	wantMsg(t, err, 400, "not started")

	clock.Advance(70 * time.Minute) // ten minutes in
	end, err := c.StartExam(u, id)
	noErr(t, err)
	if want := s.StartDateTime.Add(time.Hour); !end.Equal(want) {
		t.Fatalf("end = %v, want %v", end, want)
	}
	got := sub(t, c, id)
	if got.Status != models.SubStarted || got.ExamStartedTime == nil || !got.ExamStartedTime.Equal(clock.Now()) {
		t.Fatalf("after start: %+v", got)
	}
	if !events.has(fmt.Sprint(proctor.ID), core.EventSubmissionStatus, id, "Started") {
		t.Fatalf("proctor not told about the start: %v", events.sent)
	}
	// The paper is laid out.
	o, err := c.ExamOverview(u, id)
	noErr(t, err)
	if o.TotalQuestions != 2 || o.TotalNotAttempted != 2 || len(o.Submitted) != 0 {
		t.Fatalf("overview: %+v", o)
	}

	// Starting again (a reload, a second tab) changes nothing.
	clock.Advance(5 * time.Minute)
	end2, err := c.StartExam(u, id)
	noErr(t, err)
	if !end2.Equal(end) || !sub(t, c, id).ExamStartedTime.Equal(*got.ExamStartedTime) {
		t.Fatal("second start changed the submission")
	}

	// Too late: the registration lapses instead of starting.
	clock.Advance(time.Hour)
	_, err = c.StartExam(other, otherID)
	wantMsg(t, err, 400, "has ended")
	if st := sub(t, c, otherID); st.Status != models.SubNotAttempted || st.ResultStatus != models.ResultFailed {
		t.Fatalf("late start: %+v", st)
	}
	// And the paper that was under way is submitted by the same check.
	_, err = c.StartExam(u, id)
	wantMsg(t, err, 400, "has ended")
	if st := sub(t, c, id); st.Status != models.SubSubmitted {
		t.Fatalf("expired paper: %+v", st)
	}
	_, err = c.StartExam(u, id)
	wantMsg(t, err, 400, "submitted")
}

func TestStartExamWithoutQuestions(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	_, err := tdb.DB.Exec(`DELETE FROM exam_questions WHERE exam_id = $1`, e.ID)
	noErr(t, err)

	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, id)
	wantMsg(t, err, 400, "no questions")
	if st := sub(t, c, id); st.Status != models.SubRegistered {
		t.Fatalf("status: %s", st.Status)
	}
}

func TestFlexibleScheduleTiming(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s, err := c.SaveSchedule(staff, core.ScheduleInput{ScheduleName: "flex", Exam: e.ID, StartDateTime: sp(at(1)),
		ScheduleType: sp(models.ScheduleFlexible), ScheduleExpireInDays: fi(2)})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	late, lateID := enrol(t, c, s.ID, "late@example.com")
	_, never := enrol(t, c, s.ID, "never@example.com")

	// A day into the window the candidate still gets the full hour.
	clock.Advance(25 * time.Hour)
	end, err := c.StartExam(u, id)
	noErr(t, err)
	if want := clock.Now().Add(time.Hour); !end.Equal(want) {
		t.Fatalf("end = %v, want %v", end, want)
	}
	// Extra time from the proctor extends their own clock.
	_, err = tdb.DB.Exec(`UPDATE submissions SET additional_time_given = 30 WHERE id = $1`, id)
	noErr(t, err)
	clock.Advance(80 * time.Minute)
	_, err = c.PaperQuestion(u, id, 1)
	noErr(t, err)
	n, err := c.Sweep(100)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("sweep closed %d submissions that are not due", n)
	}
	clock.Advance(11 * time.Minute)
	_, err = c.PaperQuestion(u, id, 1)
	wantMsg(t, err, 400, "has ended")

	// Starting in the last minute of the window still gets the full hour.
	clock.Set(s.StartDateTime.Add(48*time.Hour + 59*time.Minute))
	end, err = c.StartExam(late, lateID)
	noErr(t, err)
	if want := clock.Now().Add(time.Hour); !end.Equal(want) {
		t.Fatalf("late end = %v, want %v", end, want)
	}

	// The registration never used lapses when the window closes.
	clock.Set(s.StartDateTime.Add(49*time.Hour + time.Second))
	n, err = c.Sweep(100)
	noErr(t, err)
	if n != 1 || sub(t, c, never).Status != models.SubNotAttempted || sub(t, c, lateID).Status != models.SubStarted {
		t.Fatalf("sweep closed %d; never=%s late=%s", n, sub(t, c, never).Status, sub(t, c, lateID).Status)
	}
}

func TestRandomizedPapersDifferButStayPut(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Big")
	fill(t, c, staff, "Big", 12, 1)
	in := examIn("Shuffled", row("Big", 12, 1))
	in.RandomizeQuestions = fb(true)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	clock.Advance(61 * time.Minute)

	order := func(u *models.User, id string) string {
		var names []string
		for i := 1; i <= 12; i++ {
			q, err := c.PaperQuestion(u, id, i)
			noErr(t, err)
			names = append(names, q.Name)
		}
		return strings.Join(names, ",")
	}
	seen := map[string]bool{}
	for i := 0; i < 4; i++ {
		u, id := enrol(t, c, s.ID, fmt.Sprintf("c%d@example.com", i))
		_, err := c.StartExam(u, id)
		noErr(t, err)
		first := order(u, id)
		// The order is fixed once laid out.
		_, err = c.StartExam(u, id)
		noErr(t, err)
		if order(u, id) != first {
			t.Fatal("paper order changed between requests")
		}
		seen[first] = true
	}
	// Four identical shuffles of 12 questions would be a 1 in 10^25 event.
	if len(seen) < 2 {
		t.Fatal("every candidate got the same order")
	}
}

// --- answering and scoring -------------------------------------------------

func TestAnswerFlowAndResult(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", func(in *core.ExamInput) { in.ShowResult = sp(models.ShowAfterSubmission) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, otherID := enrol(t, c, s.ID, "b@example.com")
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	_, err = c.StartExam(other, otherID)
	noErr(t, err)

	q1, err := c.PaperQuestion(u, id, 1)
	noErr(t, err)
	// The candidate's view never carries the answer key.
	raw, _ := json.Marshal(q1)
	for _, leak := range []string{"is_correct", "explanation", "possibility", `"mark"`} {
		if strings.Contains(string(raw), leak) {
			t.Fatalf("question view leaks %s: %s", leak, raw)
		}
	}
	if q1.QsNo != 1 || q1.Type != models.TypeChoices || q1.Option1 != "right" || q1.Answer != "" || q1.HelpQuiz == nil {
		t.Fatalf("question view: %+v", q1)
	}
	q2, err := c.PaperQuestion(u, id, 2)
	noErr(t, err)

	// Reading is limited to the candidate's own paper and its questions.
	_, err = c.PaperQuestion(other, id, 1)
	wantCode(t, err, 403)
	for _, n := range []int{0, 3, -1} {
		_, err = c.PaperQuestion(u, id, n)
		wantMsg(t, err, 400, "Invalid question number")
	}

	// Saving: wrong question for the number, unknown question, bad option.
	_, err = c.SubmitAnswer(u, id, q2.Name, 1, "1", false)
	wantMsg(t, err, 400, "Invalid question")
	_, err = c.SubmitAnswer(u, id, "ghost", 0, "1", false)
	wantMsg(t, err, 400, "Invalid question")
	_, err = c.SubmitAnswer(u, id, q1.Name, 1, "3", false)
	wantMsg(t, err, 400, "Invalid answer")
	_, err = c.SubmitAnswer(other, id, q1.Name, 1, "1", false)
	wantCode(t, err, 403)

	res, err := c.SubmitAnswer(u, id, q1.Name, 1, "1", false)
	noErr(t, err)
	// Correctness is not revealed during the exam.
	if res.QsNo != 1 || res.QsName != q1.Name || res.IsCorrect != nil {
		t.Fatalf("answer result: %+v", res)
	}
	// The question number is optional; the question id is enough.
	_, err = c.SubmitAnswer(u, id, q2.Name, 0, "2", true)
	noErr(t, err)

	again, err := c.PaperQuestion(u, id, 2)
	noErr(t, err)
	if again.Answer != "2" || !again.MarkedForLater {
		t.Fatalf("saved answer not returned: %+v", again)
	}
	o, err := c.ExamOverview(u, id)
	noErr(t, err)
	if o.TotalAnswered != 1 || o.TotalMarkedForLater != 1 || o.TotalNotAttempted != 0 ||
		o.Submitted[1].Answer != "1" || !o.Submitted[2].MarkedForLater {
		t.Fatalf("overview: %+v", o)
	}
	// Another candidate cannot see the palette; staff can.
	_, err = c.ExamOverview(other, id)
	wantCode(t, err, 403)
	_, err = c.ExamOverview(boss(t, c), id)
	noErr(t, err)

	// An answer can be changed until the paper is submitted.
	_, err = c.SubmitAnswer(u, id, q2.Name, 2, "", false)
	noErr(t, err)

	_, err = c.EndExam(other, id)
	wantCode(t, err, 403)
	show, err := c.EndExam(u, id)
	noErr(t, err)
	if !show {
		t.Fatal("result should be shown straight after submission")
	}
	got := sub(t, c, id)
	if got.Status != models.SubSubmitted || got.TotalMarks != 1 || got.ResultStatus != models.ResultPassed ||
		got.EvaluationStatus != models.EvalNA || got.ExamSubmittedTime == nil {
		t.Fatalf("submitted: %+v", got)
	}
	// Ending twice is harmless; nothing more can be saved.
	show, err = c.EndExam(u, id)
	noErr(t, err)
	if !show {
		t.Fatal("second end should report the same")
	}
	_, err = c.SubmitAnswer(u, id, q1.Name, 1, "2", false)
	wantMsg(t, err, 400, "submitted")
	_, err = c.PaperQuestion(u, id, 1)
	wantMsg(t, err, 400, "submitted")
	if sub(t, c, id).TotalMarks != 1 {
		t.Fatal("marks changed after submission")
	}

	// The other candidate answers nothing and fails.
	_, err = c.EndExam(other, otherID)
	noErr(t, err)
	if st := sub(t, c, otherID); st.TotalMarks != 0 || st.ResultStatus != models.ResultFailed {
		t.Fatalf("empty paper: %+v", st)
	}
}

func TestWrittenAnswersAwaitEvaluation(t *testing.T) {
	c := setup(t)
	mkCategory(t, c, staff, "Mix")
	_, err := c.CreateQuestion(staff, choiceQ("Mix", "choose", 1))
	noErr(t, err)
	helped := choiceQ("Mix", "choose with help", 1)
	helped.HelpShow, helped.HelpType, helped.HelpText = sp("After wrong answer"), sp("Text"), sp("<p>Read this</p>")
	_, err = c.CreateQuestion(staff, helped)
	noErr(t, err)
	_, err = c.CreateQuestion(staff, inputQ("Mix", "explain", 2))
	noErr(t, err)
	in := examIn("Mixed", row("Mix", 2, 1), row("Mix", 1, 2))
	in.QuestionType, in.PassPercentage = sp(models.TypeMixed), ff(75)
	in.ShowResult = sp(models.ShowAfterSubmission)
	e, err := c.SaveExam(staff, "", in)
	noErr(t, err)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, id)
	noErr(t, err)

	for i := 1; i <= 3; i++ {
		q, err := c.PaperQuestion(u, id, i)
		noErr(t, err)
		switch {
		case q.Type == models.TypeUserInput:
			_, err = c.SubmitAnswer(u, id, q.Name, i, strings.Repeat("x", 20001), false)
			wantMsg(t, err, 400, "too long")
			res, err := c.SubmitAnswer(u, id, q.Name, i, "  my essay  ", false)
			noErr(t, err)
			if res.IsCorrect != nil {
				t.Fatal("a written answer has no correctness")
			}
			back, err := c.PaperQuestion(u, id, i)
			noErr(t, err)
			if back.Answer != "my essay" {
				t.Fatalf("written answer: %q", back.Answer)
			}
		case q.HelpShow == "After wrong answer":
			// Help that depends on a wrong answer needs the page to know.
			if q.HelpText != "<p>Read this</p>" || q.HelpMinimumReadingTime != 15 {
				t.Fatalf("help not sent: %+v", q)
			}
			res, err := c.SubmitAnswer(u, id, q.Name, i, "2", false)
			noErr(t, err)
			if res.IsCorrect == nil || *res.IsCorrect != 0 {
				t.Fatalf("wrong answer flag: %+v", res.IsCorrect)
			}
			res, err = c.SubmitAnswer(u, id, q.Name, i, "1", false)
			noErr(t, err)
			if res.IsCorrect == nil || *res.IsCorrect != 1 {
				t.Fatalf("right answer flag: %+v", res.IsCorrect)
			}
		default:
			if q.HelpText != "" {
				t.Fatal("help sent for a question that shows none")
			}
			_, err = c.SubmitAnswer(u, id, q.Name, i, "1", false)
			noErr(t, err)
		}
	}

	show, err := c.EndExam(u, id)
	noErr(t, err)
	// A paper with written answers is never shown before evaluation.
	if show {
		t.Fatal("result shown before evaluation")
	}
	got := sub(t, c, id)
	// 2 of 4 marks so far, pass mark 3: undecided until the essay is marked.
	if got.TotalMarks != 2 || got.EvaluationStatus != models.EvalPending || got.ResultStatus != models.ResultNA {
		t.Fatalf("pending paper: %+v", got)
	}
}

func TestExpiryAndSweep(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	later := mkSchedule(t, c, "later", e.ID, 30)
	u, id := enrol(t, c, s.ID, "a@example.com")
	b, bID := enrol(t, c, s.ID, "b@example.com")
	_, absent := enrol(t, c, s.ID, "absent@example.com")
	_, future := enrol(t, c, later.ID, "future@example.com")
	extra, extraID := enrol(t, c, s.ID, "extra@example.com")
	_, err := tdb.DB.Exec(`UPDATE submissions SET additional_time_given = 20 WHERE id = $1`, extraID)
	noErr(t, err)

	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{u, id}, {b, bID}, {extra, extraID}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
		q, err := c.PaperQuestion(p.u, p.id, 1)
		noErr(t, err)
		_, err = c.SubmitAnswer(p.u, p.id, q.Name, 1, "1", false)
		noErr(t, err)
	}

	// Nothing is due while the exam is on.
	n, err := c.Sweep(100)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("sweep closed %d open submissions", n)
	}

	// Time is up. A late save is refused and the paper is submitted with
	// the marks it had earned, not left hanging.
	clock.Advance(time.Hour)
	_, err = c.SubmitAnswer(u, id, "x", 2, "1", false)
	wantMsg(t, err, 400, "has ended")
	if q, _ := c.PaperQuestion(u, id, 2); q != nil {
		t.Fatal("question served after the end")
	}
	got := sub(t, c, id)
	if got.Status != models.SubSubmitted || got.TotalMarks != 1 || got.ResultStatus != models.ResultPassed {
		t.Fatalf("auto-submitted: %+v", got)
	}

	// The sweeper closes the rest without anyone visiting: b's paper is
	// submitted, the no-show is marked, the candidate with extra time and
	// the future schedule are left alone.
	n, err = c.Sweep(100)
	noErr(t, err)
	if n != 2 {
		t.Fatalf("sweep closed %d, want 2", n)
	}
	if st := sub(t, c, bID); st.Status != models.SubSubmitted || st.TotalMarks != 1 {
		t.Fatalf("swept paper: %+v", st)
	}
	if st := sub(t, c, absent); st.Status != models.SubNotAttempted || st.ResultStatus != models.ResultFailed {
		t.Fatalf("no-show: %+v", st)
	}
	if sub(t, c, extraID).Status != models.SubStarted || sub(t, c, future).Status != models.SubRegistered {
		t.Fatal("sweep closed a submission that was not due")
	}
	_, err = c.PaperQuestion(extra, extraID, 1)
	noErr(t, err)

	// The limit bounds one pass; the next pass picks up the rest.
	clock.Advance(30 * 24 * time.Hour)
	n, err = c.Sweep(1)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("limited sweep closed %d", n)
	}
	n, err = c.Sweep(100)
	noErr(t, err)
	if n != 1 {
		t.Fatalf("second sweep closed %d", n)
	}
	n, err = c.Sweep(100)
	noErr(t, err)
	if n != 0 {
		t.Fatalf("sweep is not idempotent: %d", n)
	}
}

// --- messages and termination ----------------------------------------------

func TestMessages(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	stranger := mkUser(t, c, "stranger@example.com", models.RoleProctor)
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, id)
	noErr(t, err)

	noErr(t, c.PostMessage(u, id, "  hello  ", "", ""))
	clock.Advance(time.Second)
	noErr(t, c.PostMessage(proctor, id, "please look at the screen", models.MsgWarning, ""))
	clock.Advance(time.Second)
	noErr(t, c.PostMessage(u, id, "Candidate exited fullscreen mode", models.MsgWarning, models.WarnFullscreenExit))
	clock.Advance(time.Second)
	noErr(t, c.PostMessage(u, id, "Screen recording stopped by candidate", models.MsgCritical, models.WarnScreenLost))

	// A proctor of some other schedule is nobody here; so is a plain user.
	wantCode(t, c.PostMessage(stranger, id, "hi", "", ""), 403)
	_, err = c.Messages(stranger, id)
	wantCode(t, err, 403)
	wantCode(t, c.PostMessage(u, "nope", "hi", "", ""), 404)
	// Validation.
	wantMsg(t, c.PostMessage(u, id, "   ", "", ""), 400, "required")
	wantMsg(t, c.PostMessage(u, id, strings.Repeat("x", 1001), "", ""), 400, "too long")
	wantMsg(t, c.PostMessage(u, id, "x", "Shout", ""), 400, "message type")
	wantMsg(t, c.PostMessage(u, id, "x", "", "hacked"), 400, "warning type")

	for _, reader := range []*models.User{u, proctor, boss(t, c)} {
		msgs, err := c.Messages(reader, id)
		noErr(t, err)
		if len(msgs) != 4 || msgs[0].Message != "hello" || msgs[0].From != models.FromCandidate ||
			msgs[0].TypeOfMessage != models.MsgGeneral || msgs[0].WarningType != models.WarnOther ||
			msgs[1].From != models.FromProctor || msgs[3].TypeOfMessage != models.MsgCritical {
			t.Fatalf("messages: %+v", msgs)
		}
	}
	// Only warnings count as warnings: not the chat line, not the critical note.
	if n := sub(t, c, id).WarningCount; n != 2 {
		t.Fatalf("warning_count = %d, want 2", n)
	}
	// Each side is told about the other's messages.
	if !events.has(fmt.Sprint(proctor.ID), core.EventMessage, id) || !events.has(fmt.Sprint(u.ID), core.EventMessage, id) {
		t.Fatalf("chat events: %v", events.sent)
	}

	// The exam page cannot flood the chat.
	for i := 0; i < 60; i++ {
		_ = c.PostMessage(u, id, "spam", "", "")
	}
	wantCode(t, c.PostMessage(u, id, "spam", "", ""), 429)
	// The proctor is not held to the candidate's limit.
	noErr(t, c.PostMessage(proctor, id, "calm down", "", ""))

	// Once the paper is in, the conversation is closed but still readable.
	_, err = c.EndExam(u, id)
	noErr(t, err)
	wantCode(t, c.PostMessage(u, id, "one more thing", "", ""), 409)
	wantCode(t, c.PostMessage(proctor, id, "too late", "", ""), 409)
	_, err = c.Messages(u, id)
	noErr(t, err)
}

// The exam page reports that the webcam recording changed quality; the
// server writes the note, as the system, for the proctor only.
func TestRecordingQualityNotes(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, _ := enrol(t, c, s.ID, "b@example.com")
	clock.Advance(61 * time.Minute)

	// Not before the exam is under way.
	wantCode(t, c.PostRecordingQuality(u, id, 1, -1, []string{"small"}), 409)
	_, err = c.StartExam(u, id)
	noErr(t, err)

	noErr(t, c.PostMessage(u, id, "hello", "", ""))
	clock.Advance(time.Second)
	noErr(t, c.PostRecordingQuality(u, id, 1, -1, []string{"small"}))
	clock.Advance(time.Second)
	noErr(t, c.PostRecordingQuality(u, id, 2, 1, []string{"cpu", "frames"}))
	clock.Advance(time.Second)
	noErr(t, c.PostRecordingQuality(u, id, 1, 2, nil))

	// Only the candidate's own page reports; and only what makes sense.
	wantCode(t, c.PostRecordingQuality(proctor, id, 1, 0, nil), 403)
	wantCode(t, c.PostRecordingQuality(other, id, 1, 0, nil), 403)
	wantMsg(t, c.PostRecordingQuality(u, id, 3, 0, nil), 400, "level")
	wantMsg(t, c.PostRecordingQuality(u, id, -1, 0, nil), 400, "level")
	wantMsg(t, c.PostRecordingQuality(u, id, 1, 1, nil), 400, "level")
	wantMsg(t, c.PostRecordingQuality(u, id, 0, -1, nil), 400, "level")
	wantMsg(t, c.PostRecordingQuality(u, id, 1, 0, []string{"<b>hacked</b>"}), 400, "reason")

	want := []string{
		"Recording quality lowered to 360 pixels wide, 6 frames a second: the computer is small.",
		"Recording quality lowered to 320 pixels wide, 4 frames a second: the computer reports heavy CPU load, camera frames are being missed.",
		"Recording quality raised to 360 pixels wide, 6 frames a second.",
	}
	for _, reader := range []*models.User{proctor, boss(t, c)} {
		msgs, err := c.Messages(reader, id)
		noErr(t, err)
		if len(msgs) != 4 || msgs[0].Message != "hello" {
			t.Fatalf("messages: %+v", msgs)
		}
		for i, m := range msgs[1:] {
			if m.Message != want[i] || m.From != models.FromSystem || m.TypeOfMessage != models.MsgGeneral ||
				m.WarningType != models.WarnRecordingQuality {
				t.Fatalf("note %d: %+v", i, m)
			}
		}
	}
	// The candidate sees their chat, not the notes.
	msgs, err := c.Messages(u, id)
	noErr(t, err)
	if len(msgs) != 1 || msgs[0].Message != "hello" {
		t.Fatalf("candidate's messages: %+v", msgs)
	}
	// A note is not a warning.
	if n := sub(t, c, id).WarningCount; n != 0 {
		t.Fatalf("warning_count = %d, want 0", n)
	}
	if !events.has(fmt.Sprint(proctor.ID), core.EventMessage, id) {
		t.Fatalf("the proctor was not told: %v", events.sent)
	}

	// A page cannot flood the notes.
	for i := 0; i < 10; i++ {
		_ = c.PostRecordingQuality(u, id, 1, 0, nil)
	}
	wantCode(t, c.PostRecordingQuality(u, id, 1, 0, nil), 429)

	// Not after the paper is in.
	_, err = c.EndExam(u, id)
	noErr(t, err)
	clock.Advance(time.Minute)
	wantCode(t, c.PostRecordingQuality(u, id, 1, 0, nil), 409)
}

func TestAutomaticTermination(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", func(in *core.ExamInput) { in.MaxWarningCount = fi(3); in.EnableVideoProctoring = fb(true) })
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	tab, tabID := enrol(t, c, s.ID, "tab@example.com")
	early, earlyID := enrol(t, c, s.ID, "early@example.com")
	cam, camID := enrol(t, c, s.ID, "cam@example.com")
	face, faceID := enrol(t, c, s.ID, "face@example.com")
	scr, scrID := enrol(t, c, s.ID, "screen@example.com")

	// Warnings before the exam starts are recorded but end nothing.
	for i := 0; i < 5; i++ {
		noErr(t, c.PostMessage(early, earlyID, "Window closed", models.MsgWarning, models.WarnTabChange))
	}
	if sub(t, c, earlyID).Status != models.SubRegistered {
		t.Fatal("terminated before starting")
	}

	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{tab, tabID}, {cam, camID}, {face, faceID}, {scr, scrID}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
	}

	// The proctor quoting a tab change does not count against the candidate.
	for i := 0; i < 5; i++ {
		noErr(t, c.PostMessage(proctor, tabID, "I saw you switch tabs", models.MsgWarning, models.WarnTabChange))
	}
	// Other kinds of warning do not count towards the tab-change limit.
	for i := 0; i < 5; i++ {
		noErr(t, c.PostMessage(tab, tabID, "Monitor changed", models.MsgWarning, models.WarnMonitorChange))
	}
	noErr(t, c.PostMessage(tab, tabID, "Tab changed 1", models.MsgWarning, models.WarnTabChange))
	noErr(t, c.PostMessage(tab, tabID, "Tab changed 2", models.MsgWarning, models.WarnTabChange))
	if sub(t, c, tabID).Status != models.SubStarted {
		t.Fatal("terminated below the limit")
	}
	noErr(t, c.PostMessage(tab, tabID, "Tab changed 3", models.MsgWarning, models.WarnTabChange))
	got := sub(t, c, tabID)
	if got.Status != models.SubTerminated || got.ExamSubmittedTime == nil || got.ResultStatus != models.ResultNA {
		t.Fatalf("after the third tab change: %+v", got)
	}
	msgs, err := c.Messages(tab, tabID)
	noErr(t, err)
	last := msgs[len(msgs)-1]
	if last.From != models.FromSystem || last.TypeOfMessage != models.MsgCritical || !strings.Contains(last.Message, "excessive tab changes") {
		t.Fatalf("termination notice: %+v", last)
	}
	if !events.has(fmt.Sprint(proctor.ID), core.EventSubmissionStatus, tabID, "Terminated") {
		t.Fatalf("proctor not told: %v", events.sent)
	}
	// A terminated exam takes no more answers or messages.
	_, err = c.PaperQuestion(tab, tabID, 1)
	wantMsg(t, err, 400, "terminated")
	_, err = c.StartExam(tab, tabID)
	wantMsg(t, err, 400, "terminated")
	wantCode(t, c.PostMessage(tab, tabID, "why?", "", ""), 409)
	if _, err := c.EndExam(tab, tabID); err != nil || sub(t, c, tabID).Status != models.SubTerminated {
		t.Fatal("ending a terminated exam changed it")
	}

	// A device lost past its grace period ends the exam at once.
	for _, p := range []struct {
		u    *models.User
		id   string
		kind string
		say  string
	}{
		{cam, camID, models.WarnNoWebcamTimeout, "webcam was disconnected for 60 seconds"},
		{face, faceID, models.WarnNoFaceTimeout, "no face was visible to the camera for 60 seconds"},
		{scr, scrID, models.WarnNoScreenTimeout, "screen recording was not restored"},
	} {
		noErr(t, c.PostMessage(p.u, p.id, "timeout", models.MsgCritical, p.kind))
		if sub(t, c, p.id).Status != models.SubTerminated {
			t.Fatalf("%s did not terminate", p.kind)
		}
		msgs, err := c.Messages(p.u, p.id)
		noErr(t, err)
		if last := msgs[len(msgs)-1]; last.From != models.FromSystem || !strings.Contains(last.Message, p.say) {
			t.Fatalf("%s notice: %+v", p.kind, last)
		}
	}
}

// The exam's proctoring rules choose which other warnings end it.
func TestProctorRules(t *testing.T) {
	c := setup(t)
	strict := paper(t, c, "Strict", func(in *core.ExamInput) {
		in.EnableVideoProctoring = fb(true)
		in.MonitorChangeTerminate, in.MaxMonitorChanges = fb(true), fi(2)
		in.FullscreenExitTerminate, in.MaxFullscreenExits = fb(true), fi(1)
		in.NoWebcamTerminate, in.NoFaceTerminate = fb(false), fb(false)
		in.NoFaceSeconds = fi(30)
	})
	lenient := paper(t, c, "Lenient", func(in *core.ExamInput) { in.EnableVideoProctoring = fb(true) })
	novideo := paper(t, c, "No video", nil)
	ss := mkSchedule(t, c, "strict", strict.ID, 1)
	sl := mkSchedule(t, c, "lenient", lenient.ID, 1)
	sn := mkSchedule(t, c, "novideo", novideo.ID, 1)
	mon, monID := enrol(t, c, ss.ID, "mon@example.com")
	fs, fsID := enrol(t, c, ss.ID, "fs@example.com")
	off, offID := enrol(t, c, ss.ID, "off@example.com")
	len1, len1ID := enrol(t, c, sl.ID, "lenient@example.com")
	nv, nvID := enrol(t, c, sn.ID, "novideo@example.com")
	clock.Advance(61 * time.Minute)
	for _, p := range []struct {
		u  *models.User
		id string
	}{{mon, monID}, {fs, fsID}, {off, offID}, {len1, len1ID}, {nv, nvID}} {
		_, err := c.StartExam(p.u, p.id)
		noErr(t, err)
	}

	// The page is told the rules it times.
	live, err := c.LiveExam(off)
	noErr(t, err)
	if live.NoFaceTerminate || live.NoFaceSeconds != 30 || live.NoWebcamTerminate || !live.MonitorChangeTerminate {
		t.Fatalf("live exam rules: %+v", live.ProctorRules)
	}

	last := func(u *models.User, id string) string {
		msgs, err := c.Messages(u, id)
		noErr(t, err)
		return msgs[len(msgs)-1].Message
	}
	status := func(id string) string { return sub(t, c, id).Status }

	// Counted: the exam ends at the limit, with the count in the notice.
	noErr(t, c.PostMessage(mon, monID, "Monitor changed", models.MsgWarning, models.WarnMonitorChange))
	if status(monID) != models.SubStarted {
		t.Fatal("ended below the monitor limit")
	}
	noErr(t, c.PostMessage(mon, monID, "Monitor changed", models.MsgWarning, models.WarnMonitorChange))
	if status(monID) != models.SubTerminated || !strings.Contains(last(mon, monID), "monitors changed twice") {
		t.Fatalf("monitor limit: %s %q", status(monID), last(mon, monID))
	}
	noErr(t, c.PostMessage(fs, fsID, "Exited fullscreen", models.MsgWarning, models.WarnFullscreenExit))
	if status(fsID) != models.SubTerminated || !strings.Contains(last(fs, fsID), "fullscreen was left once") {
		t.Fatalf("fullscreen limit: %s %q", status(fsID), last(fs, fsID))
	}

	// A timeout whose rule is off is recorded and ends nothing.
	noErr(t, c.PostMessage(off, offID, "timeout", models.MsgCritical, models.WarnNoWebcamTimeout))
	noErr(t, c.PostMessage(off, offID, "timeout", models.MsgCritical, models.WarnNoFaceTimeout))
	if status(offID) != models.SubStarted {
		t.Fatal("a timeout whose rule is off ended the exam")
	}

	// The defaults: monitor changes and fullscreen exits only warn.
	for i := 0; i < 10; i++ {
		noErr(t, c.PostMessage(len1, len1ID, "Monitor changed", models.MsgWarning, models.WarnMonitorChange))
		noErr(t, c.PostMessage(len1, len1ID, "Exited fullscreen", models.MsgWarning, models.WarnFullscreenExit))
	}
	if status(len1ID) != models.SubStarted {
		t.Fatal("default rules ended the exam on monitor or fullscreen warnings")
	}

	// Without video proctoring there is no webcam or face to lose.
	noErr(t, c.PostMessage(nv, nvID, "timeout", models.MsgCritical, models.WarnNoFaceTimeout))
	noErr(t, c.PostMessage(nv, nvID, "timeout", models.MsgCritical, models.WarnNoWebcamTimeout))
	if status(nvID) != models.SubStarted {
		t.Fatal("a face or webcam timeout ended an exam without video proctoring")
	}
}

func TestTerminateExam(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	done, doneID := enrol(t, c, s.ID, "done@example.com")
	_, waitingID := enrol(t, c, s.ID, "waiting@example.com")
	stranger := mkUser(t, c, "stranger@example.com", models.RoleProctor)
	clock.Advance(61 * time.Minute)
	_, err = c.StartExam(u, id)
	noErr(t, err)
	_, err = c.StartExam(done, doneID)
	noErr(t, err)
	_, err = c.EndExam(done, doneID)
	noErr(t, err)

	// Not the candidate, not another proctor, not for an unknown submission.
	wantCode(t, c.TerminateExam(u, id), 403)
	wantCode(t, c.TerminateExam(stranger, id), 403)
	wantCode(t, c.TerminateExam(nil, id), 403)
	wantCode(t, c.TerminateExam(proctor, "nope"), 404)
	if sub(t, c, id).Status != models.SubStarted {
		t.Fatal("a refused termination changed the submission")
	}

	noErr(t, c.TerminateExam(proctor, id))
	if sub(t, c, id).Status != models.SubTerminated {
		t.Fatal("not terminated")
	}
	msgs, err := c.Messages(u, id)
	noErr(t, err)
	if len(msgs) != 1 || msgs[0].From != models.FromSystem || msgs[0].Message != "Exam is terminated." {
		t.Fatalf("notice: %+v", msgs)
	}
	if !events.has(fmt.Sprint(u.ID), core.EventMessage, id) {
		t.Fatal("candidate not told")
	}
	wantCode(t, c.TerminateExam(proctor, id), 409)

	// A submitted paper stays submitted, marks and all.
	wantMsg(t, c.TerminateExam(proctor, doneID), 409, "already submitted")
	if sub(t, c, doneID).Status != models.SubSubmitted {
		t.Fatal("a submitted paper was terminated")
	}
	// Staff can step in, also before the candidate has started.
	noErr(t, c.TerminateExam(boss(t, c), waitingID))
	if sub(t, c, waitingID).Status != models.SubTerminated {
		t.Fatal("staff could not terminate")
	}
}

// --- tracking --------------------------------------------------------------

func TestTracking(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, _ := enrol(t, c, s.ID, "b@example.com")

	info := func(js string) core.TrackingInfo {
		var in core.TrackingInfo
		noErr(t, json.Unmarshal([]byte(js), &in))
		in.ExamSubmission = id
		return in
	}
	batch := info(`{"faceCountChanges": 1, "totalAwayTime": 30, "totalDistractedTime": "12.5", "retinaLocations": [{"x": 0.4, "y": 0.5, "t": 1}]}`)

	// Before the exam starts a batch is dropped.
	noErr(t, c.PostTracking(u, batch))
	if sub(t, c, id).FaceCountChanges != 0 {
		t.Fatal("tracking recorded before the start")
	}

	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	clock.Advance(10 * time.Minute)

	wantCode(t, c.PostTracking(other, batch), 403)
	wantCode(t, c.PostTracking(boss(t, c), batch), 403)
	bad := batch
	bad.ExamSubmission = "nope"
	wantCode(t, c.PostTracking(u, bad), 404)

	// Batches add up; they do not overwrite.
	noErr(t, c.PostTracking(u, batch))
	noErr(t, c.PostTracking(u, batch))
	noErr(t, c.PostTracking(u, info(`{"faceCountChanges": 0, "totalAwayTime": 0, "totalDistractedTime": 0, "retinaLocations": []}`)))
	noErr(t, c.PostTracking(u, info(`{}`)))
	got := sub(t, c, id)
	if got.FaceCountChanges != 2 || got.TotalAwayTime != 60 || got.TotalDistractedTime != 25 {
		t.Fatalf("counters: %+v", got)
	}
	// 60s away of 600s = 10%: 5 points over tolerance, 25 off the away part.
	if want := core.AttentionScore(10*time.Minute, 60, 25, 2); got.AttentionScore != want || want == 100 || want == 0 {
		t.Fatalf("attention score = %d, want %d", got.AttentionScore, want)
	}
	var rows int
	noErr(t, tdb.DB.Get(&rows, `SELECT COUNT(*) FROM gaze_samples WHERE submission_id = $1`, id))
	if rows != 2 {
		t.Fatalf("gaze batches stored: %d, want 2 (empty ones are skipped)", rows)
	}

	// Nonsense is clamped, not trusted.
	noErr(t, c.PostTracking(u, info(`{"faceCountChanges": -5, "totalAwayTime": -100, "totalDistractedTime": 1e12}`)))
	got = sub(t, c, id)
	if got.FaceCountChanges != 2 || got.TotalAwayTime != 60 || got.TotalDistractedTime != 625 {
		t.Fatalf("clamped counters: %+v", got)
	}
	wantMsg(t, c.PostTracking(u, info(`{"retinaLocations": {"x": 1}}`)), 400, "must be a list")
	big := info(`{}`)
	big.RetinaLocations = json.RawMessage("[" + strings.Repeat(`{"x":0.123456,"y":0.123456},`, 3000) + `{}]`)
	wantMsg(t, c.PostTracking(u, big), 400, "Too much gaze data")

	// The page cannot hammer the endpoint.
	for i := 0; i < 30; i++ {
		_ = c.PostTracking(u, info(`{}`))
	}
	wantCode(t, c.PostTracking(u, info(`{}`)), 429)

	// On submission the score is settled over the whole sitting.
	clock.Advance(20 * time.Minute)
	_, err = c.EndExam(u, id)
	noErr(t, err)
	got = sub(t, c, id)
	if want := core.AttentionScore(30*time.Minute, 60, 625, 2); got.AttentionScore != want {
		t.Fatalf("final attention score = %d, want %d", got.AttentionScore, want)
	}
	// And later batches are dropped.
	clock.Advance(2 * time.Minute)
	noErr(t, c.PostTracking(u, batch))
	if sub(t, c, id).FaceCountChanges != 2 {
		t.Fatal("tracking recorded after submission")
	}
}

// --- which exam to show ----------------------------------------------------

func TestLiveExam(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", func(in *core.ExamInput) {
		in.Instructions = sp("<p>Read carefully</p>")
		in.EnableCalculator, in.EnableChat = fb(true), fb(true)
	})
	u := mkUser(t, c, "a@example.com")
	register := func(schedule string) string {
		t.Helper()
		_, err := c.AddCandidates(staff, schedule, []string{"a@example.com"}, "")
		noErr(t, err)
		list, err := c.ScheduleCandidates(staff, schedule)
		noErr(t, err)
		return list[0].ID
	}

	// Nothing registered.
	le, err := c.LiveExam(u)
	noErr(t, err)
	if le != nil {
		t.Fatalf("live exam for a user with none: %+v", le)
	}

	// Two upcoming: the nearer one is offered, not live.
	far := mkSchedule(t, c, "far", e.ID, 8)
	near := mkSchedule(t, c, "near", e.ID, 2)
	farID, nearID := register(far.ID), register(near.ID)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le == nil || le.ExamSubmission != nearID || le.IsLive || le.ScheduleStatus != models.StatusUpcoming || le.EndTime != nil {
		t.Fatalf("upcoming: %+v", le)
	}

	// The near one opens: live, paper laid out, exam settings attached.
	clock.Advance(2*time.Hour + time.Minute)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le.ExamSubmission != nearID || !le.IsLive || le.ScheduleStatus != models.StatusOngoing ||
		le.SubmissionStatus != models.SubRegistered || le.Title != "Net" || le.Exam != e.ID || le.Name != e.ID ||
		le.Instructions != "<p>Read carefully</p>" || !le.EnableCalculator || !le.EnableChat || le.EnableVideoProctoring ||
		!le.DisableCopyPaste || le.Duration != 60 || le.CurrentQs != 1 || le.ExamMode != "Exam" ||
		le.ScheduleType != models.ScheduleFixed || !le.StartTime.Equal(near.StartDateTime.Time) {
		t.Fatalf("open: %+v", le)
	}
	o, err := c.ExamOverview(u, nearID)
	noErr(t, err)
	if o.TotalQuestions != 2 {
		t.Fatal("paper not prepared when the exam opened")
	}

	// Under way: the end time and the question to resume at.
	_, err = c.StartExam(u, nearID)
	noErr(t, err)
	q, err := c.PaperQuestion(u, nearID, 2)
	noErr(t, err)
	_, err = c.SubmitAnswer(u, nearID, q.Name, 2, "1", false)
	noErr(t, err)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le.SubmissionStatus != models.SubStarted || le.EndTime == nil || !le.EndTime.Equal(near.StartDateTime.Add(time.Hour)) || le.CurrentQs != 2 {
		t.Fatalf("started: %+v", le)
	}

	// Its time runs out: it is submitted on the way, and the far one,
	// still upcoming, is what is left.
	clock.Advance(time.Hour)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le == nil || le.ExamSubmission != farID || le.IsLive {
		t.Fatalf("after expiry: %+v", le)
	}
	if st := sub(t, c, nearID); st.Status != models.SubSubmitted || st.TotalMarks != 1 {
		t.Fatalf("expired paper: %+v", st)
	}

	// Two open at once: the one that opened most recently. One under way
	// beats both.
	clock.Set(far.StartDateTime.Add(-90 * time.Minute))
	overlap := mkSchedule(t, c, "overlap", e.ID, 2) // opens 30 minutes after far
	overlapID := register(overlap.ID)
	clock.Set(overlap.StartDateTime.Add(time.Minute))
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le.ExamSubmission != overlapID || !le.IsLive {
		t.Fatalf("two open: %+v", le)
	}
	_, err = c.StartExam(u, farID)
	noErr(t, err)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le.ExamSubmission != farID || le.SubmissionStatus != models.SubStarted {
		t.Fatalf("started should win: %+v", le)
	}

	// Everything over: nothing to show, nothing left open.
	clock.Advance(3 * time.Hour)
	le, err = c.LiveExam(u)
	noErr(t, err)
	if le != nil {
		t.Fatalf("after everything: %+v", le)
	}
	if sub(t, c, farID).Status != models.SubSubmitted || sub(t, c, overlapID).Status != models.SubNotAttempted {
		t.Fatal("open submissions left behind")
	}
}

func TestSubmissionAccess(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	proctor := mkUser(t, c, "proctor@example.com")
	_, err := c.SetScheduleExaminers(staff, s.ID, []core.ExaminerInput{{Examiner: "proctor@example.com", CanProctor: true}})
	noErr(t, err)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, _ := enrol(t, c, s.ID, "b@example.com")

	for _, who := range []*models.User{u, proctor, boss(t, c)} {
		got, err := c.Submission(who, id)
		noErr(t, err)
		if got.Candidate != "a@example.com" || got.AssignedProctor == nil || *got.AssignedProctor != "proctor@example.com" || got.ScheduleID != s.ID {
			t.Fatalf("submission: %+v", got)
		}
	}
	_, err = c.Submission(other, id)
	wantCode(t, err, 403)
	_, err = c.Submission(nil, id)
	wantCode(t, err, 403)
	_, err = c.Submission(u, "nope")
	wantCode(t, err, 404)
}

// An answer saved while the paper is being closed is either counted in the
// total or refused; it is never stored and left out of the marks.
func TestAnswerDuringCloseIsCountedOrRefused(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	clock.Advance(61 * time.Minute)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	q1, err := c.PaperQuestion(u, id, 1)
	noErr(t, err)
	q2, err := c.PaperQuestion(u, id, 2)
	noErr(t, err)
	_, err = c.SubmitAnswer(u, id, q1.Name, 1, "1", false)
	noErr(t, err)

	// Between the scoring read and the close, the candidate saves a right
	// answer to the second question. A fixed close holds the save back
	// until it is done, so wait only a moment for it.
	var late error
	done := make(chan struct{})
	var once sync.Once
	c.SetAfterScore(func(string) {
		once.Do(func() {
			go func() {
				defer close(done)
				_, late = c.SubmitAnswer(u, id, q2.Name, 2, "1", false)
			}()
			select {
			case <-done:
			case <-time.After(300 * time.Millisecond):
			}
		})
	})
	_, err = c.EndExam(u, id)
	noErr(t, err)
	<-done

	got := sub(t, c, id)
	if got.Status != models.SubSubmitted {
		t.Fatalf("not submitted: %+v", got)
	}
	o, err := c.ExamOverview(boss(t, c), id)
	noErr(t, err)
	_, stored := o.Submitted[2]
	switch {
	case late == nil && got.TotalMarks != 2:
		t.Fatalf("late answer saved but not counted: total %v", got.TotalMarks)
	case late != nil && stored:
		t.Fatalf("late answer refused (%v) but stored: %+v", late, o.Submitted[2])
	case late != nil && got.TotalMarks != 1:
		t.Fatalf("total after a refused answer: %v", got.TotalMarks)
	}
}

// A submission that fails to close every time does not stop the sweeper
// from closing the others, nor break the pages that sweep before they show.
func TestSweepSkipsAFailingPaper(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Net", nil)
	s := mkSchedule(t, c, "sched", e.ID, 1)
	var ids []string
	for i := range 6 {
		_, id := enrol(t, c, s.ID, fmt.Sprintf("n%d@example.com", i))
		ids = append(ids, id)
	}
	// The due list is in id order: break the first, so every other paper
	// comes after it.
	slices.Sort(ids)
	bad := ids[0]
	c.SetCloseFault(func(id string) error {
		if id == bad {
			return errors.New("broken row")
		}
		return nil
	})
	clock.Advance(3 * time.Hour) // the schedule is long over; nobody came

	n, err := c.Sweep(100)
	if n != 5 {
		t.Fatalf("closed %d, want the 5 good papers", n)
	}
	if err == nil || !strings.Contains(err.Error(), bad) {
		t.Fatalf("error %v does not name the failing paper %s", err, bad)
	}
	for _, id := range ids[1:] {
		if st := sub(t, c, id).Status; st != models.SubNotAttempted {
			t.Errorf("%s: %s, want Not Attempted", id, st)
		}
	}
	if st := sub(t, c, bad).Status; st != models.SubRegistered {
		t.Fatalf("failing paper: %s", st)
	}

	// A small batch still gets past it: the failure does not take a slot.
	for _, id := range ids[1:] {
		_, err := tdb.DB.Exec(`UPDATE submissions SET status = 'Registered' WHERE id = $1`, id)
		noErr(t, err)
	}
	if n, _ := c.Sweep(2); n != 2 {
		t.Fatalf("batch of 2 closed %d", n)
	}

	// Pages that sweep before they show still work.
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	rows, err := c.ExportResults(admin, s.ID)
	noErr(t, err)
	if len(rows) != 7 {
		t.Fatalf("export: %d rows, want a header and 6 papers", len(rows))
	}
	_, err = c.ScheduleBoard(admin, s.ID)
	noErr(t, err)
	_, err = c.ProctorArchive(admin, s.ID)
	noErr(t, err)
}
