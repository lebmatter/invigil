package rest_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/rest"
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

// env is a Core over a clean database with teams A and B, each with a
// manager, two questions in "<team> cat", an exam, a schedule "<team>
// sitting" with one candidate, and an admin.
type env struct {
	t     *testing.T
	core  *core.Core
	srv   *rest.Server
	admin *models.User
	mgr   *models.User
	exam  string
}

func newEnv(t *testing.T, rate int) *env {
	t.Helper()
	if tdb == nil {
		tdb = testutil.NewDB(t)
	}
	tdb.Reset(t)
	clock.Set(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	co := core.New(tdb.DB, tdb.Queries, core.Opt{RootURL: "http://invigil.test", Now: clock.Now, BcryptCost: bcrypt.MinCost})
	e := &env{t: t, core: co, srv: rest.New(co, rest.Options{RootURL: "http://invigil.test", RatePerMinute: rate, MaxBodySize: 64 << 10, Version: "test"})}
	noErr(t, co.InstallDefaultEmailTemplates())
	var err error
	e.admin, err = co.CreateUser(core.NewUser{Email: "admin@example.com", Roles: []string{models.RoleAdmin}})
	noErr(t, err)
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
		if team == "A" {
			e.exam = ex.ID
		}
		_, err = co.SaveSchedule(sc, core.ScheduleInput{ScheduleName: team + " sitting", Exam: ex.ID, StartDateTime: sp("2026-02-01T10:00:00Z")})
		noErr(t, err)
		cand, err := co.CreateUser(core.NewUser{Email: strings.ToLower(team) + "-cand@example.com", FirstName: "Cand", LastName: team, Roles: []string{models.RoleCandidate}})
		noErr(t, err)
		_, err = co.AddCandidates(sc, team+" sitting", []string{cand.Email}, "")
		noErr(t, err)
	}
	return e
}

// token grants team A's API every permission and makes a team token
// holding perms.
func (e *env) token(perms ...string) string {
	e.t.Helper()
	_, err := e.core.SetTeamGrant(0, "A", core.ChannelAPI, core.GrantInput{Permissions: core.PermissionNames(core.ChannelAPI), Enabled: true, MaxTTLDays: 365})
	noErr(e.t, err)
	raw, _, err := e.core.CreateTeamToken(e.admin, core.TokenInput{Label: "lms", Team: "A", Permissions: perms, TTLDays: 90})
	noErr(e.t, err)
	return raw
}

type reply struct {
	code int
	hdr  http.Header
	body map[string]any
	raw  string
}

// data is the answer's data as JSON text.
func (r reply) data() string {
	b, _ := json.Marshal(r.body["data"])
	return string(b)
}

func (r reply) errCode() string {
	if m, ok := r.body["error"].(map[string]any); ok {
		s, _ := m["code"].(string)
		return s
	}
	return ""
}

// req sends a request; body may be nil, a string or a value to encode.
// hdr are header name and value pairs.
func (e *env) req(method, path, token string, body any, hdr ...string) reply {
	e.t.Helper()
	var b []byte
	switch v := body.(type) {
	case nil:
	case string:
		b = []byte(v)
	default:
		b, _ = json.Marshal(v)
	}
	r := httptest.NewRequest(method, path, bytes.NewReader(b))
	if b != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.srv.Serve(w, r, "10.9.8.7")
	out := reply{code: w.Code, hdr: w.Header(), raw: w.Body.String()}
	if w.Body.Len() > 0 {
		if err := json.Unmarshal(w.Body.Bytes(), &out.body); err != nil {
			e.t.Fatalf("%s %s: answer is not JSON: %q", method, path, w.Body.String())
		}
	}
	return out
}

// ok sends a request that must succeed and returns its data.
func (e *env) ok(method, path, token string, body any) string {
	e.t.Helper()
	r := e.req(method, path, token, body)
	if r.code != 200 && r.code != 201 {
		e.t.Fatalf("%s %s: %d %s", method, path, r.code, r.raw)
	}
	return r.data()
}

