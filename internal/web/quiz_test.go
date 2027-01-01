package web_test

import (
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/realtime"
)

func (b *browser) qz(fn string, body any) resp { return b.post("/api/quiz/"+fn, body) }
func (b *browser) qs(fn string, body any) resp { return b.post("/api/quizstudio/"+fn, body) }

func quizQuestions() []map[string]any {
	q := func(text string, right int) map[string]any {
		return map[string]any{"question": text, "option_1": "one", "option_2": "two", "option_3": "three", "option_4": "",
			"is_correct_1": b2i(right == 1), "is_correct_2": b2i(right == 2), "is_correct_3": b2i(right == 3), "is_correct_4": 0}
	}
	return []map[string]any{q("first", 1), q("second", 2), q("third", 3)}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// mkQuiz saves a published quiz through the studio API and returns its name
// and link code.
func mkQuiz(t *testing.T, b *browser, title string, extra map[string]any) (string, string) {
	t.Helper()
	data := map[string]any{"title": title, "status": "Published", "access_type": "PIN", "pin_code": "4321",
		"quiz_mode": "Simple", "questions": quizQuestions()}
	for k, v := range extra {
		data[k] = v
	}
	// The page sends the quiz as a JSON string.
	m := obj(t, must(t, b.qs("save_quiz", map[string]any{"data": jsonStr(data)})))
	return m["name"].(string), m["short_uuid"].(string)
}

var quizStudioCalls = []string{"get_quiz_list", "get_quiz_detail", "save_quiz", "delete_quiz", "duplicate_quiz",
	"generate_quiz_questions", "get_question_categories", "import_from_question_bank", "get_quiz_submissions", "get_quiz_analytics"}

func TestQuizStudio(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 3)
	seed(t, s.acme, "Acme Security", 2)

	for _, fn := range quizStudioCalls {
		if r := s.guest.qs(fn, map[string]any{}); r.code != 401 {
			t.Errorf("guest calls quizstudio.%s: %d", fn, r.code)
		}
		if r := s.cand.qs(fn, map[string]any{}); r.code != 403 {
			t.Errorf("candidate calls quizstudio.%s: %d", fn, r.code)
		}
	}

	r := s.mgr.get("/studio/exams")
	wantPage(t, "studio", r, `section === 'quiz'`, `x-data="quizStudioApp()"`, "/static/js/quiz-studio.js", `href="/studio/quiz"`)
	wantPage(t, "partner studio", s.acme.get("/studio/quiz"), `section === 'quiz'`, `"section":"quiz"`)

	name, uuid := mkQuiz(t, s.mgr, "Friday Fun", map[string]any{"timer_enabled": 1, "timer_seconds": "15", "show_leaderboard": true})
	theirs, _ := mkQuiz(t, s.acme, "Acme Quiz", nil)
	if name != "friday-fun" || len(uuid) != 8 {
		t.Fatalf("saved: %s %s", name, uuid)
	}
	if r := s.mgr.qs("save_quiz", map[string]any{"data": jsonStr(map[string]any{"title": "No PIN", "status": "Published", "questions": quizQuestions()})}); r.code != 400 {
		t.Fatalf("published without a PIN: %d %s", r.code, r.body)
	}
	if r := s.mgr.qs("save_quiz", map[string]any{"data": "{not json"}); r.code != 400 {
		t.Fatalf("bad JSON: %d", r.code)
	}

	list := arr(t, obj(t, must(t, s.mgr.qs("get_quiz_list", nil)))["quizzes"])
	if len(list) != 2 {
		t.Fatalf("manager's list: %v", list)
	}
	list = arr(t, obj(t, must(t, s.acme.qs("get_quiz_list", nil)))["quizzes"])
	if len(list) != 1 || list[0].(map[string]any)["name"] != theirs || list[0].(map[string]any)["submission_count"] != float64(0) {
		t.Fatalf("partner's list: %v", list)
	}

	d := obj(t, must(t, s.mgr.qs("get_quiz_detail", map[string]any{"name": name})))
	qs := arr(t, d["questions"])
	if d["title"] != "Friday Fun" || d["pin_code"] != "4321" || d["timer_enabled"] != true || d["timer_seconds"] != float64(15) ||
		d["short_uuid"] != uuid || len(qs) != 3 || qs[1].(map[string]any)["is_correct_2"] != true || d["total_questions"] != float64(3) {
		t.Fatalf("detail: %v", d)
	}

	// One partner's quiz is nobody else's business.
	for _, fn := range []string{"get_quiz_detail", "delete_quiz", "duplicate_quiz"} {
		if r := s.beta.qs(fn, map[string]any{"name": theirs}); r.code != 404 {
			t.Errorf("another partner calls %s: %d", fn, r.code)
		}
		if r := s.acme.qs(fn, map[string]any{"name": name}); r.code != 404 {
			t.Errorf("a partner calls %s on a staff quiz: %d", fn, r.code)
		}
	}
	for _, fn := range []string{"get_quiz_submissions", "get_quiz_analytics"} {
		if r := s.beta.qs(fn, map[string]any{"quiz_name": theirs}); r.code != 404 {
			t.Errorf("another partner calls %s: %d", fn, r.code)
		}
	}
	if r := s.beta.qs("save_quiz", map[string]any{"data": jsonStr(map[string]any{"name": theirs, "title": "Taken"})}); r.code != 404 {
		t.Fatalf("another partner saves over the quiz: %d", r.code)
	}

	// Categories and imports stay within the caller's bank.
	cats := arr(t, obj(t, must(t, s.acme.qs("get_question_categories", nil)))["categories"])
	if len(cats) != 1 || cats[0].(map[string]any)["name"] != "Acme Security" {
		t.Fatalf("partner's categories: %v", cats)
	}
	imp := arr(t, obj(t, must(t, s.mgr.qs("import_from_question_bank", map[string]any{"category": "Networking", "count": 2})))["questions"])
	if len(imp) != 2 || strings.Contains(imp[0].(map[string]any)["question"].(string), "<") || imp[0].(map[string]any)["option_1"] != "right" {
		t.Fatalf("import: %v", imp)
	}
	if r := s.beta.qs("import_from_question_bank", map[string]any{"category": "Acme Security", "count": 2}); r.code == 200 {
		t.Fatal("a partner imported from another partner's bank")
	}

	// AI drafts: staff only.
	msg := func(content string) string { return jsonStr(map[string]string{"content": content}) }
	s.aiReply = msg(`[{"question":"Red planet?","option_1":"Venus","option_2":"Mars","option_3":"Pluto","option_4":"Io","correct_option":2}]`)
	gen := arr(t, obj(t, must(t, s.mgr.qs("generate_quiz_questions", map[string]any{"topic": "planets", "count": 1, "tone": "fun"})))["questions"])
	if len(gen) != 1 || gen[0].(map[string]any)["is_correct_2"] != true || gen[0].(map[string]any)["option_2"] != "Mars" {
		t.Fatalf("generated: %v", gen)
	}
	calls := s.aiCalls
	if r := s.acme.qs("generate_quiz_questions", map[string]any{"topic": "planets", "count": 1}); r.code != 403 || s.aiCalls != calls {
		t.Fatalf("partner generates: %d, %d calls", r.code, s.aiCalls-calls)
	}
	if r := s.mgr.qs("generate_quiz_questions", map[string]any{"topic": "", "count": 1}); r.code != 400 {
		t.Fatalf("no topic: %d", r.code)
	}

	dup := obj(t, must(t, s.mgr.qs("duplicate_quiz", map[string]any{"name": name})))
	if dup["name"] != "friday-fun-copy" {
		t.Fatalf("duplicate: %v", dup)
	}
	must(t, s.mgr.qs("delete_quiz", map[string]any{"name": name}))
	d = obj(t, must(t, s.mgr.qs("get_quiz_detail", map[string]any{"name": name})))
	if d["status"] != "Archived" {
		t.Fatalf("archived: %v", d["status"])
	}
	if r := s.guest.get("/quiz/" + uuid); r.code != 404 {
		t.Fatalf("an archived quiz still opens: %d", r.code)
	}
	// The studio lists live quizzes only; the admin's table lists it, archived.
	for _, row := range obj(t, must(t, s.mgr.qs("get_quiz_list", nil)))["quizzes"].([]any) {
		if obj(t, row)["name"] == name {
			t.Fatalf("the studio lists an archived quiz: %v", row)
		}
	}
	if r := s.mgr.ad("get_quizzes", nil); r.code != 403 {
		t.Fatalf("a manager reads the admin's quizzes: %d", r.code)
	}
	found := false
	for _, row := range must(t, s.adm().ad("get_quizzes", nil)).([]any) {
		if m := obj(t, row); m["name"] == name {
			found = m["archived"] == true && m["status"] == "Archived"
		}
	}
	if !found {
		t.Fatal("the admin's quizzes do not list the archived quiz as archived")
	}

	js := s.guest.get("/static/js/quiz-studio.js").body
	if strings.Contains(js, "exampro.") || !strings.Contains(js, `"quizstudio.save_quiz"`) {
		t.Fatal("quiz-studio.js still calls the old API")
	}
}

