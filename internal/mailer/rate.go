package mailer

import (
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"strconv"
	"sync"
	"time"
)

// Sending rate. Every provider limits how fast mail may go out; sent faster,
// mail is refused, and a refused mail used up one of its tries. So the
// mailer spaces mails out to a rate per minute, and a refusal that says
// "slow down" (Throttled) puts the mail back without counting it as a try,
// and pauses sending for a while.

// Default rates, in mails a minute, for each adapter: under what each
// provider allows a single sender, so a bulk send is not refused.
const (
	// DefaultSMTPRate stays under Amazon SES's default 14 a second and
	// what most relays allow.
	DefaultSMTPRate = 300
	// DefaultGmailRate keeps under the Gmail API's per-user rate.
	DefaultGmailRate = 60
	// DefaultMicrosoftRate is Exchange Online's 30 messages a minute per
	// mailbox.
	DefaultMicrosoftRate = 30
)

// MinRate and MaxRate bound the rate setting. At the slowest a claimed
// batch (batchSize) is sent in two minutes, well inside its lease.
const (
	MinRate = 10
	MaxRate = 6000
)

// DefaultRate is the rate of an adapter when none is set.
func DefaultRate(adapter string) int {
	switch adapter {
	case AdapterGmail:
		return DefaultGmailRate
	case AdapterMicrosoft:
		return DefaultMicrosoftRate
	default:
		return DefaultSMTPRate
	}
}

// Rate is the sending rate in effect for c.
func (c EmailConfig) Rate() int {
	if c.RatePerMinute > 0 {
		return c.RatePerMinute
	}
	return DefaultRate(c.Adapter)
}

// Throttled is a refusal that asks the sender to slow down: SMTP's 421 and
// 45x replies, HTTP 429. The mail is tried again after Wait, without
// counting as a failed try.
type Throttled struct {
	Wait time.Duration
	Err  error
}

func (t *Throttled) Error() string { return "throttled: " + t.Err.Error() }
func (t *Throttled) Unwrap() error { return t.Err }

// throttleWait is how long a throttled mail waits when the provider does
// not say, and maxPause the longest the sending pauses for one refusal: a
// longer Retry-After holds back only that mail.
const (
	throttleWait = time.Minute
	maxPause     = 2 * time.Minute
)

// AsThrottled reports whether err asks to slow down, and for how long.
func AsThrottled(err error) (time.Duration, bool) {
	var t *Throttled
	if errors.As(err, &t) {
		if t.Wait <= 0 {
			return throttleWait, true
		}
		return t.Wait, true
	}
	return 0, false
}

// smtpThrottled marks the SMTP replies that mean "not now": 421 (service
// busy, often a rate limit), 450, 451 and 452 (try again later).
func smtpThrottled(err error) error {
	var te *textproto.Error
	if errors.As(err, &te) {
		switch te.Code {
		case 421, 450, 451, 452:
			return &Throttled{Err: err}
		}
	}
	return err
}

// httpThrottled is the error for an API answer with status code: a 429 is
// Throttled, waiting what its Retry-After says.
func httpThrottled(api string, res *http.Response) error {
	err := fmt.Errorf("%s answered %d", api, res.StatusCode)
	if res.StatusCode != http.StatusTooManyRequests {
		return err
	}
	return &Throttled{Wait: retryAfter(res.Header.Get("Retry-After")), Err: err}
}

// retryAfter reads a Retry-After header: seconds, or an HTTP date.
func retryAfter(v string) time.Duration {
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// pacer spaces sends out to a rate. Each send takes the next free slot, so
// the workers together keep to the rate however many there are.
type pacer struct {
	mu   sync.Mutex
	gap  time.Duration
	next time.Time
	now  func() time.Time
}

func newPacer(perMinute int) *pacer {
	p := &pacer{now: time.Now}
	p.setRate(perMinute)
	return p
}

// setRate changes the rate; 0 sends without waiting.
func (p *pacer) setRate(perMinute int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.gap = 0
	if perMinute > 0 {
		p.gap = time.Minute / time.Duration(perMinute)
	}
}

// slot returns how long to wait before the next send, and books it.
func (p *pacer) slot() time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	if p.next.Before(now) {
		p.next = now
	}
	at := p.next
	p.next = p.next.Add(p.gap)
	return at.Sub(now)
}

// pause holds every send back for d (at most maxPause), after a refusal.
func (p *pacer) pause(d time.Duration) {
	d = min(d, maxPause)
	p.mu.Lock()
	defer p.mu.Unlock()
	if until := p.now().Add(d); until.After(p.next) {
		p.next = until
	}
}