// fails sends a request that must fail with status and error code.
func (e *env) fails(method, path, token string, body any, status int, code string) reply {
	e.t.Helper()
	r := e.req(method, path, token, body)
	if r.code != status || (code != "" && r.errCode() != code) {
		e.t.Fatalf("%s %s: want %d %s, got %d %s", method, path, status, code, r.code, r.raw)
	}
	return r
}

func p(s string) string { return "/api/v1" + s }

func esc(s string) string { return url.PathEscape(s) }

func TestRoutingAndAuth(t *testing.T) {
	e := newEnv(t, 5)
	tok := e.token(core.PermQuestionsRead)

	// Unknown paths and methods are answered before the token is looked at.
	e.fails("GET", p("/nothing"), "", nil, 404, "not_found")
	e.fails("GET", "/api/v1", "", nil, 404, "not_found")
	r := e.fails("DELETE", p("/exams/x"), "", nil, 405, "method_not_allowed")
	if r.hdr.Get("Allow") != "GET, PATCH" {
		t.Fatalf("allow: %q", r.hdr.Get("Allow"))
	}
	e.fails("OPTIONS", p("/categories"), "", nil, 405, "method_not_allowed")
	e.fails("POST", p("/me"), tok, nil, 405, "method_not_allowed")

	// Bearer team tokens only.
	r = e.fails("GET", p("/categories"), "", nil, 401, "unauthorized")
	if !strings.HasPrefix(r.hdr.Get("WWW-Authenticate"), "Bearer") {
		t.Fatal("no WWW-Authenticate")
	}
	e.fails("GET", p("/categories"), "inv_tok_nope", nil, 401, "unauthorized")
	_, err := e.core.SetTeamGrant(0, "A", core.ChannelMCP, core.GrantInput{Permissions: []string{core.PermQuestionsRead}, Enabled: true})
	noErr(t, err)
	personal, _, err := e.core.CreateToken(e.mgr, core.TokenInput{Label: "agent", Team: "A", Permissions: []string{core.PermQuestionsRead}, TTLDays: 7})
	noErr(t, err)
	if r := e.fails("GET", p("/categories"), personal, nil, 401, "unauthorized"); !strings.Contains(r.raw, "not for API") {
		t.Fatalf("personal token: %s", r.raw)
	}
	// A session cookie is no way in.
	req := httptest.NewRequest("GET", p("/categories"), nil)
	req.AddCookie(&http.Cookie{Name: "invigil_session", Value: "x"})
	w := httptest.NewRecorder()
	e.srv.Serve(w, req, "")
	if w.Code != 401 {
		t.Fatalf("cookie: %d", w.Code)
	}

	// Who am I, and the rate limit.
	r = e.req("GET", p("/me"), tok, nil)
	if r.code != 200 || !strings.Contains(r.data(), `"team":"A"`) || !strings.Contains(r.data(), `"permissions":["questions:read"]`) {
		t.Fatalf("me: %d %s", r.code, r.raw)
	}
	if r.hdr.Get("X-RateLimit-Limit") != "5" || r.hdr.Get("X-RateLimit-Remaining") != "4" || r.hdr.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers: %v", r.hdr)
	}
	for i := 0; i < 4; i++ {
		e.ok("GET", p("/categories"), tok, nil)
	}
	r = e.fails("GET", p("/categories"), tok, nil, 429, "rate_limited")
	if r.hdr.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
}

