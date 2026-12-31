package mailer

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"sync"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

func TestDefaultRates(t *testing.T) {
	for adapter, want := range map[string]int{AdapterSMTP: 300, "": 300, AdapterGmail: 60, AdapterMicrosoft: 30} {
		if got := (EmailConfig{Adapter: adapter}).Rate(); got != want {
			t.Errorf("%q: %d, want %d", adapter, got, want)
		}
	}
	if got := (EmailConfig{Adapter: AdapterMicrosoft, RatePerMinute: 25}).Rate(); got != 25 {
		t.Errorf("set rate: %d", got)
	}
	for _, r := range []int{MinRate - 1, MaxRate + 1, -5} {
		if err := (EmailConfig{RatePerMinute: r}).Validate(); err == nil {
			t.Errorf("rate %d was taken", r)
		}
	}
	if err := (EmailConfig{RatePerMinute: MinRate}).Validate(); err != nil {
		t.Errorf("rate %d: %v", MinRate, err)
	}
}

// The pacer books one slot a gap apart, however many ask at once, and a
// pause holds every slot back.
func TestPacer(t *testing.T) {
	now := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	p := newPacer(60) // one a second
	p.now = func() time.Time { return now }
	for i, want := range []time.Duration{0, time.Second, 2 * time.Second} {
		if got := p.slot(); got != want {
			t.Fatalf("slot %d: %v, want %v", i, got, want)
		}
	}
	// Time catches up: the next slot is free again.
	now = now.Add(10 * time.Second)
	if got := p.slot(); got != 0 {
		t.Fatalf("after a quiet spell: %v", got)
	}
	p.pause(10 * time.Minute) // capped
	if got := p.slot(); got != maxPause {
		t.Fatalf("after a pause: %v, want %v", got, maxPause)
	}
	p.setRate(0)
	now = now.Add(time.Hour)
	if p.slot() != 0 || p.slot() != 0 {
		t.Fatal("no rate still waited")
	}
}

func TestThrottledErrors(t *testing.T) {
	for code, want := range map[int]bool{421: true, 450: true, 451: true, 452: true, 550: false, 554: false} {
		err := smtpThrottled(fmt.Errorf("send: %w", &textproto.Error{Code: code, Msg: "x"}))
		if _, ok := AsThrottled(err); ok != want {
			t.Errorf("smtp %d throttled = %v", code, ok)
		}
	}
	if _, ok := AsThrottled(smtpThrottled(errors.New("dial: refused"))); ok {
		t.Error("a network error was taken for throttling")
	}
	res := &http.Response{StatusCode: 429, Header: http.Header{"Retry-After": {"7"}}}
	if wait, ok := AsThrottled(httpThrottled("api", res)); !ok || wait != 7*time.Second {
		t.Errorf("429 with Retry-After: %v %v", wait, ok)
	}
	res = &http.Response{StatusCode: 429, Header: http.Header{}}
	if wait, ok := AsThrottled(httpThrottled("api", res)); !ok || wait != throttleWait {
		t.Errorf("429 without Retry-After: %v %v", wait, ok)
	}
	if _, ok := AsThrottled(httpThrottled("api", &http.Response{StatusCode: 500, Header: http.Header{}})); ok {
		t.Error("a 500 was taken for throttling")
	}
}

// Microsoft Graph's 429 and Gmail's 403 rate limit come back as Throttled;
// a daily limit does not.
func TestAdaptersThrottle(t *testing.T) {
	var status int
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/token" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"access_token":"t","token_type":"Bearer","expires_in":3600}`)
			return
		}
		w.Header().Set("Retry-After", "3")
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	defer srv.Close()
	m := models.OutboxMail{ID: 1, Recipient: "a@example.com", Subject: "s", Body: "b"}

	ms, err := NewMicrosoft(MicrosoftConfig{TenantID: "t", ClientID: "c", ClientSecret: "s", From: "f@example.com",
		TokenURL: srv.URL + "/token", APIURL: srv.URL + "/send"})
	if err != nil {
		t.Fatal(err)
	}
	status = 429
	if wait, ok := AsThrottled(ms.Send(m)); !ok || wait != 3*time.Second {
		t.Fatalf("graph 429: %v %v", wait, ok)
	}

	gm, err := NewGmail(GmailConfig{ClientID: "c", ClientSecret: "s", RefreshToken: "r", From: "f@example.com",
		TokenURL: srv.URL + "/token", APIURL: srv.URL + "/send"})
	if err != nil {
		t.Fatal(err)
	}
	status, body = 403, `{"error":{"errors":[{"reason":"userRateLimitExceeded"}]}}`
	if _, ok := AsThrottled(gm.Send(m)); !ok {
		t.Fatal("gmail rate limit was not throttling")
	}
	body = `{"error":{"errors":[{"reason":"dailyLimitExceeded"}]}}`
	if err := gm.Send(m); err == nil {
		t.Fatal("gmail daily limit sent")
	} else if _, ok := AsThrottled(err); ok {
		t.Fatal("a daily limit was taken for throttling")
	}
}

