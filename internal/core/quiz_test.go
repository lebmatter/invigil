package core_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

func qb(b bool) *core.FlexBool { v := core.FlexBool(b); return &v }

// quizQ is a question whose right answer is option right.
func quizQ(text string, right int) core.QuizQuestion {
	q := core.QuizQuestion{Question: text, Option1: "one", Option2: "two", Option3: "three"}
	q.IsCorrect1, q.IsCorrect2, q.IsCorrect3 = right == 1, right == 2, right == 3
	return q
}

// mkQuiz saves a published three-question quiz (right answers 1, 2, 3).
func mkQuiz(t *testing.T, c *core.Core, sc core.Scope, title string, tweak func(*core.QuizInput)) *core.Quiz {
	t.Helper()
	qs := []core.QuizQuestion{quizQ("first", 1), quizQ("second", 2), quizQ("third", 3)}
	in := core.QuizInput{Title: sp(title), Status: sp(core.QuizPublished), PinCode: sp("4321"), Questions: &qs}
	if tweak != nil {
		tweak(&in)
	}
	q, err := c.SaveQuiz(sc, in)
	noErr(t, err)
	return q
}

func kahoot(in *core.QuizInput) {
	in.QuizMode, in.TimerEnabled, in.TimerSeconds, in.MarksPerQuestion = sp(core.QuizKahoot), qb(true), fi(20), fi(100)
}