func TestStrictRequests(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermQuestionsWrite, core.PermExamsRead)

	// Team A only.
	if out := e.ok("GET", p("/categories"), tok, nil); !strings.Contains(out, "A cat") || strings.Contains(out, "B cat") {
		t.Fatalf("categories: %s", out)
	}
	if out := e.ok("GET", p("/categories/"+esc("A cat")+"/questions"), tok, nil); !strings.Contains(out, "A q0") {
		t.Fatalf("questions: %s", out)
	}
	if r := e.req("GET", p("/categories/"+esc("B cat")+"/questions"), tok, nil); r.code != 403 && r.code != 404 {
		t.Fatalf("other team's category: %d", r.code)
	}

	// Without the permission: refused and recorded.
	e.fails("GET", p("/schedules"), tok, nil, 403, "forbidden")
	entries, _, err := e.core.QueryAudit(core.AuditFilter{Channel: core.ChannelAPI, Outcome: models.AuditDenied, Search: "list_schedules"})
	noErr(t, err)
	if len(entries) != 1 || entries[0].Action != "list_schedules" || entries[0].TokenLabel != "lms" || entries[0].UserID != nil || entries[0].IP != "10.9.8.7" {
		t.Fatalf("audit: %+v", entries)
	}

	// Strict input.
	e.fails("GET", p("/categories?serch=x"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/categories?limit=many"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/categories?limit=500"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/categories?search=a&search=b"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/categories"), tok, `{}`, 400, "invalid_request")
	e.fails("POST", p("/categories"), tok, `[1]`, 400, "invalid_argument")
	e.fails("POST", p("/categories"), tok, `{"category": "X", "colour": "red"}`, 400, "invalid_argument")
	e.fails("POST", p("/categories"), tok, `{"category": "X"`, 400, "invalid_argument")
	e.fails("POST", p("/categories?category=X"), tok, `{"category": "X"}`, 400, "invalid_argument")
	r := e.req("POST", p("/categories"), tok, `{"category": "X"}`, "Content-Type", "text/plain")
	if r.code != 415 {
		t.Fatalf("content type: %d", r.code)
	}
	big := `{"category": "` + strings.Repeat("x", 70<<10) + `"}`
	e.fails("POST", p("/categories"), tok, big, 413, "too_large")

	// Made in team A, with 201.
	r = e.req("POST", p("/categories"), tok, map[string]any{"category": "API cat"})
	if r.code != 201 || !strings.Contains(r.data(), `"team":"A"`) {
		t.Fatalf("create category: %d %s", r.code, r.raw)
	}
}

func TestIdempotency(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermQuestionsWrite)
	body := map[string]any{"category": "Once"}

	first := e.req("POST", p("/categories"), tok, body, "Idempotency-Key", "k-1")
	if first.code != 201 {
		t.Fatalf("first: %d %s", first.code, first.raw)
	}
	again := e.req("POST", p("/categories"), tok, body, "Idempotency-Key", "k-1")
	if again.code != 201 || again.raw != first.raw || again.hdr.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("replay: %d %s %v", again.code, again.raw, again.hdr)
	}
	// Without the key, the second is a conflict: it was made once only.
	if r := e.req("POST", p("/categories"), tok, body); r.code != 409 {
		t.Fatalf("made twice? %d %s", r.code, r.raw)
	}
	r := e.req("POST", p("/categories"), tok, map[string]any{"category": "Other"}, "Idempotency-Key", "k-1")
	if r.code != 422 || r.errCode() != "idempotency_key_reused" {
		t.Fatalf("reused: %d %s", r.code, r.raw)
	}
	if r := e.req("POST", p("/categories"), tok, body, "Idempotency-Key", "bad key!"); r.code != 400 {
		t.Fatalf("bad key: %d", r.code)
	}
	if r := e.req("GET", p("/categories"), tok, nil, "Idempotency-Key", "k-2"); r.code != 400 {
		t.Fatalf("key on GET: %d", r.code)
	}
	// A day later the key is free again.
	clock.Advance(25 * time.Hour)
	if r := e.req("POST", p("/categories"), tok, map[string]any{"category": "Other"}, "Idempotency-Key", "k-1"); r.code != 201 {
		t.Fatalf("after a day: %d %s", r.code, r.raw)
	}
}

