package mcp_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/mcp"
	"github.com/lebmatter/invigil/internal/testutil"
	"github.com/lebmatter/invigil/models"
)

var (
	tdb   *testutil.DB
	clock = testutil.NewClock(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
)

func TestMain(m *testing.M) {
	code := m.Run()
	if tdb != nil {
		tdb.Close()
	}
	os.Exit(code)
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func sp(s string) *string { return &s }

// env is a Core over a clean database with teams A and B, a manager of A,
// two of A's questions in "A cat", an exam and a schedule with candidates,
// and the same in B.
type env struct {
	t    *testing.T
	core *core.Core
	srv  *mcp.Server
	mgr  *models.User
}

func newEnv(t *testing.T, rate int) *env {
	t.Helper()
	if tdb == nil {
		tdb = testutil.NewDB(t)
	}
	tdb.Reset(t)
	clock.Set(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	co := core.New(tdb.DB, tdb.Queries, core.Opt{RootURL: "http://invigil.test", Now: clock.Now, BcryptCost: bcrypt.MinCost})
	e := &env{t: t, core: co, srv: mcp.New(co, mcp.Options{RootURL: "http://invigil.test", RatePerMinute: rate, MaxBodySize: 64 << 10})}
	for _, team := range []string{"A", "B"} {
		_, err := co.CreateTeam(core.TeamInput{Name: team})
		noErr(t, err)
		m, err := co.CreateUser(core.NewUser{Email: strings.ToLower(team) + "-mgr@example.com", FirstName: "M"})
		noErr(t, err)
		noErr(t, co.AddTeamManager(team, m.ID))
		m, err = co.GetUser(m.ID)
		noErr(t, err)
		if team == "A" {
			e.mgr = m
		}
		sc, err := core.ScopeFor(m)
		noErr(t, err)
		cat := team + " cat"
		_, err = co.CreateCategory(sc, cat, nil)
		noErr(t, err)
		for i := 0; i < 2; i++ {
			mark := core.FlexInt(1)
			_, err = co.CreateQuestion(sc, core.QuestionInput{Question: sp(fmt.Sprintf("%s q%d", team, i)), Category: cat,
				Type: models.TypeChoices, Mark: &mark, Options: []core.QuestionOption{{Text: "right", IsCorrect: true}, {Text: "wrong"}}})
			noErr(t, err)
		}
		rows := []core.CategorySettingInput{{QuestionCategory: cat, NoOfQuestions: 2, MarkPerQuestion: 1}}
		d := core.FlexInt(30)
		ex, err := co.SaveExam(sc, "", core.ExamInput{Title: sp(team + " exam"), Description: sp("<p>d</p>"), Duration: &d, SelectQuestions: &rows})
		noErr(t, err)
		_, err = co.SaveSchedule(sc, core.ScheduleInput{ScheduleName: team + " sitting", Exam: ex.ID, StartDateTime: sp("2026-02-01T10:00:00Z")})
		noErr(t, err)
		cand, err := co.CreateUser(core.NewUser{Email: strings.ToLower(team) + "-cand@example.com", FirstName: "Cand", LastName: team, Roles: []string{models.RoleCandidate}})
		noErr(t, err)
		_, err = co.AddCandidates(sc, team+" sitting", []string{cand.Email}, "")
		noErr(t, err)
	}
	return e
}

// token grants team A perms and returns a token of the manager holding them.
func (e *env) token(perms ...string) string {
	e.t.Helper()
	all := append([]string{}, perms...)
	_, err := e.core.SetTeamGrant(0, "A", core.ChannelMCP, core.GrantInput{Permissions: core.PermissionNames(core.ChannelMCP), Enabled: true, MaxTTLDays: 90})
	noErr(e.t, err)
	raw, _, err := e.core.CreateToken(e.mgr, core.TokenInput{Label: "test", Team: "A", Permissions: all, TTLDays: 30})
	noErr(e.t, err)
	return raw
}

type reply struct {
	code int
	hdr  http.Header
	body map[string]any
	raw  string
}

func (e *env) post(token string, body any, hdr ...string) reply {
	e.t.Helper()
	var b []byte
	switch v := body.(type) {
	case string:
		b = []byte(v)
	default:
		b, _ = json.Marshal(v)
	}
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	return e.do(req)
}

func (e *env) do(req *http.Request) reply {
	w := httptest.NewRecorder()
	e.srv.Serve(w, req, "10.1.2.3")
	r := reply{code: w.Code, hdr: w.Header(), raw: w.Body.String()}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &r.body); err != nil {
			e.t.Fatalf("response is not JSON: %q", w.Body.String())
		}
	}
	return r
}

func rpc(id int, method string, params any) map[string]any {
	m := map[string]any{"jsonrpc": "2.0", "id": id, "method": method}
	if params != nil {
		m["params"] = params
	}
	return m
}

// call calls a tool and returns its text and whether it is an error.
func (e *env) call(token, name string, args any) (string, bool) {
	e.t.Helper()
	r := e.post(token, rpc(1, "tools/call", map[string]any{"name": name, "arguments": args}))
	if r.code != 200 || r.body["error"] != nil {
		e.t.Fatalf("%s: %d %s", name, r.code, r.raw)
	}
	res := r.body["result"].(map[string]any)
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	return text, res["isError"] == true
}

func (e *env) ok(token, name string, args any) string {
	e.t.Helper()
	text, isErr := e.call(token, name, args)
	if isErr {
		e.t.Fatalf("%s failed: %s", name, text)
	}
	return text
}

func (e *env) fails(token, name string, args any, want string) {
	e.t.Helper()
	text, isErr := e.call(token, name, args)
	if !isErr || !strings.Contains(text, want) {
		e.t.Fatalf("%s: want an error containing %q, got %v %s", name, want, isErr, text)
	}
}

func TestToolDefinitions(t *testing.T) {
	srv := mcp.New(nil, mcp.Options{})
	seen := map[string]bool{}
	for _, tl := range srv.Tools() {
		if strings.Contains(tl.Name, "delete") || strings.Contains(tl.Name, "terminate") {
			t.Errorf("tool %s destroys", tl.Name)
		}
		if tl.Description == "" || tl.Title == "" {
			t.Errorf("tool %s is not described", tl.Name)
		}
		s := tl.Schema()
		if s["type"] != "object" || s["additionalProperties"] != false {
			t.Errorf("tool %s schema: %v", tl.Name, s)
		}
		if strings.HasSuffix(tl.Perm, ":read") != tl.ReadOnly {
			t.Errorf("tool %s: %s but read-only %v", tl.Name, tl.Perm, tl.ReadOnly)
		}
		seen[tl.Perm] = true
	}
	for _, p := range core.ChannelPermissions(core.ChannelMCP) {
		if !seen[p.Name] && p.Name != core.PermPIIRead {
			t.Errorf("no tool needs %s", p.Name)
		}
	}
}

func TestTransportAndAuth(t *testing.T) {
	e := newEnv(t, 6)
	tok := e.token(core.PermQuestionsRead)

	r := e.post("", rpc(1, "ping", nil))
	if r.code != 401 || !strings.HasPrefix(r.hdr.Get("WWW-Authenticate"), "Bearer") {
		t.Fatalf("no token: %d %v", r.code, r.hdr)
	}
	if r := e.post("inv_pat_nope", rpc(1, "ping", nil)); r.code != 401 {
		t.Fatalf("bad token: %d", r.code)
	}
	// A session cookie is no way in.
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(&http.Cookie{Name: "invigil_session", Value: "x"})
	if r := e.do(req); r.code != 401 {
		t.Fatalf("cookie: %d", r.code)
	}
	if r := e.do(httptest.NewRequest(http.MethodGet, "/mcp", nil)); r.code != 405 || r.hdr.Get("Allow") != "POST" {
		t.Fatalf("GET: %d", r.code)
	}
	if r := e.post(tok, rpc(1, "ping", nil), "Origin", "https://evil.example"); r.code != 403 {
		t.Fatalf("foreign origin: %d", r.code)
	}
	if r := e.post(tok, rpc(1, "ping", nil), "Origin", "http://invigil.test"); r.code != 200 {
		t.Fatalf("own origin: %d %s", r.code, r.raw)
	}
	if r := e.post(tok, rpc(1, "ping", nil), "Content-Type", "text/plain"); r.code != 415 {
		t.Fatalf("content type: %d", r.code)
	}
	if r := e.post(tok, rpc(1, "ping", nil), "MCP-Protocol-Version", "1999-01-01"); r.code != 400 {
		t.Fatalf("protocol version: %d", r.code)
	}
		if r := e.post(tok, `[{"jsonrpc":"2.0","id":1,"method":"ping"}]`); r.code != 200 || r.body["error"] == nil {
		t.Fatalf("batch: %d %s", r.code, r.raw)
	}
	if r := e.post(tok, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"}); r.code != 202 {
		t.Fatalf("notification: %d", r.code)
	}
	r = e.post(tok, rpc(1, "nope", nil))
	if r.body["error"].(map[string]any)["code"] != float64(-32601) {
		t.Fatalf("unknown method: %s", r.raw)
	}
	// Six a minute: the seventh is refused.
	if r := e.post(tok, rpc(1, "ping", nil)); r.code != 429 || r.hdr.Get("Retry-After") == "" {
		t.Fatalf("rate limit: %d", r.code)
	}
	clock.Advance(time.Minute)
	if r := e.post(tok, rpc(1, "ping", nil)); r.code != 200 {
		t.Fatalf("after a minute: %d", r.code)
	}
	// Too large.
	big := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"x":"` + strings.Repeat("x", 70<<10) + `"}}`
	if r := e.post(tok, big); r.code != 413 {
		t.Fatalf("large body: %d", r.code)
	}
}

func TestInitializeAndList(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermQuestionsRead, core.PermExamsWrite)

	r := e.post(tok, rpc(1, "initialize", map[string]any{"protocolVersion": "2025-03-26", "capabilities": map[string]any{},
		"clientInfo": map[string]any{"name": "test", "version": "1"}}))
	res := r.body["result"].(map[string]any)
	if res["protocolVersion"] != "2025-03-26" || res["capabilities"].(map[string]any)["tools"] == nil {
		t.Fatalf("initialize: %s", r.raw)
	}
	r = e.post(tok, rpc(2, "initialize", map[string]any{"protocolVersion": "2030-01-01"}))
	if r.body["result"].(map[string]any)["protocolVersion"] != mcp.ProtocolVersions[0] {
		t.Fatalf("unknown version: %s", r.raw)
	}

	r = e.post(tok, rpc(3, "tools/list", nil))
	var names []string
	for _, x := range r.body["result"].(map[string]any)["tools"].([]any) {
		names = append(names, x.(map[string]any)["name"].(string))
	}
	got := strings.Join(names, ",")
	want := "list_categories,list_questions,get_question,question_breakdown,list_exams,get_exam,get_exam_questions,save_exam,duplicate_exam"
	if got != want {
		t.Fatalf("tools:\n got %s\nwant %s", got, want)
	}
}

func TestToolCallsAreScopedAndAudited(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermQuestionsWrite, core.PermExamsRead)

	// Reads see team A only.
	cats := e.ok(tok, "list_categories", map[string]any{})
	if !strings.Contains(cats, `"A cat"`) || strings.Contains(cats, "B cat") {
		t.Fatalf("categories: %s", cats)
	}
	if ex := e.ok(tok, "list_exams", nil); !strings.Contains(ex, "A exam") || strings.Contains(ex, "B exam") {
		t.Fatalf("exams: %s", ex)
	}
	e.fails(tok, "list_questions", map[string]any{"category": "B cat"}, "permission")

	// Writes land in team A.
	e.ok(tok, "create_category", map[string]any{"category": "Agent cat"})
	out := e.ok(tok, "create_questions", map[string]any{"questions": []map[string]any{
		{"category": "Agent cat", "question": "<p>2+2?</p><script>x()</script>", "type": "Choices", "mark": 1,
			"options": []map[string]any{{"text": "4", "is_correct": true}, {"text": "5"}}},
		{"category": "B cat", "question": "sneaky", "type": "Choices", "options": []map[string]any{{"text": "a", "is_correct": true}, {"text": "b"}}},
	}})
	if !strings.Contains(out, `"created":1`) {
		t.Fatalf("create: %s", out)
	}
	qs := e.ok(tok, "list_questions", map[string]any{"category": "Agent cat"})
	if !strings.Contains(qs, "2+2?") || strings.Contains(qs, "<script") {
		t.Fatalf("questions: %s", qs)
	}

	// Strict arguments.
	e.fails(tok, "list_questions", map[string]any{"category": "A cat", "extra": 1}, "unknown field")
	e.fails(tok, "list_questions", map[string]any{}, "category is required")
	e.fails(tok, "list_questions", map[string]any{"category": 5}, "invalid arguments")
	e.fails(tok, "list_questions", "nope", "must be an object")
	e.fails(tok, "list_categories", map[string]any{"limit": 500}, "at most 200")
	e.fails(tok, "create_questions", map[string]any{"questions": []map[string]any{{"category": "A cat", "question": "q", "type": "Essay"}}}, "must be one of")
	many := make([]map[string]any, 51)
	for i := range many {
		many[i] = map[string]any{"category": "A cat", "question": "q", "type": "Choices"}
	}
	e.fails(tok, "create_questions", map[string]any{"questions": many}, "more than 50")

	// A tool beyond the token: an error, and recorded as denied.
	e.fails(tok, "save_exam", map[string]any{"title": "x"}, "does not hold exams:write")
	r := e.post(tok, rpc(1, "tools/call", map[string]any{"name": "drop_everything"}))
	if r.body["error"] == nil {
		t.Fatalf("unknown tool: %s", r.raw)
	}

	rows, total, err := e.core.QueryAudit(core.AuditFilter{Limit: 100})
	noErr(t, err)
	denied := 0
	for _, a := range rows {
		if a.Channel != "mcp" || a.TokenLabel != "test" || a.TeamID != "A" || a.IP != "10.1.2.3" {
			t.Fatalf("audit row: %+v", a)
		}
		if a.Outcome == models.AuditDenied {
			denied++
		}
	}
	if total < 10 || denied < 9 {
		t.Fatalf("audit: %d rows, %d denied", total, denied)
	}

	// Narrowing the grant takes the tool away at once.
	_, err = e.core.SetTeamGrant(0, "A", core.ChannelMCP, core.GrantInput{Permissions: []string{core.PermQuestionsRead, core.PermExamsRead}, Enabled: true, MaxTTLDays: 30})
	noErr(t, err)
	e.fails(tok, "create_category", map[string]any{"category": "Late"}, "does not hold questions:write")
	// Revoking the token ends it.
	list, _, err := e.core.QueryTokens(core.TokenFilter{UserID: e.mgr.ID})
	noErr(t, err)
	noErr(t, e.core.RevokeToken(e.mgr, list[0].ID))
	if r := e.post(tok, rpc(1, "ping", nil)); r.code != 401 {
		t.Fatalf("revoked: %d", r.code)
	}
}

func TestCandidatesAreMaskedWithoutPII(t *testing.T) {
	e := newEnv(t, 0)
	masked := e.token(core.PermUsersWrite, core.PermResultsRead, core.PermSubmissionsRead)
	open := e.token(core.PermUsersRead, core.PermPIIRead)

	out := e.ok(masked, "schedule_candidates", map[string]any{"schedule": "A sitting"})
	if strings.Contains(out, "a-cand@example.com") || strings.Contains(out, "Cand A") || !strings.Contains(out, `"candidate":"cand-`) {
		t.Fatalf("masked: %s", out)
	}
	for _, tool := range []string{"schedule_results", "list_submissions"} {
		if out := e.ok(masked, tool, map[string]any{"schedule": "A sitting"}); strings.Contains(out, "a-cand@") {
			t.Fatalf("%s not masked: %s", tool, out)
		}
	}
	out = e.ok(open, "schedule_candidates", map[string]any{"schedule": "A sitting"})
	if !strings.Contains(out, "a-cand@example.com") || !strings.Contains(out, "Cand A") {
		t.Fatalf("with pii:read: %s", out)
	}
	e.fails(masked, "schedule_candidates", map[string]any{"schedule": "B sitting"}, "permission")

	// Another team's submission is not found by id.
	sc, _ := core.ScopeFor(mustUser(t, e, "b-mgr@example.com"))
	cands, err := e.core.ScheduleCandidates(sc, "B sitting")
	noErr(t, err)
	e.fails(masked, "get_submission", map[string]any{"submission": cands[0].ID}, "not found")

	// Registering: candidates only.
	_, err = e.core.CreateUser(core.NewUser{Email: "new-cand@example.com", FirstName: "N", Roles: []string{models.RoleCandidate}})
	noErr(t, err)
	out = e.ok(masked, "add_candidates", map[string]any{"schedule": "A sitting",
		"emails": []string{"new-cand@example.com", "b-mgr@example.com", "ghost@example.com"}})
	if !strings.Contains(out, `"added":1`) || !strings.Contains(out, "b-mgr@example.com") || !strings.Contains(out, "ghost@example.com") {
		t.Fatalf("add_candidates: %s", out)
	}
	e.fails(masked, "add_candidates", map[string]any{"schedule": "B sitting", "emails": []string{"new-cand@example.com"}}, "permission")
}

