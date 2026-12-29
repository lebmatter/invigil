package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/core"
)

var png = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR-test")

// provider is a fake chat completions API.
type provider struct {
	srv    *httptest.Server
	status int
	reply  string // message JSON
	raw    string // whole body, overrides reply
	last   chatRequest
	auth   string
	calls  int
}

func newProvider(t *testing.T) (*provider, *Client) {
	t.Helper()
	p := &provider{status: 200}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.calls++
		p.auth = r.Header.Get("Authorization")
		if r.URL.Path != "/chat/completions" || r.Method != http.MethodPost {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		p.last = chatRequest{}
		_ = json.Unmarshal(b, &p.last)
		w.WriteHeader(p.status)
		if p.raw != "" {
			io.WriteString(w, p.raw)
			return
		}
		io.WriteString(w, `{"choices":[{"message":`+p.reply+`}]}`)
	}))
	t.Cleanup(p.srv.Close)
	c, err := New(Config{APIKey: "test-key", BaseURL: p.srv.URL + "/", TextModel: "text-default", ImageModel: "image-default"})
	if err != nil {
		t.Fatal(err)
	}
	return p, c
}

func content(s string) string {
	b, _ := json.Marshal(map[string]string{"content": s})
	return string(b)
}

func code(err error) int { return core.ErrCode(err) }

func TestNew(t *testing.T) {
	c, err := New(Config{})
	if err != nil || c.cfg.BaseURL != DefaultBaseURL || c.Enabled() {
		t.Fatalf("defaults: %+v, %v", c, err)
	}
	var none *Client
	if none.Enabled() {
		t.Fatal("nil client reports enabled")
	}
	for _, bad := range []string{"http://api.example.com/v1", "ftp://localhost", "://", "not a url"} {
		if _, err := New(Config{BaseURL: bad}); err == nil {
			t.Errorf("base_url %q accepted", bad)
		}
	}
	for _, good := range []string{"https://api.example.com/v1", "http://localhost:8080", "http://127.0.0.1:1"} {
		if _, err := New(Config{BaseURL: good}); err != nil {
			t.Errorf("base_url %q rejected: %v", good, err)
		}
	}

	// Without a key nothing is sent.
	_, err = c.GenerateHelpText(context.Background(), "", HelpTextRequest{Question: "q"})
	if code(err) != 400 {
		t.Fatalf("disabled client: %v", err)
	}
	// With a key but no model, the request is refused before it is sent.
	p, cl := newProvider(t)
	cl.cfg.TextModel = ""
	_, err = cl.GenerateHelpText(context.Background(), " ", HelpTextRequest{Question: "q"})
	if code(err) != 400 || p.calls != 0 {
		t.Fatalf("no model: %v, calls=%d", err, p.calls)
	}
}