func TestSaveQuiz(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	beta := mkPartner(t, c, "Beta")

	q, err := c.SaveQuiz(staff, core.QuizInput{Title: sp("  Friday   Fun ")})
	noErr(t, err)
	if q.ID != "friday-fun" || q.Title != "Friday Fun" || q.Status != core.QuizDraft || q.QuizMode != core.QuizSimple ||
		q.AccessType != core.QuizAccessPIN || len(q.ShortUUID) != 8 || q.TimerSeconds != 30 || q.MarksPerQuestion != 1 ||
		!q.ShowCorrectAfterAnswer || q.PartnerID != nil {
		t.Fatalf("new quiz: %+v", q)
	}
	again, err := c.SaveQuiz(acme, core.QuizInput{Title: sp("Friday Fun")})
	noErr(t, err)
	if again.ID != "friday-fun-2" || again.PartnerID == nil || *again.PartnerID != acme.Partner {
		t.Fatalf("second quiz: %+v", again)
	}

	bad := func(name string, in core.QuizInput) {
		t.Helper()
		if _, err := c.SaveQuiz(staff, in); core.ErrCode(err) != 400 {
			t.Errorf("%s: %v", name, err)
		}
	}
	one := []core.QuizQuestion{quizQ("q", 1)}
	two := quizQ("q", 1)
	two.IsCorrect2 = true
	none := quizQ("q", 0)
	empty := core.QuizQuestion{Question: "q", Option1: "a", Option2: "b", IsCorrect3: true}
	gap := core.QuizQuestion{Question: "q", Option1: "a", Option2: "b", Option4: "d", IsCorrect1: true}
	img := quizQ("q", 1)
	img.QuestionImage = "https://elsewhere.example.com/x.png"
	many := make([]core.QuizQuestion, core.MaxQuizQuestions+1)
	for i := range many {
		many[i] = quizQ("q", 1)
	}
	bad("no title", core.QuizInput{Title: sp(" ")})
	bad("mode", core.QuizInput{Title: sp("x"), QuizMode: sp("Jeopardy")})
	bad("status", core.QuizInput{Title: sp("x"), Status: sp("Live")})
	bad("access", core.QuizInput{Title: sp("x"), AccessType: sp("Open")})
	bad("theme", core.QuizInput{Title: sp("x"), Theme: sp("Plaid")})
	bad("timer", core.QuizInput{Title: sp("x"), TimerSeconds: fi(2)})
	bad("marks", core.QuizInput{Title: sp("x"), MarksPerQuestion: fi(0)})
	bad("short pin", core.QuizInput{Title: sp("x"), PinCode: sp("12")})
	bad("worded pin", core.QuizInput{Title: sp("x"), PinCode: sp("abcd")})
	bad("image", core.QuizInput{Title: sp("x"), Image: sp("javascript:alert(1)")})
	bad("published without questions", core.QuizInput{Title: sp("x"), Status: sp(core.QuizPublished), PinCode: sp("1234")})
	bad("published without a pin", core.QuizInput{Title: sp("x"), Status: sp(core.QuizPublished), Questions: &one})
	bad("two right", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{two}})
	bad("none right", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{none}})
	bad("empty right", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{empty}})
	bad("gap", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{gap}})
	bad("question image", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{img}})
	bad("no text", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{{Option1: "a", Option2: "b", IsCorrect1: true}}})
	bad("one option", core.QuizInput{Title: sp("x"), Questions: &[]core.QuizQuestion{{Question: "q", Option1: "a", IsCorrect1: true}}})
	bad("too many", core.QuizInput{Title: sp("x"), Questions: &many})

	// The studio sends flags as 0/1 and numbers as strings.
	var in core.QuizInput
	noErr(t, json.Unmarshal([]byte(`{"name":"friday-fun","status":"Published","pin_code":"1234","timer_enabled":1,"timer_seconds":"15",
		"show_leaderboard":true,"access_type":"PIN","questions":[{"question":"2+2?","option_1":"3","option_2":"4","is_correct_1":0,"is_correct_2":1}]}`), &in))
	q, err = c.SaveQuiz(staff, in)
	noErr(t, err)
	got, err := c.GetQuiz(staff, "friday-fun")
	noErr(t, err)
	if got.Status != core.QuizPublished || !got.TimerEnabled || got.TimerSeconds != 15 || !got.ShowLeaderboard || got.TotalQuestions != 1 ||
		len(got.Questions) != 1 || got.Questions[0].Option2 != "4" || !bool(got.Questions[0].IsCorrect2) || got.ShortUUID != q.ShortUUID {
		t.Fatalf("saved: %+v", got)
	}
	// Leaving the questions out keeps them; an Auth quiz has no PIN.
	_, err = c.SaveQuiz(staff, core.QuizInput{Name: "friday-fun", AccessType: sp(core.QuizAccessAuth)})
	noErr(t, err)
	got, err = c.GetQuiz(staff, "friday-fun")
	noErr(t, err)
	if len(got.Questions) != 1 || got.PinCode != "" || got.AccessType != core.QuizAccessAuth {
		t.Fatalf("after a partial save: %+v", got)
	}

	// Scoping.
	_, err = c.GetQuiz(acme, "friday-fun")
	wantCode(t, err, 404)
	_, err = c.SaveQuiz(acme, core.QuizInput{Name: "friday-fun", Title: sp("Mine now")})
	wantCode(t, err, 404)
	_, err = c.GetQuiz(beta, "friday-fun-2")
	wantCode(t, err, 404)
	wantCode(t, c.ArchiveQuiz(beta, "friday-fun-2"), 404)
	_, err = c.DuplicateQuiz(beta, "friday-fun-2")
	wantCode(t, err, 404)
	_, err = c.QuizSubmissions(beta, "friday-fun-2")
	wantCode(t, err, 404)
	_, err = c.QuizAnalytics(beta, "friday-fun-2")
	wantCode(t, err, 404)
	_, err = c.GetQuiz(staff, "nope")
	wantCode(t, err, 404)
	list, err := c.Quizzes(acme)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != "friday-fun-2" {
		t.Fatalf("partner list: %+v", list)
	}
	list, err = c.Quizzes(staff)
	noErr(t, err)
	if len(list) != 2 {
		t.Fatalf("staff list: %+v", list)
	}

	dup, err := c.DuplicateQuiz(staff, "friday-fun")
	noErr(t, err)
	if dup.ID != "friday-fun-copy" || dup.Title != "Friday Fun (Copy)" || dup.Status != core.QuizDraft || dup.ShortUUID == q.ShortUUID {
		t.Fatalf("duplicate: %+v", dup)
	}
	got, err = c.GetQuiz(staff, dup.ID)
	noErr(t, err)
	if len(got.Questions) != 1 {
		t.Fatalf("duplicate questions: %+v", got.Questions)
	}
	noErr(t, c.ArchiveQuiz(staff, "friday-fun"))
	got, err = c.GetQuiz(staff, "friday-fun")
	noErr(t, err)
	if got.Status != core.QuizArchived {
		t.Fatalf("archived: %s", got.Status)
	}
	if _, err := c.QuizInfo(nil, got.ShortUUID); core.ErrCode(err) != 404 {
		t.Fatalf("an archived quiz is reachable: %v", err)
	}
}