func TestRosterAndResults(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermUsersWrite, core.PermResultsRead)
	path := p("/schedules/" + esc("A sitting") + "/candidates")
	roster := map[string]any{"candidates": []map[string]any{
		{"email": "a-cand@example.com"}, {"email": "new@example.com", "first_name": "Nia"}, {"email": "a-mgr@example.com"},
	}}

	// Making accounts needs candidates:create.
	e.fails("POST", path, tok, map[string]any{"candidates": roster["candidates"], "create_accounts": true}, 403, "forbidden")
	out := e.ok("POST", path, tok, roster)
	if !strings.Contains(out, `"counts":{"already":1,"created":0,"refused":2,"registered":0}`) {
		t.Fatalf("roster: %s", out)
	}
	tok2 := e.token(core.PermUsersWrite, core.PermCandidatesCreate, core.PermPIIRead)
	out = e.ok("POST", path, tok2, map[string]any{"candidates": roster["candidates"], "create_accounts": true})
	if !strings.Contains(out, `"counts":{"already":1,"created":1,"refused":1,"registered":0}`) {
		t.Fatalf("roster with create: %s", out)
	}
	// The sync is one row in the audit log, made by the token, with ids
	// and counts but no emails.
	page, err := e.core.QueryAuditLog(core.Scope{All: true}, core.AuditLogFilter{Entity: "schedule", EntityID: "A sitting"})
	noErr(t, err)
	syncs := 0
	for _, r := range page.Rows {
		if r.Action == "sync_candidates" {
			syncs++
			if r.TokenID == "" || strings.Contains(string(r.Meta), "@") || !strings.Contains(string(r.Meta), `"new_users"`) {
				t.Fatalf("sync row: %+v %s", r, r.Meta)
			}
		}
	}
	if syncs != 1 {
		t.Fatalf("sync rows: %d", syncs)
	}
	if r := e.req("POST", path, tok2, map[string]any{"candidates": []any{}}); r.code != 400 {
		t.Fatalf("empty roster: %d", r.code)
	}
	if r := e.req("POST", p("/schedules/"+esc("B sitting")+"/candidates"), tok2, roster); r.code < 400 {
		t.Fatalf("other team's schedule: %d", r.code)
	}

	// The roster read back: masked without pii:read, plain with it.
	if out := e.ok("GET", path, tok, nil); strings.Contains(out, "@example.com") || !strings.Contains(out, "cand-") {
		t.Fatalf("masked roster: %s", out)
	}
	if out := e.ok("GET", path, tok2, nil); !strings.Contains(out, "new@example.com") {
		t.Fatalf("plain roster: %s", out)
	}

	// The results feed: nothing finished yet, then a cursor walk.
	r := e.req("GET", p("/results"), tok, nil)
	if r.code != 200 || r.raw != `{"data":[],"next_cursor":null}` {
		t.Fatalf("results: %d %s", r.code, r.raw)
	}
	e.fails("GET", p("/results?updated_since=yesterday"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/results?cursor=nope"), tok, nil, 400, "invalid_argument")
	e.ok("GET", p("/results?updated_since=2026-01-01T00:00:00Z&exam="+esc(e.exam)+"&limit=10"), tok, nil)
	e.ok("GET", p("/certificates?issued_since=2026-01-01T00:00:00%2B05:30"), tok, nil)
}

// Every route once, inside team A.
func TestEveryRoute(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermissionNames(core.ChannelAPI)...)
	ex := esc(e.exam)
	sit := esc("A sitting")

	var qs []struct {
		ID string `json:"name"`
	}
	noErr(t, json.Unmarshal([]byte(e.ok("GET", p("/categories/"+esc("A cat")+"/questions"), tok, nil)), &qs))
	q := esc(qs[0].ID)
	e.ok("GET", p("/questions/"+q), tok, nil)
	e.ok("GET", p("/question-breakdown"), tok, nil)
	if out := e.ok("PATCH", p("/questions/"+q), tok, map[string]any{"difficulty": "Hard"}); !strings.Contains(out, `"Hard"`) {
		t.Fatalf("patch question: %s", out)
	}
	e.ok("PUT", p("/categories/"+esc("A cat")+"/reading-time"), tok, map[string]any{"seconds": 20})
	out := e.ok("POST", p("/questions"), tok, map[string]any{"questions": []map[string]any{{
		"category": "A cat", "question": "<p>New</p>", "type": "Choices", "mark": 1,
		"options": []map[string]any{{"text": "yes", "is_correct": true}, {"text": "no"}},
	}}})
	if !strings.Contains(out, `"created":1`) {
		t.Fatalf("create questions: %s", out)
	}

	e.ok("GET", p("/exams?search=A"), tok, nil)
	e.ok("GET", p("/exams/"+ex), tok, nil)
	e.ok("GET", p("/exams/"+ex+"/questions"), tok, nil)
	e.fails("POST", p("/exams"), tok, map[string]any{"title": "No duration"}, 400, "invalid_argument")
	if out := e.ok("POST", p("/exams"), tok, map[string]any{"title": "API exam", "duration": 20, "question_type": "Choices"}); !strings.Contains(out, `"team":"A"`) {
		t.Fatalf("create exam: %s", out)
	}
	if out := e.ok("PATCH", p("/exams/"+ex), tok, map[string]any{"duration": 45}); !strings.Contains(out, `"duration":45`) {
		t.Fatalf("patch exam: %s", out)
	}
	e.ok("POST", p("/exams/"+ex+"/duplicate"), tok, nil)

	if out := e.ok("GET", p("/schedules"), tok, nil); !strings.Contains(out, "A sitting") || strings.Contains(out, "B sitting") {
		t.Fatalf("schedules: %s", out)
	}
	e.ok("GET", p("/schedules?exam="+ex), tok, nil)
	if out := e.ok("GET", p("/schedules/"+sit), tok, nil); !strings.Contains(out, "A sitting") {
		t.Fatalf("schedule: %s", out)
	}
	e.ok("GET", p("/ongoing-schedules"), tok, nil)
	e.ok("GET", p("/schedules/"+sit+"/examiners"), tok, nil)
	e.fails("POST", p("/schedules"), tok, map[string]any{"name": "Term 2", "exam": e.exam}, 400, "invalid_argument")
	if out := e.ok("POST", p("/schedules"), tok, map[string]any{"name": "Term 2", "exam": e.exam, "start_date_time": "2026-03-01T10:00:00+05:30"}); !strings.Contains(out, "Term 2") {
		t.Fatalf("create schedule: %s", out)
	}
	if out := e.ok("PATCH", p("/schedules/"+esc("Term 2")), tok, map[string]any{"badge": "Mid"}); !strings.Contains(out, "Mid") {
		t.Fatalf("patch schedule: %s", out)
	}
	e.fails("PATCH", p("/schedules/"+esc("B sitting")), tok, map[string]any{"badge": "Mine"}, 403, "forbidden")

	var subs []struct {
		ID string `json:"id"`
	}
	noErr(t, json.Unmarshal([]byte(e.ok("GET", p("/schedules/"+sit+"/submissions"), tok, nil)), &subs))
	if len(subs) != 1 {
		t.Fatalf("submissions: %v", subs)
	}
	sub := esc(subs[0].ID)
	if out := e.ok("GET", p("/submissions/"+sub), tok, nil); !strings.Contains(out, `"status":"Registered"`) {
		t.Fatalf("submission: %s", out)
	}
	if out := e.ok("PUT", p("/submissions/"+sub+"/extra-time"), tok, map[string]any{"minutes": 10}); !strings.Contains(out, `"additional_time_given":10`) {
		t.Fatalf("extra time: %s", out)
	}
	e.fails("PUT", p("/submissions/"+sub+"/extra-time"), tok, map[string]any{"minutes": 61}, 400, "invalid_argument")
	e.fails("PUT", p("/submissions/"+sub+"/examiners"), tok, map[string]any{}, 400, "invalid_argument")
	e.fails("GET", p("/submissions/..%2F..%2Fetc"), tok, nil, 400, "invalid_argument")

	e.ok("GET", p("/schedules/"+sit+"/results"), tok, nil)
	e.ok("GET", p("/exams/"+ex+"/analytics"), tok, nil)
	e.ok("GET", p("/exams/"+ex+"/analytics/questions?schedule="+sit), tok, nil)
	e.ok("GET", p("/exams/"+ex+"/analytics/incidents"), tok, nil)

	// Calls of every route were recorded, none failed: reads and refusals
	// as calls, changes that went through as changes made by the token.
	entries, total, err := e.core.QueryAudit(core.AuditFilter{Channel: core.ChannelAPI, Limit: 500})
	noErr(t, err)
	if total < 15 {
		t.Fatalf("audit: %d", total)
	}
	for _, en := range entries {
		if en.Outcome == models.AuditError {
			t.Fatalf("an error: %+v", en)
		}
	}
	page, err := e.core.QueryAuditLog(core.Scope{All: true}, core.AuditLogFilter{Channel: core.ChannelAPI, Kind: models.AuditChange, Limit: 200})
	noErr(t, err)
	made := map[string]bool{}
	for _, r := range page.Rows {
		if r.TokenID == "" || r.RequestID == "" {
			t.Fatalf("change without its token: %+v", r)
		}
		made[r.Action] = true
	}
	for _, a := range []string{"create_exam", "create_schedule", "set_extra_time", "create_questions"} {
		if !made[a] {
			t.Fatalf("no %s change in %v", a, made)
		}
	}
}

