package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"os/signal"
	"sort"
	"strings"
	"sync"
	"time"
)

// stats collects request timings per endpoint.
type stats struct {
	mu   sync.Mutex
	took map[string][]time.Duration
	errs map[string]int
	// first keeps one error message per endpoint, to explain a failure.
	first map[string]string
}

func newStats() *stats {
	return &stats{took: map[string][]time.Duration{}, errs: map[string]int{}, first: map[string]string{}}
}

func (s *stats) add(name string, d time.Duration, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.took[name] = append(s.took[name], d)
	if err != nil {
		s.errs[name]++
		if _, ok := s.first[name]; !ok {
			s.first[name] = err.Error()
		}
	}
}

func pct(sorted []time.Duration, p float64) time.Duration {
	if len(sorted) == 0 {
		return 0
	}
	return sorted[min(len(sorted)-1, int(float64(len(sorted))*p))]
}

// report prints the table and returns the total requests and errors.
func (s *stats) report(w io.Writer, elapsed time.Duration) (total, failed int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	names := make([]string, 0, len(s.took))
	for n := range s.took {
		names = append(names, n)
	}
	sort.Strings(names)
	ms := func(d time.Duration) string { return fmt.Sprintf("%.0f", float64(d)/float64(time.Millisecond)) }
	fmt.Fprintf(w, "\n%-38s %8s %7s %8s %8s %8s %8s\n", "endpoint", "requests", "errors", "p50 ms", "p95 ms", "p99 ms", "max ms")
	for _, n := range names {
		d := s.took[n]
		sort.Slice(d, func(i, j int) bool { return d[i] < d[j] })
		fmt.Fprintf(w, "%-38s %8d %7d %8s %8s %8s %8s\n", n, len(d), s.errs[n], ms(pct(d, 0.50)), ms(pct(d, 0.95)), ms(pct(d, 0.99)), ms(d[len(d)-1]))
		total += len(d)
		failed += s.errs[n]
	}
	fmt.Fprintf(w, "\n%d requests in %s (%.1f/s), %d errors\n", total, elapsed.Round(time.Second), float64(total)/elapsed.Seconds(), failed)
	for _, n := range names {
		if msg, ok := s.first[n]; ok {
			fmt.Fprintf(w, "  first error on %s: %s\n", n, msg)
		}
	}
	return total, failed
}

// candidate is one simulated browser.
type candidate struct {
	base       string
	email      string
	submission string
	cl         *http.Client
	st         *stats
}

func (c *candidate) csrf() string {
	u, _ := url.Parse(c.base)
	for _, ck := range c.cl.Jar.Cookies(u) {
		if ck.Name == "invigil_csrf" {
			return ck.Value
		}
	}
	return ""
}

// call makes one API call and returns the "message" of the reply.
func (c *candidate) call(ctx context.Context, name, path string, body any) (json.RawMessage, error) {
	var rd io.Reader
	method := http.MethodGet
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd, method = bytes.NewReader(raw), http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rd)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-CSRF-Token", c.csrf())
	}
	start := time.Now()
	res, err := c.cl.Do(req)
	var raw []byte
	if err == nil {
		raw, _ = io.ReadAll(io.LimitReader(res.Body, 1<<20))
		res.Body.Close()
		if res.StatusCode != http.StatusOK {
			err = fmt.Errorf("status %d: %.120s", res.StatusCode, raw)
		}
	}
	if ctx.Err() != nil {
		// Interrupted, not a failure of the server.
		return nil, ctx.Err()
	}
	c.st.add(name, time.Since(start), err)
	if err != nil {
		return nil, err
	}
	var env struct {
		Message json.RawMessage `json:"message"`
	}
	_ = json.Unmarshal(raw, &env)
	return env.Message, nil
}

func (c *candidate) sub(ctx context.Context, fn string, extra map[string]any) (json.RawMessage, error) {
	body := map[string]any{"exam_submission": c.submission}
	for k, v := range extra {
		body[k] = v
	}
	return c.call(ctx, "submission."+fn, "/api/submission/"+fn, body)
}

func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}

type pace struct {
	sitFor            time.Duration
	thinkMin, thinkTo time.Duration
	track             time.Duration
}