func TestQuizPlay(t *testing.T) {
	s := newStudioEnv(t)
	name, uuid := mkQuiz(t, s.mgr, "Solo", map[string]any{"show_leaderboard": true, "marks_per_question": 5})
	_, members := mkQuiz(t, s.mgr, "Members", map[string]any{"access_type": "Auth", "pin_code": ""})
	_, draft := mkQuiz(t, s.mgr, "Draft", map[string]any{"status": "Draft"})

	// A guest gets the page of a PIN quiz, and is sent to log in for a
	// members' one.
	r := s.guest.get("/quiz/" + uuid)
	wantPage(t, "quiz", r, `x-data="quizApp()"`, "/static/css/quiz.css", "/static/js/quiz.js", `"shortUuid":"`+uuid+`"`, `"isHost":false`)
	wantNot(t, "quiz", r, "4321", `x-init="init()"`)
	if r := s.guest.get("/quiz/" + members); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login?redirect-to=") {
		t.Fatalf("guest on a members' quiz: %d %s", r.code, r.hdr.Get("Location"))
	}
	wantPage(t, "members", s.cand.get("/quiz/"+members), `x-data="quizApp()"`)
	wantPage(t, "leaderboard", s.guest.get("/quiz/"+uuid+"/leaderboard"), `"isLeaderboard":true`)
	for _, p := range []string{"/quiz/nope1234", "/quiz/" + draft, "/quiz/nope1234/leaderboard"} {
		if r := s.guest.get(p); r.code != 404 {
			t.Errorf("%s: %d", p, r.code)
		}
	}

	info := obj(t, must(t, s.guest.qz("get_quiz_info", map[string]any{"short_uuid": uuid})))
	if info["title"] != "Solo" || info["total_questions"] != float64(3) || info["pin_code"] != nil || info["has_attempted"] != nil {
		t.Fatalf("guest info: %v", info)
	}
	info = obj(t, must(t, s.mgr.qz("get_quiz_info", map[string]any{"short_uuid": uuid})))
	if info["pin_code"] != "4321" {
		t.Fatalf("host info: %v", info)
	}
	if r := s.guest.qz("get_quiz_info", map[string]any{"short_uuid": draft}); r.code != 404 {
		t.Fatalf("info on a draft: %d", r.code)
	}

	// Joining needs the PIN, a name and a CSRF token; a members' quiz
	// needs a login.
	join := map[string]any{"short_uuid": uuid, "participant_name": "Sam", "pin": "4321"}
	if r := s.guest.qz("join_quiz", map[string]any{"short_uuid": uuid, "participant_name": "Sam", "pin": "1111"}); r.code != 400 {
		t.Fatalf("wrong PIN: %d %s", r.code, r.body)
	}
	if r := s.guest.qz("join_quiz", map[string]any{"short_uuid": uuid, "pin": "4321"}); r.code != 400 {
		t.Fatalf("no name: %d %s", r.code, r.body)
	}
	if r := s.guest.postWith("/api/quiz/join_quiz", join, ""); r.code == 200 {
		t.Fatal("joined without a CSRF token")
	}
	if r := s.guest.qz("join_quiz", map[string]any{"short_uuid": members, "participant_name": "Sam"}); r.code != 401 {
		t.Fatalf("guest joins a members' quiz: %d %s", r.code, r.body)
	}

	jr := s.guest.qz("join_quiz", join)
	j := obj(t, must(t, jr))
	tok, _ := j["submission_id"].(string)
	paper := arr(t, j["questions"])
	if len(tok) < 40 || len(paper) != 3 || strings.Contains(jr.body, "correct") {
		t.Fatalf("join: %s", jr.body)
	}
	mine := map[string]any{"submission_id": tok}

	// The token is the credential: without it, nothing.
	for _, fn := range []string{"submit_answer", "finish_quiz", "get_quiz_results", "get_live_state"} {
		if r := s.guest.qz(fn, map[string]any{"submission_id": "guess", "question_idx": 0, "selected_option": 1}); r.code != 404 {
			t.Errorf("%s with a made-up token: %d", fn, r.code)
		}
	}
	// The numeric id of a paper is not a token either.
	if r := s.guest.qz("get_quiz_results", map[string]any{"submission_id": "1"}); r.code != 404 {
		t.Fatalf("results by row id: %d", r.code)
	}
	if r := s.guest.qz("get_quiz_results", mine); r.code != 409 {
		t.Fatalf("results before the end: %d", r.code)
	}

	a := obj(t, must(t, s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": 0, "selected_option": 1, "time_taken_ms": 900})))
	if a["points_earned"] != float64(5) || a["is_correct"] != true || a["correct_option"] != float64(1) {
		t.Fatalf("right answer: %v", a)
	}
	a = obj(t, must(t, s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": "1", "selected_option": "3"})))
	if a["points_earned"] != float64(0) || a["is_correct"] != false || a["correct_option"] != float64(2) {
		t.Fatalf("wrong answer: %v", a)
	}
	// Told the right answer, the participant cannot take it back.
	a = obj(t, must(t, s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": 1, "selected_option": 2})))
	if a["points_earned"] != float64(0) || a["is_correct"] != false {
		t.Fatalf("second answer: %v", a)
	}
	if r := s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": 7, "selected_option": 1}); r.code != 400 {
		t.Fatalf("question out of range: %d", r.code)
	}
	if r := s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": "x", "selected_option": 1}); r.code != 400 {
		t.Fatalf("question that is not a number: %d", r.code)
	}

	fin := obj(t, must(t, s.guest.qz("finish_quiz", mine)))
	must(t, s.guest.qz("finish_quiz", mine))
	res := obj(t, must(t, s.guest.qz("get_quiz_results", mine)))
	if fin["status"] != "Completed" || res["quiz_mode"] != "Simple" || res["score"] != nil {
		t.Fatalf("finish: %v %v", fin, res)
	}
	if r := s.guest.qz("submit_answer", map[string]any{"submission_id": tok, "question_idx": 2, "selected_option": 3}); r.code != 409 {
		t.Fatalf("answer after the end: %d", r.code)
	}

	// A member plays once.
	must(t, s.cand.qz("join_quiz", join))
	if r := s.cand.qz("join_quiz", join); r.code != 409 {
		t.Fatalf("second attempt: %d %s", r.code, r.body)
	}

	lr := s.guest.qz("get_leaderboard", map[string]any{"short_uuid": uuid})
	lb := arr(t, obj(t, must(t, lr))["leaderboard"])
	if len(lb) != 2 || lb[0].(map[string]any)["participant_name"] != "Sam" || lb[0].(map[string]any)["score"] != float64(5) ||
		strings.Contains(lr.body, "example.com") {
		t.Fatalf("leaderboard: %s", lr.body)
	}
	if r := s.guest.qz("get_leaderboard", map[string]any{"short_uuid": members}); r.code != 403 {
		t.Fatalf("leaderboard of a quiz without one: %d", r.code)
	}

	// The studio sees who played, emails and all.
	sr := s.mgr.qs("get_quiz_submissions", map[string]any{"quiz_name": name})
	subs := arr(t, obj(t, must(t, sr))["submissions"])
	if len(subs) != 2 || !strings.Contains(sr.body, "cand@example.com") {
		t.Fatalf("submissions: %s", sr.body)
	}
	an := obj(t, must(t, s.mgr.qs("get_quiz_analytics", map[string]any{"quiz_name": name})))
	if an["total_respondents"] != float64(1) || len(arr(t, an["questions"])) != 3 {
		t.Fatalf("analytics: %v", an)
	}

	js := s.guest.get("/static/js/quiz.js").body
	if strings.Contains(js, "exampro.") || !strings.Contains(js, "'quiz.join_quiz'") || !strings.Contains(js, "quiz.get_live_state") {
		t.Fatal("quiz.js still calls the old API")
	}
}

var quizHostCalls = []string{"host_start_quiz", "host_next_question", "host_show_leaderboard", "host_end_quiz",
	"host_restart_quiz", "get_live_participants"}

func TestQuizHost(t *testing.T) {
	s := newStudioEnv(t)
	hosted := map[string]any{"quiz_mode": "Kahoot", "timer_enabled": true, "timer_seconds": 20, "marks_per_question": 100}
	_, uuid := mkQuiz(t, s.mgr, "Live", hosted)
	_, theirs := mkQuiz(t, s.acme, "Acme Live", hosted)
	on := map[string]any{"short_uuid": uuid, "question_idx": 1}

	// The host's screen and controls: staff, or the partner that owns the quiz.
	if r := s.guest.get("/quiz/" + uuid + "/host"); r.code != 302 || !strings.HasPrefix(r.hdr.Get("Location"), "/login") {
		t.Fatalf("guest host page: %d", r.code)
	}
	for name, b := range map[string]*browser{"candidate": s.cand, "partner": s.acme} {
		if r := b.get("/quiz/" + uuid + "/host"); r.code != 403 {
			t.Errorf("%s opens the host page: %d", name, r.code)
		}
		for _, fn := range quizHostCalls {
			if r := b.qz(fn, on); r.code != 403 {
				t.Errorf("%s calls quiz.%s: %d", name, fn, r.code)
			}
		}
	}
	for _, fn := range quizHostCalls {
		if r := s.guest.qz(fn, on); r.code != 401 {
			t.Errorf("guest calls quiz.%s: %d", fn, r.code)
		}
		if r := s.beta.qz(fn, map[string]any{"short_uuid": theirs, "question_idx": 1}); r.code != 403 {
			t.Errorf("another partner calls quiz.%s: %d", fn, r.code)
		}
	}
	wantPage(t, "host", s.mgr.get("/quiz/"+uuid+"/host"), `"isHost":true`, `x-data="quizApp()"`)
	wantPage(t, "partner host", s.acme.get("/quiz/"+theirs+"/host"), `"isHost":true`)
	if r := s.mgr.get("/quiz/nope1234/host"); r.code != 404 {
		t.Fatalf("host page of an unknown quiz: %d", r.code)
	}

	// The room's event stream is open to guests, for a quiz that exists.
	if r := s.guest.get("/api/events/quiz/nope1234"); r.code != 404 {
		t.Fatalf("stream of an unknown quiz: %d", r.code)
	}
	res, lines := s.guest.openStreamAt(t, "/api/events/quiz/"+uuid)
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/event-stream") {
		t.Fatalf("quiz stream: %d %s", res.StatusCode, res.Header.Get("Content-Type"))
	}
	waitLine(t, lines, "connected")
	if n := s.hub.Listeners(realtime.QuizTopic(uuid)); n != 1 {
		t.Fatalf("listeners: %d", n)
	}

	join := func(b *browser, who string) string {
		t.Helper()
		j := obj(t, must(t, b.qz("join_quiz", map[string]any{"short_uuid": uuid, "participant_name": who, "pin": "4321"})))
		if q := arr(t, j["questions"]); len(q) != 3 || q[0].(map[string]any)["question"] != "" {
			t.Fatalf("a hosted paper carries questions: %v", q)
		}
		return j["submission_id"].(string)
	}
	ann := join(s.guest, "Ann")
	waitLine(t, lines, "quiz_participant_joined")
	bob := join(s.browser(), "Bob")

	room := obj(t, must(t, s.mgr.qz("get_live_participants", on)))
	if room["participant_count"] != float64(2) {
		t.Fatalf("lobby: %v", room)
	}
	if r := s.guest.qz("submit_answer", map[string]any{"submission_id": ann, "question_idx": 0, "selected_option": 1}); r.code != 409 {
		t.Fatalf("answer before the start: %d", r.code)
	}
	if r := s.mgr.qz("host_next_question", on); r.code != 409 {
		t.Fatalf("next before the start: %d", r.code)
	}

	st := obj(t, must(t, s.mgr.qz("host_start_quiz", on)))
	hq := arr(t, st["questions"])
	if st["participant_count"] != float64(2) || len(hq) != 3 || hq[1].(map[string]any)["correct_option"] != float64(2) {
		t.Fatalf("start: %v", st)
	}
	line := waitLine(t, lines, `"event":"quiz_question"`, `"question":"first"`, `"timer_seconds":20`)
	if strings.Contains(line, "correct") {
		t.Fatalf("the room was told the answer: %s", line)
	}
	state := obj(t, must(t, s.guest.qz("get_live_state", map[string]any{"submission_id": ann})))
	if state["status"] != "In Progress" || state["answered"] != false || obj(t, state["question"])["question_idx"] != float64(0) {
		t.Fatalf("live state: %v", state)
	}

	// Ann at once, Bob at half time; the time a browser claims is ignored.
	a := obj(t, must(t, s.guest.qz("submit_answer", map[string]any{"submission_id": ann, "question_idx": 0, "selected_option": 1, "time_taken_ms": 19999})))
	if a["points_earned"] != float64(100) {
		t.Fatalf("instant answer: %v", a)
	}
	waitLine(t, lines, `"event":"quiz_answer_count"`, `"count":1`)
	clock.Advance(10 * time.Second)
	a = obj(t, must(t, s.guest.qz("submit_answer", map[string]any{"submission_id": bob, "question_idx": 0, "selected_option": 1, "time_taken_ms": 1})))
	if a["points_earned"] != float64(75) {
		t.Fatalf("answer at half time: %v", a)
	}
	if r := s.guest.qz("submit_answer", map[string]any{"submission_id": ann, "question_idx": 2, "selected_option": 3}); r.code != 409 {
		t.Fatalf("answering a question that is not up: %d", r.code)
	}

	board := arr(t, obj(t, must(t, s.mgr.qz("host_show_leaderboard", on)))["leaderboard"])
	if len(board) != 2 || board[0].(map[string]any)["participant_name"] != "Ann" {
		t.Fatalf("board: %v", board)
	}
	waitLine(t, lines, `"event":"quiz_leaderboard"`, "Ann")

	if r := s.mgr.qz("host_next_question", map[string]any{"short_uuid": uuid, "question_idx": 9}); r.code != 400 {
		t.Fatalf("question out of range: %d", r.code)
	}
	must(t, s.mgr.qz("host_next_question", on))
	waitLine(t, lines, `"event":"quiz_question"`, `"question":"second"`)

	final := arr(t, obj(t, must(t, s.mgr.qz("host_end_quiz", on)))["leaderboard"])
	if len(final) != 2 || final[0].(map[string]any)["total_points"] != float64(300) {
		t.Fatalf("final: %v", final)
	}
	waitLine(t, lines, `"event":"quiz_ended"`)
	must(t, s.guest.qz("finish_quiz", map[string]any{"submission_id": bob}))
	rr := s.guest.qz("get_quiz_results", map[string]any{"submission_id": bob})
	out := obj(t, must(t, rr))
	if out["quiz_mode"] != "Kahoot" || out["score"] != float64(75) || out["rank"] != float64(2) || len(arr(t, out["leaderboard"])) != 2 ||
		strings.Contains(rr.body, "email") {
		t.Fatalf("results: %s", rr.body)
	}

	must(t, s.mgr.qz("host_restart_quiz", on))
	room = obj(t, must(t, s.mgr.qz("get_live_participants", on)))
	if room["participant_count"] != float64(0) {
		t.Fatalf("room after a restart: %v", room)
	}
	if r := s.guest.qz("get_quiz_results", map[string]any{"submission_id": bob}); r.code != 404 {
		t.Fatalf("an old round's token still works: %d", r.code)
	}

	// The owning partner runs their own.
	must(t, s.acme.qz("get_live_participants", map[string]any{"short_uuid": theirs}))
	if got := core.QuizTopic(uuid); got != realtime.QuizTopic(uuid) {
		t.Fatalf("topic names differ: %s", got)
	}
}