func TestImportQuizQuestions(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	cat := mkCategory(t, c, staff, "General")
	fill(t, c, staff, cat.ID, 4, 1)

	qs, err := c.ImportQuizQuestions(staff, cat.ID, 3)
	noErr(t, err)
	if len(qs) != 3 {
		t.Fatalf("imported %d", len(qs))
	}
	for _, q := range qs {
		if q.Question == "" || q.Option1 == "" || q.Option2 == "" || strings.ContainsAny(q.Question+q.Option1, "<>") {
			t.Fatalf("imported question: %+v", q)
		}
	}
	// What is imported can be saved as it is.
	_, err = c.SaveQuiz(staff, core.QuizInput{Title: sp("From the bank"), Questions: &qs})
	noErr(t, err)

	_, err = c.ImportQuizQuestions(staff, cat.ID, 0)
	wantCode(t, err, 400)
	_, err = c.ImportQuizQuestions(staff, cat.ID, 500)
	wantCode(t, err, 400)
	_, err = c.ImportQuizQuestions(staff, "nope", 3)
	wantCode(t, err, 404)
	// Another partner's bank is not theirs to draw on.
	if _, err := c.ImportQuizQuestions(acme, cat.ID, 3); err == nil {
		t.Fatal("a partner imported from a category that is not theirs")
	}
}