func TestGenerateQuestions(t *testing.T) {
	p, c := newProvider(t)
	ctx := context.Background()
	req := QuestionsRequest{Category: "Networking", Count: 2, Difficulty: "Medium", QuestionType: "Choices", Prompt: "TCP", Mark: 3}

	bad := map[string]func(*QuestionsRequest){
		"zero count":     func(r *QuestionsRequest) { r.Count = 0 },
		"too many":       func(r *QuestionsRequest) { r.Count = 21 },
		"bad difficulty": func(r *QuestionsRequest) { r.Difficulty = "Brutal" },
		"bad type":       func(r *QuestionsRequest) { r.QuestionType = "Essay" },
		"no input":       func(r *QuestionsRequest) { r.Prompt = "  " },
		"huge prompt":    func(r *QuestionsRequest) { r.Prompt = strings.Repeat("x", maxPromptChars+1) },
	}
	for name, mutate := range bad {
		r := req
		mutate(&r)
		if _, err := c.GenerateQuestions(ctx, "", r); code(err) != 400 {
			t.Errorf("%s: got %v, want a 400", name, err)
		}
	}
	if p.calls != 0 {
		t.Fatalf("invalid requests reached the provider %d times", p.calls)
	}

	arr := `[{"question":"What is TCP?","options":[{"text":"a","is_correct":true,"explanation":"e"},{"text":"b"},{"text":"c"},{"text":"d"},{"text":"extra"}],"category":"Injected","mark":99},{"question":"  "},{"question":"Second?","options":[{"text":"a","is_correct":true},{"text":"b"}]}]`
	for name, reply := range map[string]string{
		"plain":   arr,
		"fenced":  "Here you go:\n```json\n" + arr + "\n```",
		"wrapped": `{"questions":` + arr + `}`,
		"prose":   "Sure! " + arr + " Hope that helps.",
	} {
		p.reply = content(reply)
		qs, err := c.GenerateQuestions(ctx, "", req)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if len(qs) != 2 || qs[0].Question != "What is TCP?" || len(qs[0].Options) != 4 || !qs[0].Options[0].IsCorrect {
			t.Fatalf("%s: parsed %+v", name, qs)
		}
		// The request's own values win over whatever the model returned.
		if qs[0].Category != "Networking" || qs[0].Mark != 3 || qs[0].Type != "Choices" || qs[0].Difficulty != "Medium" {
			t.Fatalf("%s: metadata not overridden: %+v", name, qs[0])
		}
	}
	if p.auth != "Bearer test-key" || p.last.Model != "text-default" || len(p.last.Messages) != 2 {
		t.Fatalf("request: auth=%q model=%q", p.auth, p.last.Model)
	}
	if !strings.Contains(p.last.Messages[0].Content, `exactly 2 Medium difficulty questions of type "Choices"`) ||
		!strings.Contains(p.last.Messages[1].Content, "Topic/Instructions: TCP") {
		t.Fatalf("prompts: %q / %q", p.last.Messages[0].Content, p.last.Messages[1].Content)
	}

	// What the model writes is loaded into the editor as HTML: only safe
	// markup survives, and a question that was nothing but a payload goes.
	p.reply = content(`[{"question":"<b>Q</b><img src=x onerror=alert(1)>","explanation":"<script>alert(2)</script>why",` +
		`"options":[{"text":"a","is_correct":true,"explanation":"<a href=\"javascript:alert(3)\">e</a>"},{"text":"b"}]},` +
		`{"question":"<script>alert(4)</script>"}]`)
	qs, err := c.GenerateQuestions(ctx, "", req)
	if err != nil {
		t.Fatal(err)
	}
	if len(qs) != 1 || qs[0].Question != `<b>Q</b><img src="x">` || qs[0].Explanation != "why" ||
		strings.Contains(qs[0].Options[0].Explanation, "javascript") {
		t.Fatalf("not sanitised: %+v", qs)
	}

	// A chosen model overrides the default; file content is truncated.
	p.reply = content(`[{"question":"Explain","possible_answers":["a","b","c","d","e"],"explanation":"x"}]`)
	r := req
	r.QuestionType, r.Prompt, r.FileContent, r.Mark = "User Input", "", strings.Repeat("é", maxFileChars+500), 0
	qs, err = c.GenerateQuestions(ctx, "chosen-model", r)
	if err != nil {
		t.Fatal(err)
	}
	if p.last.Model != "chosen-model" || len(qs[0].PossibleAnswers) != 4 || qs[0].Mark != 1 {
		t.Fatalf("user input: model=%q %+v", p.last.Model, qs[0])
	}
	if n := strings.Count(p.last.Messages[1].Content, "é"); n != maxFileChars {
		t.Fatalf("file content sent with %d chars, want %d", n, maxFileChars)
	}
	if !strings.Contains(p.last.Messages[0].Content, "possible_answers") {
		t.Fatal("User Input prompt does not ask for possible_answers")
	}

	// More than the cap is trimmed.
	many := make([]map[string]string, 30)
	for i := range many {
		many[i] = map[string]string{"question": "q"}
	}
	b, _ := json.Marshal(many)
	p.reply = content(string(b))
	qs, _ = c.GenerateQuestions(ctx, "", req)
	if len(qs) != MaxQuestions {
		t.Fatalf("%d questions returned, cap is %d", len(qs), MaxQuestions)
	}

	for name, reply := range map[string]string{"garbage": "I cannot help with that.", "empty array": "[]", "only blanks": `[{"question":""}]`} {
		p.reply = content(reply)
		if _, err := c.GenerateQuestions(ctx, "", req); code(err) != 502 {
			t.Errorf("%s: got %v, want a 502", name, err)
		}
	}
}

func TestProviderErrors(t *testing.T) {
	p, c := newProvider(t)
	ctx := context.Background()
	req := HelpTextRequest{Question: "q"}

	for status, want := range map[int]string{401: "API key", 403: "API key", 429: "rate limiting", 500: "HTTP 500"} {
		p.status = status
		_, err := c.GenerateHelpText(ctx, "", req)
		if code(err) != 502 || !strings.Contains(err.Error(), want) {
			t.Errorf("status %d: %v", status, err)
		}
		// The key must never be echoed in an error.
		if strings.Contains(err.Error(), "test-key") {
			t.Errorf("status %d: error leaks the API key", status)
		}
	}
	p.status = 200
	for _, raw := range []string{"not json", `{"choices":[]}`} {
		p.raw = raw
		if _, err := c.GenerateHelpText(ctx, "", req); code(err) != 502 {
			t.Errorf("body %q: %v", raw, err)
		}
	}

	// An unreachable provider gives a generic message without the address.
	p.srv.Close()
	_, err := c.GenerateHelpText(ctx, "", req)
	if code(err) != 502 || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatalf("unreachable: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := c.GenerateHelpText(cancelled, "", req); code(err) != 502 {
		t.Fatalf("cancelled: %v", err)
	}
}