func mustUser(t *testing.T, e *env, email string) *models.User {
	t.Helper()
	u, err := e.core.GetUserByEmail(email)
	noErr(t, err)
	return u
}

// Every tool once, inside team A.
func TestEveryTool(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermissionNames(core.ChannelMCP)...)

	// Questions.
	qs := e.ok(tok, "list_questions", map[string]any{"category": "A cat"})
	var questions []struct {
		ID string `json:"name"`
	}
	noErr(t, json.Unmarshal([]byte(qs), &questions))
	if len(questions) != 2 {
		t.Fatalf("questions: %s", qs)
	}
	if out := e.ok(tok, "get_question", map[string]any{"id": questions[0].ID}); !strings.Contains(out, "A q") {
		t.Fatalf("get_question: %s", out)
	}
	if out := e.ok(tok, "question_breakdown", nil); !strings.Contains(out, `"A cat"`) || strings.Contains(out, "B cat") {
		t.Fatalf("breakdown: %s", out)
	}
	out := e.ok(tok, "update_question", map[string]any{"id": questions[0].ID, "question": "<p>Edited</p>", "difficulty": "Hard"})
	if !strings.Contains(out, "Edited") || !strings.Contains(out, `"Hard"`) {
		t.Fatalf("update_question: %s", out)
	}
	e.ok(tok, "set_reading_time", map[string]any{"category": "A cat", "seconds": 30})
	e.fails(tok, "set_reading_time", map[string]any{"category": "A cat", "seconds": 4000}, "at most 3600")

	// Exams.
	var exams []struct {
		ID string `json:"name"`
	}
	noErr(t, json.Unmarshal([]byte(e.ok(tok, "list_exams", map[string]any{"search": "A"})), &exams))
	if len(exams) != 1 {
		t.Fatalf("exams: %v", exams)
	}
	exam := exams[0].ID
	if out := e.ok(tok, "get_exam", map[string]any{"exam": exam}); !strings.Contains(out, "A exam") {
		t.Fatalf("get_exam: %s", out)
	}
	if out := e.ok(tok, "get_exam_questions", map[string]any{"exam": exam}); !strings.Contains(out, "A q") {
		t.Fatalf("get_exam_questions: %s", out)
	}
	e.fails(tok, "save_exam", map[string]any{"title": "No duration"}, "needs title, duration and question_type")
	out = e.ok(tok, "save_exam", map[string]any{"title": "Agent exam", "duration": 20, "question_type": "Choices",
		"description": "<p>x</p>", "pass_percentage": 60,
		"select_questions": []map[string]any{{"question_category": "A cat", "no_of_questions": 2, "mark_per_question": 1}}})
	if !strings.Contains(out, `"team":"A"`) || !strings.Contains(out, "Agent exam") {
		t.Fatalf("save_exam: %s", out)
	}
	e.fails(tok, "save_exam", map[string]any{"title": "Thief", "duration": 20, "question_type": "Choices",
		"select_questions": []map[string]any{{"question_category": "B cat", "no_of_questions": 1, "mark_per_question": 1}}}, "")
	if out := e.ok(tok, "save_exam", map[string]any{"exam": exam, "duration": 45}); !strings.Contains(out, `"duration":45`) {
		t.Fatalf("edit exam: %s", out)
	}
	if out := e.ok(tok, "duplicate_exam", map[string]any{"exam": exam}); !strings.Contains(out, `"team":"A"`) {
		t.Fatalf("duplicate: %s", out)
	}

	// Schedules.
	if out := e.ok(tok, "list_schedules", map[string]any{}); !strings.Contains(out, "A sitting") || strings.Contains(out, "B sitting") {
		t.Fatalf("schedules: %s", out)
	}
	e.ok(tok, "get_schedule", map[string]any{"schedule": "A sitting"})
	e.ok(tok, "ongoing_schedules", nil)
	e.ok(tok, "schedule_examiners", map[string]any{"schedule": "A sitting"})
	e.fails(tok, "save_schedule", map[string]any{"name": "x"}, "needs name, exam and start_date_time")
	e.fails(tok, "save_schedule", map[string]any{"name": "x", "exam": exam, "start_date_time": "tomorrow"}, "expected form")
	out = e.ok(tok, "save_schedule", map[string]any{"name": "Agent sitting", "exam": exam, "start_date_time": "2026-03-01T10:00:00+05:30",
		"schedule_type": "Flexible", "schedule_expire_in_days": 3})
	if !strings.Contains(out, "Agent sitting") || !strings.Contains(out, "Flexible") {
		t.Fatalf("save_schedule: %s", out)
	}
	e.ok(tok, "save_schedule", map[string]any{"schedule": "Agent sitting", "badge": "Mock"})
	e.fails(tok, "save_schedule", map[string]any{"schedule": "B sitting", "badge": "Mine"}, "permission")

	// Submissions, results, evaluations.
	var subs []struct {
		ID string `json:"id"`
	}
	noErr(t, json.Unmarshal([]byte(e.ok(tok, "list_submissions", map[string]any{"schedule": "A sitting"})), &subs))
	if len(subs) != 1 {
		t.Fatalf("submissions: %v", subs)
	}
	if out := e.ok(tok, "get_submission", map[string]any{"submission": subs[0].ID}); !strings.Contains(out, `"status":"Registered"`) {
		t.Fatalf("get_submission: %s", out)
	}
	if out := e.ok(tok, "grant_extra_time", map[string]any{"submission": subs[0].ID, "minutes": 15}); !strings.Contains(out, `"additional_time_given":15`) {
		t.Fatalf("extra time: %s", out)
	}
	e.fails(tok, "grant_extra_time", map[string]any{"submission": subs[0].ID, "minutes": 61}, "at most 60")
	e.fails(tok, "reassign_submission", map[string]any{"submission": subs[0].ID}, "Give proctor")
	e.fails(tok, "reassign_submission", map[string]any{"submission": subs[0].ID, "proctor": "nobody@example.com"}, "")
	e.fails(tok, "get_submission", map[string]any{"submission": "../../etc"}, "expected form")
	e.ok(tok, "schedule_results", map[string]any{"schedule": "A sitting"})
	e.ok(tok, "analytics_summary", map[string]any{"exam": exam})
	e.ok(tok, "analytics_questions", map[string]any{"exam": exam, "schedule": "A sitting"})
	e.ok(tok, "analytics_incidents", map[string]any{"exam": exam})
	if out := e.ok(tok, "pending_evaluations", nil); out != "[]" {
		t.Fatalf("pending: %s", out)
	}
	e.fails(tok, "evaluation_answers", map[string]any{"submission": subs[0].ID}, "")
	e.fails(tok, "save_marks", map[string]any{"submission": subs[0].ID, "question": "x", "marks": 1}, "")
	e.fails(tok, "finish_evaluation", map[string]any{"submission": subs[0].ID}, "")
}