func TestSimpleQuiz(t *testing.T) {
	c := setup(t)
	q := mkQuiz(t, c, staff, "Solo", func(in *core.QuizInput) { in.MarksPerQuestion, in.ShowLeaderboard = fi(5), qb(true) })
	uuid := q.ShortUUID
	u := mkUser(t, c, "player@example.com")

	info, err := c.QuizInfo(nil, uuid)
	noErr(t, err)
	if info.Title != "Solo" || info.TotalQuestions != 3 || info.PinCode != "" || info.HasAttempted != nil {
		t.Fatalf("guest info: %+v", info)
	}
	info, err = c.QuizInfo(u, uuid)
	noErr(t, err)
	if info.PinCode != "" || info.HasAttempted == nil || *info.HasAttempted {
		t.Fatalf("player info: %+v", info)
	}
	info, err = c.QuizInfo(boss(t, c), uuid)
	noErr(t, err)
	if info.PinCode != "4321" {
		t.Fatalf("host info: %+v", info)
	}
	raw, _ := json.Marshal(info)
	if strings.Contains(string(raw), "is_correct") || strings.Contains(string(raw), `"questions"`) {
		t.Fatalf("info carries questions: %s", raw)
	}

	_, err = c.JoinQuiz(nil, "nope1234", "Sam", "4321", "10.0.0.1")
	wantCode(t, err, 404)
	_, err = c.JoinQuiz(nil, uuid, "Sam", "0000", "10.0.0.1")
	wantCode(t, err, 400)
	_, err = c.JoinQuiz(nil, uuid, "  ", "4321", "10.0.0.1")
	wantCode(t, err, 400)

	j, err := c.JoinQuiz(nil, uuid, "  Sam\x00  Spade ", "4321", "10.0.0.1")
	noErr(t, err)
	if len(j.SubmissionID) < 40 || j.QuizMode != core.QuizSimple || len(j.Questions) != 3 || j.LiveQuestion != nil {
		t.Fatalf("join: %+v", j)
	}
	raw, _ = json.Marshal(j)
	if strings.Contains(string(raw), "correct") {
		t.Fatalf("the paper carries the answers: %s", raw)
	}
	tok := j.SubmissionID

	// Results wait for the end.
	_, err = c.QuizResults(tok)
	wantCode(t, err, 409)
	_, err = c.SubmitQuizAnswer("not-a-token", 0, 1, 0)
	wantCode(t, err, 404)
	_, err = c.SubmitQuizAnswer("", 0, 1, 0)
	wantCode(t, err, 404)
	_, err = c.SubmitQuizAnswer(tok, 9, 1, 0)
	wantCode(t, err, 400)
	_, err = c.SubmitQuizAnswer(tok, 0, 5, 0)
	wantCode(t, err, 400)
	// Option 4 is empty in these questions.
	_, err = c.SubmitQuizAnswer(tok, 0, 4, 0)
	wantCode(t, err, 400)

	r, err := c.SubmitQuizAnswer(tok, 0, 1, 1500)
	noErr(t, err)
	if r.PointsEarned != 5 || r.IsCorrect == nil || !*r.IsCorrect || *r.CorrectOption != 1 {
		t.Fatalf("right answer: %+v", r)
	}
	r, err = c.SubmitQuizAnswer(tok, 1, 3, 1500)
	noErr(t, err)
	if r.PointsEarned != 0 || *r.IsCorrect || *r.CorrectOption != 2 {
		t.Fatalf("wrong answer: %+v", r)
	}
	// Having seen the right answer, answering again changes nothing.
	r, err = c.SubmitQuizAnswer(tok, 1, 2, 1500)
	noErr(t, err)
	if r.PointsEarned != 0 || *r.IsCorrect {
		t.Fatalf("second answer to the same question: %+v", r)
	}
	// Time ran out on the third.
	r, err = c.SubmitQuizAnswer(tok, 2, 0, 30000)
	noErr(t, err)
	if r.PointsEarned != 0 || *r.IsCorrect {
		t.Fatalf("no answer: %+v", r)
	}

	clock.Advance(90 * time.Second)
	noErr(t, c.FinishQuiz(tok))
	noErr(t, c.FinishQuiz(tok))
	_, err = c.SubmitQuizAnswer(tok, 2, 3, 0)
	wantCode(t, err, 409)
	res, err := c.QuizResults(tok)
	noErr(t, err)
	if res.QuizMode != core.QuizSimple || res.Status != core.QuizSubCompleted || res.Score != nil || res.Leaderboard != nil {
		t.Fatalf("results: %+v", res)
	}

	subs, err := c.QuizSubmissions(staff, q.ID)
	noErr(t, err)
	if len(subs) != 1 || subs[0].ParticipantName != "Sam Spade" || subs[0].Score != 5 || subs[0].CorrectCount != 1 ||
		subs[0].TotalPoints != 15 || subs[0].TotalQuestions != 3 || subs[0].TimeTakenSeconds != 90 || subs[0].Status != core.QuizSubCompleted {
		t.Fatalf("submissions: %+v", subs)
	}
	st, err := c.QuizAnalytics(staff, q.ID)
	noErr(t, err)
	if st.TotalRespondents != 1 || len(st.Questions) != 3 || len(st.Questions[0].Options) != 3 ||
		st.Questions[0].Options[0].Count != 1 || st.Questions[0].Options[0].Pct != 100 || !st.Questions[0].Options[0].IsCorrect ||
		st.Questions[1].Options[2].Count != 1 || st.Questions[1].Options[2].IsCorrect || st.Questions[2].Options[0].Count != 0 {
		t.Fatalf("analytics: %+v", st)
	}

	// A signed-in player gets one go, under their own name when none is given.
	j2, err := c.JoinQuiz(u, uuid, "", "4321", "10.0.0.2")
	noErr(t, err)
	_, err = c.JoinQuiz(u, uuid, "", "4321", "10.0.0.2")
	wantCode(t, err, 409)
	info, err = c.QuizInfo(u, uuid)
	noErr(t, err)
	if !*info.HasAttempted {
		t.Fatal("the attempt is not reported")
	}
	for i, right := range []int{1, 2, 3} {
		_, err = c.SubmitQuizAnswer(j2.SubmissionID, i, right, 100)
		noErr(t, err)
	}
	noErr(t, c.FinishQuiz(j2.SubmissionID))

	// The leaderboard: names and scores, no emails.
	lb, err := c.QuizLeaderboard(uuid)
	noErr(t, err)
	if len(lb) != 2 || lb[0].ParticipantName != "Test User" || lb[0].Score != 15 || lb[1].ParticipantName != "Sam Spade" {
		t.Fatalf("leaderboard: %+v", lb)
	}
	raw, _ = json.Marshal(lb)
	if strings.Contains(string(raw), "example.com") || strings.Contains(string(raw), "started_at") {
		t.Fatalf("the leaderboard says too much: %s", raw)
	}
	subs, err = c.QuizSubmissions(staff, q.ID)
	noErr(t, err)
	if len(subs) != 2 || subs[0].ParticipantEmail != "player@example.com" {
		t.Fatalf("studio submissions: %+v", subs)
	}

	// No leaderboard unless the quiz has one.
	hidden := mkQuiz(t, c, staff, "Hidden", nil)
	_, err = c.QuizLeaderboard(hidden.ShortUUID)
	wantCode(t, err, 403)
	// With several attempts allowed, the latest one counts.
	multi := mkQuiz(t, c, staff, "Again", func(in *core.QuizInput) { in.AllowMultipleAttempts, in.ShowLeaderboard = qb(true), qb(true) })
	for _, right := range []int{1, 3} {
		j, err := c.JoinQuiz(u, multi.ShortUUID, "", "4321", "10.0.0.2")
		noErr(t, err)
		_, err = c.SubmitQuizAnswer(j.SubmissionID, 0, right, 0)
		noErr(t, err)
		noErr(t, c.FinishQuiz(j.SubmissionID))
		clock.Advance(time.Second)
	}
	lb, err = c.QuizLeaderboard(multi.ShortUUID)
	noErr(t, err)
	if len(lb) != 1 || lb[0].Score != 0 {
		t.Fatalf("latest attempt: %+v", lb)
	}
}