func TestGenerateHelpText(t *testing.T) {
	p, c := newProvider(t)
	ctx := context.Background()

	if _, err := c.GenerateHelpText(ctx, "", HelpTextRequest{Question: "q", TextSize: "huge"}); code(err) != 400 {
		t.Fatalf("bad size: %v", err)
	}
	if _, err := c.GenerateHelpText(ctx, "", HelpTextRequest{Question: " "}); code(err) != 400 {
		t.Fatalf("empty question: %v", err)
	}
	if _, err := c.GenerateHelpText(ctx, "", HelpTextRequest{Question: strings.Repeat("q", maxPromptChars+1)}); code(err) != 400 {
		t.Fatalf("long question: %v", err)
	}

	// Model output is HTML from an untrusted source: it is sanitised.
	p.reply = content("```html\n<p>TCP is <strong>reliable</strong>.</p><script>alert(1)</script><img src=x onerror=alert(2)>\n```")
	html, err := c.GenerateHelpText(ctx, "", HelpTextRequest{
		Question: "What is TCP?", Category: "Net", TextSize: "compact",
		Options: []Option{{Text: "Reliable", IsCorrect: true}, {Text: "Lossy"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, "<strong>reliable</strong>") || strings.Contains(html, "script") || strings.Contains(html, "onerror") || strings.Contains(html, "```") {
		t.Fatalf("help text = %q", html)
	}
	sys, user := p.last.Messages[0].Content, p.last.Messages[1].Content
	if !strings.Contains(sys, `category "Net"`) || !strings.Contains(sys, "under 150 words") {
		t.Fatalf("system prompt: %q", sys)
	}
	if !strings.Contains(user, "Option 1: Reliable (correct)") || !strings.Contains(user, "Option 2: Lossy") || strings.Contains(user, "Lossy (correct)") {
		t.Fatalf("user prompt: %q", user)
	}

	p.reply = content("<p>ok</p>")
	_, err = c.GenerateHelpText(ctx, "", HelpTextRequest{Question: "Explain", QuestionType: "User Input", PossibleAnswers: []string{"a", "b"}})
	if err != nil || !strings.Contains(p.last.Messages[1].Content, "Accepted answers: a, b") || !strings.Contains(p.last.Messages[0].Content, "250-350 words") {
		t.Fatalf("user input help: %v / %q", err, p.last.Messages[1].Content)
	}

	p.reply = content("<script>only</script>")
	if _, err := c.GenerateHelpText(ctx, "", HelpTextRequest{Question: "q"}); code(err) != 502 {
		t.Fatalf("empty after sanitising: %v", err)
	}
}

func TestGenerateImage(t *testing.T) {
	p, c := newProvider(t)
	ctx := context.Background()
	data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)

	if _, err := c.GenerateImage(ctx, "", "a router", "oil-painting"); code(err) != 400 {
		t.Fatalf("bad style: %v", err)
	}
	if _, err := c.GenerateImage(ctx, "", "  ", "cartoon"); code(err) != 400 {
		t.Fatalf("empty prompt: %v", err)
	}

	p.reply = `{"content":"","images":[{"image_url":{"url":"` + data + `"}}]}`
	img, err := c.GenerateImage(ctx, "", "a router", "cartoon")
	if err != nil || string(img) != string(png) {
		t.Fatalf("image: %v", err)
	}
	if p.last.Model != "image-default" || len(p.last.Modalities) != 1 || !strings.Contains(p.last.Messages[0].Content, "Cartoon illustration") {
		t.Fatalf("request: %+v", p.last)
	}

	// Image in a content part list.
	p.reply = `{"content":[{"type":"text","text":"here"},{"type":"image_url","image_url":{"url":"` + data + `"}}]}`
	if img, err = c.GenerateImage(ctx, "img-model", "x", "realistic"); err != nil || string(img) != string(png) || p.last.Model != "img-model" {
		t.Fatalf("content parts: %v", err)
	}

	// A link is never followed: the model must not choose what the server fetches.
	fetched := false
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fetched = true; w.Write(png) }))
	defer internal.Close()
	for name, reply := range map[string]string{
		"link in images":  `{"content":"","images":[{"image_url":{"url":"` + internal.URL + `/a.png"}}]}`,
		"link in content": content("See " + internal.URL + "/a.png"),
		"no image":        content("Sorry"),
		"not an image":    `{"content":"","images":[{"image_url":{"url":"data:image/png;base64,` + base64.StdEncoding.EncodeToString([]byte("<svg onload=x>")) + `"}}]}`,
		"bad base64":      `{"content":"","images":[{"image_url":{"url":"data:image/png;base64,@@@"}}]}`,
		"no comma":        `{"content":"","images":[{"image_url":{"url":"data:image/png"}}]}`,
	} {
		p.reply = reply
		if _, err := c.GenerateImage(ctx, "", "x", "cartoon"); code(err) != 502 {
			t.Errorf("%s: got %v, want a 502", name, err)
		}
	}
	if fetched {
		t.Fatal("the server fetched a URL supplied by the model")
	}
}