func TestOpenAPI(t *testing.T) {
	e := newEnv(t, 0)
	tok := e.token(core.PermResultsRead)
	e.fails("GET", p("/openapi.json"), "", nil, 401, "unauthorized")
	r := e.req("GET", p("/openapi.json"), tok, nil)
	if r.code != 200 || r.body["openapi"] != "3.1.0" {
		t.Fatalf("openapi: %d %.200s", r.code, r.raw)
	}
	paths := r.body["paths"].(map[string]any)
	for _, o := range e.srv.Ops() {
		item, _ := paths[o.Path].(map[string]any)
		if item == nil || item[strings.ToLower(o.Method)] == nil {
			t.Errorf("%s %s missing", o.Method, o.Path)
		}
	}
	sync := paths["/schedules/{schedule}/candidates"].(map[string]any)["post"].(map[string]any)
	body := sync["requestBody"].(map[string]any)["content"].(map[string]any)["application/json"].(map[string]any)["schema"].(map[string]any)
	if body["additionalProperties"] != false || body["properties"].(map[string]any)["schedule"] != nil {
		t.Fatalf("sync body: %v", body)
	}
	feed := paths["/results"].(map[string]any)["get"].(map[string]any)
	if len(feed["parameters"].([]any)) != 5 {
		t.Fatalf("feed parameters: %v", feed["parameters"])
	}
}