func TestQuizAccess(t *testing.T) {
	c := setup(t)
	q := mkQuiz(t, c, staff, "Members", func(in *core.QuizInput) { in.AccessType = sp(core.QuizAccessAuth) })
	u := mkUser(t, c, "member@example.com")

	if a, err := c.QuizAccess(q.ShortUUID); err != nil || a != core.QuizAccessAuth {
		t.Fatalf("access: %q %v", a, err)
	}
	_, err := c.JoinQuiz(nil, q.ShortUUID, "Guest", "", "10.0.0.1")
	wantCode(t, err, 401)
	// A member plays under their account's name, whatever they type.
	_, err = c.JoinQuiz(u, q.ShortUUID, "Someone Else", "", "10.0.0.1")
	noErr(t, err)
	subs, err := c.QuizSubmissions(staff, q.ID)
	noErr(t, err)
	if len(subs) != 1 || subs[0].ParticipantName != "Test User" {
		t.Fatalf("member's name: %+v", subs)
	}

	// The PIN cannot be searched for: wrong guesses are rationed per
	// address, and then even the right PIN waits.
	pin := mkQuiz(t, c, staff, "Guarded", nil)
	for i := 0; i < 10; i++ {
		_, err = c.JoinQuiz(nil, pin.ShortUUID, "Mallory", "0000", "10.9.9.9")
		wantCode(t, err, 400)
	}
	_, err = c.JoinQuiz(nil, pin.ShortUUID, "Mallory", "4321", "10.9.9.9")
	wantCode(t, err, 429)
	// Right answers do not use the ration up: a class behind one address joins.
	for i := 0; i < 25; i++ {
		_, err = c.JoinQuiz(nil, pin.ShortUUID, "Pupil", "4321", "10.1.1.1")
		noErr(t, err)
	}
	clock.Advance(time.Minute)
	_, err = c.JoinQuiz(nil, pin.ShortUUID, "Mallory", "4321", "10.9.9.9")
	noErr(t, err)

	// A draft cannot be joined.
	_, err = c.SaveQuiz(staff, core.QuizInput{Name: pin.ID, Status: sp(core.QuizDraft)})
	noErr(t, err)
	_, err = c.JoinQuiz(nil, pin.ShortUUID, "Sam", "4321", "10.0.0.1")
	wantCode(t, err, 404)
}