// sit takes the exam: sign in, start, then answer questions and post
// tracking figures until the time is up, and end.
func (c *candidate) sit(ctx context.Context, pw string, p pace) {
	// The first request picks up the CSRF cookie.
	if _, err := c.call(ctx, "ping", "/api/ping", nil); err != nil {
		return
	}
	if _, err := c.call(ctx, "auth.login", "/api/auth/login", map[string]string{"email": c.email, "password": pw}); err != nil {
		return
	}
	if _, err := c.sub(ctx, "start_exam", nil); err != nil {
		return
	}
	total := 1
	if raw, err := c.sub(ctx, "exam_overview", nil); err == nil {
		var ov struct {
			TotalQuestions int `json:"total_questions"`
		}
		if json.Unmarshal(raw, &ov) == nil && ov.TotalQuestions > 0 {
			total = ov.TotalQuestions
		}
	}

	deadline := time.Now().Add(p.sitFor)
	nextTrack := time.Now().Add(p.track)
	for qsno := 1; time.Now().Before(deadline); qsno = qsno%total + 1 {
		raw, err := c.sub(ctx, "get_question", map[string]any{"qsno": qsno})
		if err != nil {
			if !sleep(ctx, time.Second) {
				return
			}
			continue
		}
		var q struct {
			Name string `json:"name"`
		}
		_ = json.Unmarshal(raw, &q)

		think := p.thinkMin + time.Duration(rand.Int64N(int64(p.thinkTo-p.thinkMin)+1))
		if !sleep(ctx, think) {
			return
		}
		if q.Name != "" {
			c.sub(ctx, "submit_question_response", map[string]any{
				"qs_name": q.Name, "qs_no": qsno, "answer": fmt.Sprint(1 + rand.IntN(4)), "markdflater": 0})
		}
		if p.track > 0 && time.Now().After(nextTrack) {
			nextTrack = time.Now().Add(p.track)
			c.call(ctx, "submission.post_tracking_info", "/api/submission/post_tracking_info", map[string]any{"info": map[string]any{
				"exam_submission": c.submission, "faceCountChanges": rand.IntN(2), "totalAwayTime": rand.Float64() * 2,
				"totalDistractedTime": rand.Float64() * 2, "retinaLocations": []any{}}})
		}
	}
	c.sub(ctx, "end_exam", nil)
}

func readCandidates(path string) ([][2]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("%w (run 'loadtest seed' first)", err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, err
	}
	var out [][2]string
	for i, r := range rows {
		if i == 0 || len(r) < 2 {
			continue
		}
		out = append(out, [2]string{r[0], r[1]})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%s lists no candidates", path)
	}
	return out, nil
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	base := fs.String("url", "http://127.0.0.1:9000", "base URL of the Invigil under test")
	file := fs.String("candidates-file", "loadtest/candidates.csv", "candidate list written by 'seed'")
	users := fs.Int("users", 0, "candidates to simulate (0 = all in the file)")
	ramp := fs.Duration("ramp", 30*time.Second, "time over which the candidates sign in")
	sitFor := fs.Duration("sit", 2*time.Minute, "how long each candidate stays in the exam")
	thinkMin := fs.Duration("think-min", 5*time.Second, "shortest pause before answering a question")
	thinkMax := fs.Duration("think-max", 20*time.Second, "longest pause before answering a question")
	track := fs.Duration("tracking", 15*time.Second, "interval between tracking posts (0 = none)")
	fs.Parse(args)

	pw, err := password()
	if err != nil {
		return err
	}
	u, err := url.Parse(*base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("--url must be an http(s) URL")
	}
	if *thinkMax < *thinkMin || *thinkMin < 0 || *sitFor <= 0 || *ramp < 0 {
		return fmt.Errorf("check --think-min, --think-max, --sit and --ramp")
	}
	list, err := readCandidates(*file)
	if err != nil {
		return err
	}
	if *users > 0 && *users < len(list) {
		list = list[:*users]
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// One connection pool for everyone, a cookie jar each. TLS certificates
	// are verified as usual.
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns, tr.MaxIdleConnsPerHost, tr.MaxConnsPerHost = len(list), len(list), 0

	st := newStats()
	p := pace{sitFor: *sitFor, thinkMin: *thinkMin, thinkTo: *thinkMax, track: *track}
	fmt.Printf("%d candidates against %s: signing in over %s, sitting for %s each\n", len(list), strings.TrimRight(*base, "/"), *ramp, *sitFor)
	began := time.Now()
	var wg sync.WaitGroup
	for i, row := range list {
		jar, _ := cookiejar.New(nil)
		c := &candidate{base: strings.TrimRight(*base, "/"), email: row[0], submission: row[1], st: st,
			cl: &http.Client{Transport: tr, Jar: jar, Timeout: 30 * time.Second}}
		delay := time.Duration(0)
		if len(list) > 1 {
			delay = *ramp * time.Duration(i) / time.Duration(len(list))
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if sleep(ctx, delay) {
				c.sit(ctx, pw, p)
			}
		}()
	}
	wg.Wait()

	_, failed := st.report(os.Stdout, time.Since(began))
	if failed > 0 {
		return fmt.Errorf("%d requests failed", failed)
	}
	return nil
}
