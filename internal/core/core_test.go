package core_test

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/internal/testutil"
)

var (
	tdb   *testutil.DB
	clock = testutil.NewClock(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	files *testutil.Uploads
	// gateway is the fake payment gateway of the current test.
	gateway *testutil.Gateway
)

// setup returns a Core over a clean database with the clock reset.
func setup(t *testing.T) *core.Core {
	t.Helper()
	if tdb == nil {
		tdb = testutil.NewDB(t)
	}
	tdb.Reset(t)
	clock.Set(time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC))
	files = testutil.NewUploads()
	events = &recorder{}
	bucket = testutil.NewMedia()
	gateway = testutil.NewGateway()
	return core.New(tdb.DB, tdb.Queries, core.Opt{
		Payments:   gateway,
		Notify:     events,
		Media:      bucket,
		Uploads:    files,
		RootURL:    "http://invigil.test",
		Now:        clock.Now,
		BcryptCost: bcrypt.MinCost,
		Typst:      typst,
	})
}

// typst is the typst program of the next Core that setup returns: the one
// testutil finds, unless a test changes it.
var typst = testutil.Typst()

// recorder is a core.Notifier that keeps what it was sent.
type recorder struct {
	mu    sync.Mutex
	sent  []string
	rooms []roomEvent
}

// roomEvent is one event sent to a topic.
type roomEvent struct {
	topic, event string
	data         any
}

var (
	events *recorder
	bucket *testutil.Media
)

func (r *recorder) Send(topic, event string, data any) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, fmt.Sprintf("%s %s", topic, event))
	r.rooms = append(r.rooms, roomEvent{topic, event, data})
	return 1
}

// room returns the events sent to a topic, in order.
func (r *recorder) room(topic string) []roomEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []roomEvent
	for _, e := range r.rooms {
		if e.topic == topic {
			out = append(out, e)
		}
	}
	return out
}

func (r *recorder) Publish(userID int64, event string, data any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, fmt.Sprintf("%d %s %v", userID, event, data))
}

// has reports whether an event containing every given part was sent.
func (r *recorder) has(parts ...string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
next:
	for _, s := range r.sent {
		for _, p := range parts {
			if !strings.Contains(s, p) {
				continue next
			}
		}
		return true
	}
	return false
}

func TestMain(m *testing.M) {
	code := m.Run()
	if tdb != nil {
		tdb.Close()
	}
	os.Exit(code)
}

// wantCode fails unless err is a core.Error with the given HTTP status.
func wantCode(t *testing.T, err error, code int) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected an error with code %d, got nil", code)
	}
	if got := core.ErrCode(err); got != code {
		t.Fatalf("error code = %d, want %d (err: %v)", got, code, err)
	}
}

func noErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestErrors(t *testing.T) {
	cases := []struct {
		err  error
		code int
	}{
		{core.Invalid("bad %s", "x"), 400},
		{core.NotFound("Exam"), 404},
		{core.Forbidden(""), 403},
		{core.Forbidden("no %s", "way"), 403},
		{core.Conflict("dup"), 409},
		{core.TooMany(), 429},
		{errors.New("boom"), 500},
	}
	for _, c := range cases {
		if got := core.ErrCode(c.err); got != c.code {
			t.Errorf("ErrCode(%v) = %d, want %d", c.err, got, c.code)
		}
	}
	if core.NotFound("Exam").Error() != "Exam not found" {
		t.Error("unexpected NotFound message")
	}
	if core.Forbidden("").Message == "" {
		t.Error("Forbidden has no default message")
	}
}

func TestNewID(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id := core.NewID(10)
		if len(id) != 10 {
			t.Fatalf("len(%q) != 10", id)
		}
		for _, r := range id {
			if !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9')) {
				t.Fatalf("unexpected character %q in id", r)
			}
		}
		if seen[id] {
			t.Fatalf("duplicate id %s", id)
		}
		seen[id] = true
	}
	if len(core.NewShortUUID()) != 8 {
		t.Fatal("short uuid is not 8 characters")
	}
	if a, b := core.NewToken(), core.NewToken(); a == b || len(a) < 40 {
		t.Fatal("tokens are not unique high-entropy values")
	}
	if core.HashToken("a") == core.HashToken("b") || len(core.HashToken("a")) != 64 {
		t.Fatal("HashToken is not a SHA-256 hex digest")
	}
}

func TestCoreAccessors(t *testing.T) {
	c := setup(t)
	if c.RootURL() != "http://invigil.test" {
		t.Error("RootURL not returned")
	}
	if !c.Now().Equal(clock.Now()) {
		t.Error("Now does not use the configured clock")
	}
	if c.Limiter() == nil {
		t.Error("nil limiter")
	}
	if core.New(tdb.DB, tdb.Queries, core.Opt{}).Now().IsZero() {
		t.Error("default clock not set")
	}
}