func TestHostedQuiz(t *testing.T) {
	c := setup(t)
	q := mkQuiz(t, c, staff, "Live", kahoot)
	uuid, room := q.ShortUUID, core.QuizTopic(q.ShortUUID)
	host := boss(t, c)
	stranger := mkUser(t, c, "stranger@example.com")

	// Hosting is for staff (or the owning partner).
	_, err := c.HostStartQuiz(stranger, uuid)
	wantCode(t, err, 403)
	_, err = c.HostStartQuiz(nil, uuid)
	wantCode(t, err, 403)
	wantCode(t, c.HostNextQuestion(stranger, uuid, 1), 403)
	_, err = c.HostShowLeaderboard(stranger, uuid)
	wantCode(t, err, 403)
	_, err = c.HostEndQuiz(stranger, uuid)
	wantCode(t, err, 403)
	wantCode(t, c.HostRestartQuiz(stranger, uuid), 403)
	_, err = c.QuizParticipants(stranger, uuid)
	wantCode(t, err, 403)
	_, err = c.HostStartQuiz(host, "nope1234")
	wantCode(t, err, 404)
	wantCode(t, c.HostNextQuestion(host, uuid, 1), 409)

	a, err := c.JoinQuiz(nil, uuid, "Ann", "4321", "10.0.0.1")
	noErr(t, err)
	b, err := c.JoinQuiz(nil, uuid, "Bob", "4321", "10.0.0.2")
	noErr(t, err)
	// Nothing to read ahead: the paper has places, not questions.
	if len(a.Questions) != 3 || a.Questions[0].Question != "" || a.Questions[0].Option1 != "" || a.LiveQuestion != nil {
		t.Fatalf("hosted join: %+v", a)
	}
	if ev := events.room(room); len(ev) != 2 || ev[0].event != "quiz_participant_joined" {
		t.Fatalf("lobby events: %+v", ev)
	}
	rm, err := c.QuizParticipants(host, uuid)
	noErr(t, err)
	if rm.ParticipantCount != 2 || rm.Participants[0].ParticipantName != "Ann" || rm.Participants[0].Status != core.QuizSubWaiting {
		t.Fatalf("lobby: %+v", rm)
	}
	// Nothing is open before the host starts.
	_, err = c.SubmitQuizAnswer(a.SubmissionID, 0, 1, 0)
	wantCode(t, err, 409)
	ls, err := c.QuizLiveState(a.SubmissionID)
	noErr(t, err)
	if ls.Status != core.QuizSubWaiting || ls.Question != nil {
		t.Fatalf("state in the lobby: %+v", ls)
	}

	st, err := c.HostStartQuiz(host, uuid)
	noErr(t, err)
	if !st.Started || st.ParticipantCount != 2 || len(st.Questions) != 3 || st.Questions[1].CorrectOption != 2 || st.Questions[0].Question != "first" {
		t.Fatalf("start: %+v", st)
	}
	ev := events.room(room)
	lq, ok := ev[len(ev)-1].data.(*core.QuizLiveQuestion)
	if !ok || ev[len(ev)-1].event != "quiz_question" || lq.QuestionIdx != 0 || lq.Question != "first" || lq.TimerSeconds != 20 || lq.TotalQuestions != 3 {
		t.Fatalf("first question event: %+v", ev[len(ev)-1])
	}
	raw, _ := json.Marshal(lq)
	if strings.Contains(string(raw), "correct") {
		t.Fatalf("the broadcast carries the answer: %s", raw)
	}
	ls, err = c.QuizLiveState(a.SubmissionID)
	noErr(t, err)
	if ls.Status != core.QuizSubInProgress || ls.Question == nil || ls.Question.QuestionIdx != 0 || ls.Answered {
		t.Fatalf("state after the start: %+v", ls)
	}

	// Ann answers at once, Bob after ten of the twenty seconds. The clock
	// the participant reports is ignored.
	r, err := c.SubmitQuizAnswer(a.SubmissionID, 0, 1, 19000)
	noErr(t, err)
	if r.PointsEarned != 100 {
		t.Fatalf("instant answer: %+v", r)
	}
	clock.Advance(10 * time.Second)
	r, err = c.SubmitQuizAnswer(b.SubmissionID, 0, 1, 0)
	noErr(t, err)
	if r.PointsEarned != 75 {
		t.Fatalf("answer at half time: %+v", r)
	}
	ev = events.room(room)
	if last := ev[len(ev)-1]; last.event != "quiz_answer_count" || last.data.(map[string]any)["count"] != 2 {
		t.Fatalf("answer count event: %+v", last)
	}
	ls, err = c.QuizLiveState(a.SubmissionID)
	noErr(t, err)
	if !ls.Answered {
		t.Fatal("the answer is not reflected in the state")
	}
	// Only the question on screen can be answered.
	_, err = c.SubmitQuizAnswer(a.SubmissionID, 1, 2, 0)
	wantCode(t, err, 409)

	board, err := c.HostShowLeaderboard(host, uuid)
	noErr(t, err)
	if len(board) != 2 || board[0].ParticipantName != "Ann" || board[0].Score != 100 || board[1].Score != 75 {
		t.Fatalf("board: %+v", board)
	}

	// Second question: Ann is wrong; Bob answers after the timer and its
	// grace, which counts as no answer.
	wantCode(t, c.HostNextQuestion(host, uuid, 7), 400)
	noErr(t, c.HostNextQuestion(host, uuid, 1))
	r, err = c.SubmitQuizAnswer(a.SubmissionID, 1, 1, 0)
	noErr(t, err)
	if r.PointsEarned != 0 || *r.IsCorrect {
		t.Fatalf("wrong answer: %+v", r)
	}
	clock.Advance(23 * time.Second)
	r, err = c.SubmitQuizAnswer(b.SubmissionID, 1, 2, 100)
	noErr(t, err)
	if r.PointsEarned != 0 || *r.IsCorrect {
		t.Fatalf("late answer: %+v", r)
	}

	// Cy arrives late: in at once, and shown the question on screen.
	noErr(t, c.HostNextQuestion(host, uuid, 2))
	cy, err := c.JoinQuiz(nil, uuid, "Cy", "4321", "10.0.0.3")
	noErr(t, err)
	if cy.LiveQuestion == nil || cy.LiveQuestion.QuestionIdx != 2 {
		t.Fatalf("late join: %+v", cy)
	}
	clock.Advance(20 * time.Second)
	// Right at the buzzer: right, for half marks.
	r, err = c.SubmitQuizAnswer(cy.SubmissionID, 2, 3, 0)
	noErr(t, err)
	if r.PointsEarned != 50 {
		t.Fatalf("answer at the buzzer: %+v", r)
	}

	final, err := c.HostEndQuiz(host, uuid)
	noErr(t, err)
	if len(final) != 3 || final[0].ParticipantName != "Ann" || final[1].ParticipantName != "Bob" || final[2].ParticipantName != "Cy" ||
		final[0].TotalPoints != 300 || final[0].TotalQuestions != 3 || final[0].CorrectCount != 1 {
		t.Fatalf("final board: %+v", final)
	}
	ev = events.room(room)
	if ev[len(ev)-1].event != "quiz_ended" {
		t.Fatalf("end event: %+v", ev[len(ev)-1])
	}
	// The round is over for everyone; finishing again is harmless.
	_, err = c.SubmitQuizAnswer(a.SubmissionID, 2, 3, 0)
	wantCode(t, err, 409)
	noErr(t, c.FinishQuiz(b.SubmissionID))
	res, err := c.QuizResults(b.SubmissionID)
	noErr(t, err)
	if res.QuizMode != core.QuizKahoot || *res.Score != 75 || *res.Rank != 2 || *res.TotalPoints != 300 || len(res.Leaderboard) != 3 {
		t.Fatalf("Bob's results: %+v", res)
	}
	raw, _ = json.Marshal(res)
	if strings.Contains(string(raw), "email") {
		t.Fatalf("results carry emails: %s", raw)
	}
	ls, err = c.QuizLiveState(a.SubmissionID)
	noErr(t, err)
	if ls.Status != core.QuizSubCompleted || ls.Question != nil {
		t.Fatalf("state after the end: %+v", ls)
	}

	// A restart clears the room but keeps nothing in play.
	noErr(t, c.HostRestartQuiz(host, uuid))
	rm, err = c.QuizParticipants(host, uuid)
	noErr(t, err)
	if rm.ParticipantCount != 0 || len(rm.AnswerCounts) != 0 {
		t.Fatalf("room after a restart: %+v", rm)
	}
	_, err = c.QuizResults(a.SubmissionID)
	wantCode(t, err, 404)
	var kept int
	noErr(t, tdb.DB.Get(&kept, `SELECT COUNT(*) FROM quiz_submissions WHERE archived`))
	if kept != 3 {
		t.Fatalf("the old round was not kept: %d", kept)
	}
	wantCode(t, c.HostNextQuestion(host, uuid, 0), 409)
}