// The audit log over the API: audit:read only, the token's team only,
// people by pseudonym without pii:read.
func TestAuditLogRoute(t *testing.T) {
	e := newEnv(t, 0)
	none := e.token(core.PermExamsRead)
	e.fails("GET", p("/audit-log"), none, nil, 403, "forbidden")

	// The manager renames the exam in the browser.
	sc, err := core.ScopeFor(e.mgr)
	noErr(t, err)
	_, err = e.core.As(core.Actor{UserID: e.mgr.ID, Channel: core.ChannelWeb, IP: "10.1.2.3"}).SaveExam(sc, e.exam, core.ExamInput{Title: sp("A exam, renamed")})
	noErr(t, err)

	tok := e.token(core.PermAuditRead)
	out := e.ok("GET", p("/audit-log?kind=change&entity=exam"), tok, nil)
	if !strings.Contains(out, `"save_exam"`) || !strings.Contains(out, `"title":["A exam","A exam, renamed"]`) || strings.Contains(out, `"B exam"`) {
		t.Fatalf("audit log: %s", out)
	}
	if strings.Contains(out, "@example.com") || !strings.Contains(out, "cand-") {
		t.Fatalf("not masked: %s", out)
	}
	e.fails("GET", p("/audit-log?search=a-mgr"), tok, nil, 403, "forbidden")
	e.fails("GET", p("/audit-log?from=yesterday"), tok, nil, 400, "invalid_argument")
	e.fails("GET", p("/audit-log?kind=nope"), tok, nil, 400, "invalid_argument")

	plain := e.token(core.PermAuditRead, core.PermPIIRead)
	out = e.ok("GET", p("/audit-log?entity=exam&search=a-mgr&from=2026-01-15&to=2026-01-15"), plain, nil)
	if !strings.Contains(out, "a-mgr@example.com") || strings.Contains(out, "10.1.2.3") {
		t.Fatalf("plain audit log: %s", out)
	}

	// Paging walks back with the cursor.
	r := e.req("GET", p("/audit-log?limit=1"), tok, nil)
	if r.code != 200 {
		t.Fatalf("page: %d %s", r.code, r.raw)
	}
	next, _ := r.body["data"].(map[string]any)["next"].(string)
	if next == "" {
		t.Fatalf("no next page: %s", r.raw)
	}
	e.ok("GET", p("/audit-log?limit=1&cursor="+url.QueryEscape(next)), tok, nil)
}