// throttleSender refuses the first mail it is given with a request to slow
// down, and takes the rest.
type throttleSender struct {
	mu    sync.Mutex
	calls int
}

func (s *throttleSender) Send(m models.OutboxMail) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if m.ID == 2 {
		return &Throttled{Wait: 30 * time.Second, Err: errors.New("421 slow down")}
	}
	return nil
}

// A throttled mail is put back, not finished; the others are sent.
func TestFlushDefersThrottled(t *testing.T) {
	ob := &fakeOutbox{}
	for i := 1; i <= 5; i++ {
		ob.mails = append(ob.mails, models.OutboxMail{ID: int64(i), Recipient: "ok@example.com"})
	}
	var buf bytes.Buffer
	if n := Flush(context.Background(), ob, &throttleSender{}, log.New(&buf, "", 0)); n != 4 {
		t.Fatalf("sent %d, want 4", n)
	}
	if _, done := ob.finished[2]; done || ob.deferred[2] != 30*time.Second || len(ob.finished) != 4 {
		t.Fatalf("finished %v, deferred %v", ob.finished, ob.deferred)
	}
}

// The switch keeps to its rate, and a throttled send pauses it.
func TestSwitchPaces(t *testing.T) {
	sw := NewSwitch(&recSender{})
	sw.pace.setRate(6000) // one every 10ms
	start := time.Now()
	for i := 0; i < 6; i++ {
		if err := sw.Send(models.OutboxMail{Recipient: "a@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 45*time.Millisecond {
		t.Fatalf("6 sends at 6000 a minute took %v", d)
	}
	// A log or discard sender is not paced.
	if NewSwitch(DiscardSender{}).pace.gap != 0 {
		t.Fatal("the discard sender is paced")
	}
	if NewSwitch(&recSender{}).pace.gap != time.Minute/DefaultSMTPRate {
		t.Fatal("a config file sender is not paced at the SMTP default")
	}
	// Configuring a provider takes its rate, or the one set; none, no pacing.
	cs := NewSwitch(&recSender{})
	gmail := GmailConfig{ClientID: "c", ClientSecret: "s", RefreshToken: "r", From: "f@example.com"}
	if err := cs.Configure(EmailConfig{Adapter: AdapterGmail, Gmail: gmail}, nil); err != nil || cs.pace.gap != time.Minute/DefaultGmailRate {
		t.Fatalf("gmail rate: %v %v", cs.pace.gap, err)
	}
	if err := cs.Configure(EmailConfig{Adapter: AdapterGmail, Gmail: gmail, RatePerMinute: 20}, nil); err != nil || cs.pace.gap != 3*time.Second {
		t.Fatalf("set rate: %v %v", cs.pace.gap, err)
	}
	if err := cs.Configure(EmailConfig{Adapter: AdapterSMTP}, nil); err != nil || cs.pace.gap != 0 {
		t.Fatalf("unconfigured: %v %v", cs.pace.gap, err)
	}
	th := NewSwitch(&throttleSender{})
	th.pace.setRate(0)
	if err := th.Send(models.OutboxMail{ID: 2}); err == nil {
		t.Fatal("throttled send succeeded")
	}
	if wait := th.pace.slot(); wait < 29*time.Second {
		t.Fatalf("a throttled send did not pause the switch: %v", wait)
	}
}