func TestHostedQuizPartner(t *testing.T) {
	c := setup(t)
	acme := mkPartner(t, c, "Acme")
	q := mkQuiz(t, c, acme, "Theirs", kahoot)
	other := mkQuiz(t, c, staff, "Ours", kahoot)
	u, err := c.GetUserByEmail("acme-user@example.com")
	noErr(t, err)

	_, err = c.HostStartQuiz(u, q.ShortUUID)
	noErr(t, err)
	_, err = c.HostStartQuiz(u, other.ShortUUID)
	wantCode(t, err, 403)
	info, err := c.QuizInfo(u, other.ShortUUID)
	noErr(t, err)
	if info.PinCode != "" {
		t.Fatal("a partner sees the PIN of a quiz that is not theirs")
	}

	// A quiz without a timer scores full marks whenever the answer comes.
	plain := mkQuiz(t, c, staff, "Untimed", func(in *core.QuizInput) { in.QuizMode, in.MarksPerQuestion = sp(core.QuizKahoot), fi(3) })
	j, err := c.JoinQuiz(nil, plain.ShortUUID, "Dee", "4321", "10.0.0.1")
	noErr(t, err)
	_, err = c.HostStartQuiz(boss(t, c), plain.ShortUUID)
	noErr(t, err)
	clock.Advance(5 * time.Minute)
	r, err := c.SubmitQuizAnswer(j.SubmissionID, 0, 1, 0)
	noErr(t, err)
	if r.PointsEarned != 3 {
		t.Fatalf("untimed answer: %+v", r)
	}
}
