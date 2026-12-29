package cache

import (
	"strings"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }

func TestCacheSetGetExpire(t *testing.T) {
	ck := &clock{t: time.Unix(1000, 0)}
	c := New(ck.now)

	if _, ok := c.Get("a"); ok {
		t.Fatal("empty cache returned a value")
	}
	c.Set("a", 42, 10*time.Second)
	if v, ok := c.Get("a"); !ok || v.(int) != 42 {
		t.Fatalf("got %v %v, want 42 true", v, ok)
	}
	ck.advance(9 * time.Second)
	if _, ok := c.Get("a"); !ok {
		t.Fatal("value expired early")
	}
	ck.advance(time.Second)
	if _, ok := c.Get("a"); ok {
		t.Fatal("value did not expire at its TTL")
	}
	if c.Len() != 0 {
		t.Fatalf("expired entry not removed on Get, len=%d", c.Len())
	}
}

func TestCacheDeleteAndPrune(t *testing.T) {
	ck := &clock{t: time.Unix(1000, 0)}
	c := New(ck.now)
	c.Set("short", 1, time.Second)
	c.Set("long", 2, time.Hour)
	c.Set("gone", 3, time.Hour)
	c.Delete("gone")
	if _, ok := c.Get("gone"); ok {
		t.Fatal("deleted key still present")
	}
	ck.advance(2 * time.Second)
	if n := c.Prune(); n != 1 {
		t.Fatalf("pruned %d, want 1", n)
	}
	if c.Len() != 1 {
		t.Fatalf("len=%d, want 1", c.Len())
	}
}

func TestCacheDefaultClock(t *testing.T) {
	c := New(nil)
	c.Set("k", "v", time.Minute)
	if v, ok := c.Get("k"); !ok || v.(string) != "v" {
		t.Fatal("default clock cache failed")
	}
}

func TestLimiter(t *testing.T) {
	ck := &clock{t: time.Unix(1000, 0)}
	l := NewLimiter(ck.now)

	for i := 0; i < 3; i++ {
		if !l.Allow("k", 3, time.Minute) {
			t.Fatalf("event %d rejected within limit", i+1)
		}
	}
	if l.Allow("k", 3, time.Minute) {
		t.Fatal("4th event allowed over a limit of 3")
	}
	if !l.Allow("other", 3, time.Minute) {
		t.Fatal("a different key shared the window")
	}
	ck.advance(time.Minute)
	if !l.Allow("k", 3, time.Minute) {
		t.Fatal("window did not reset after the period")
	}
	l.Reset("k")
	for i := 0; i < 3; i++ {
		if !l.Allow("k", 3, time.Minute) {
			t.Fatal("reset did not clear the window")
		}
	}
	if l.Allow("zero", 0, time.Minute) {
		t.Fatal("a limit of zero allowed an event")
	}

	// Full looks without counting.
	if l.Full("f", 2, time.Minute) {
		t.Fatal("an unused key is full")
	}
	l.Allow("f", 2, time.Minute)
	if l.Full("f", 2, time.Minute) || l.Full("f", 2, time.Minute) {
		t.Fatal("full after one event of two, or looking counted")
	}
	l.Allow("f", 2, time.Minute)
	if !l.Full("f", 2, time.Minute) {
		t.Fatal("not full after two events of two")
	}
	ck.advance(time.Minute)
	if l.Full("f", 2, time.Minute) {
		t.Fatal("still full after the period")
	}
}

func TestLimiterPrune(t *testing.T) {
	ck := &clock{t: time.Unix(1000, 0)}
	l := NewLimiter(ck.now)
	l.Allow("old", 1, time.Minute)
	l.Allow("long", 1, time.Hour)
	ck.advance(10 * time.Minute)
	l.Allow("new", 1, time.Minute)
	// Each window goes when its own period is over.
	if n := l.Prune(); n != 1 || l.Len() != 2 {
		t.Fatalf("pruned %d, kept %d; want 1 and 2", n, l.Len())
	}
	if l.Allow("long", 1, time.Hour) {
		t.Fatal("pruning lost a window still running")
	}
	if NewLimiter(nil) == nil {
		t.Fatal("nil limiter")
	}
}

func TestLimiterTake(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	l := NewLimiter(func() time.Time { return now })
	for i := 2; i >= 0; i-- {
		ok, left, reset := l.Take("k", 3, time.Minute)
		if !ok || left != i || reset != time.Minute {
			t.Fatalf("take: %v %d %v", ok, left, reset)
		}
	}
	now = now.Add(20 * time.Second)
	if ok, left, reset := l.Take("k", 3, time.Minute); ok || left != 0 || reset != 40*time.Second {
		t.Fatalf("over: %v %d %v", ok, left, reset)
	}
	now = now.Add(40 * time.Second)
	if ok, left, _ := l.Take("k", 3, time.Minute); !ok || left != 2 {
		t.Fatalf("next window: %v %d", ok, left)
	}
}

func TestLimiterLongKeys(t *testing.T) {
	l := NewLimiter(nil)
	big := strings.Repeat("a", 1<<20)
	if !l.Allow(big, 1, time.Minute) || l.Allow(big, 1, time.Minute) || !l.Full(big, 1, time.Minute) {
		t.Fatal("a long key is not limited like a short one")
	}
	// Kept as a hash, not as the megabyte it came as.
	for k := range l.windows {
		if len(k) > 2*maxKeyLen {
			t.Fatalf("stored a key of %d bytes", len(k))
		}
	}
	if !l.Allow(big+"b", 1, time.Minute) {
		t.Fatal("two long keys share a window")
	}
	l.Reset(big)
	if l.Full(big, 1, time.Minute) {
		t.Fatal("reset missed the long key")
	}
}
