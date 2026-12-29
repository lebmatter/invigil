// Package cache provides a small in-process TTL cache and a rate limiter.
// They replace the Redis keys exampro used for throttles and short-lived
// lookups. State is per process, so Invigil assumes a single instance.
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

type item struct {
	val any
	exp time.Time
}

// Cache is a goroutine-safe key/value store with per-key expiry.
type Cache struct {
	mu    sync.Mutex
	items map[string]item
	now   func() time.Time
}

// New returns an empty cache. now is the clock; pass nil for time.Now.
func New(now func() time.Time) *Cache {
	if now == nil {
		now = time.Now
	}
	return &Cache{items: map[string]item{}, now: now}
}

// Set stores val under key for ttl.
func (c *Cache) Set(key string, val any, ttl time.Duration) {
	c.mu.Lock()
	c.items[key] = item{val: val, exp: c.now().Add(ttl)}
	c.mu.Unlock()
}

// Get returns the value for key if it exists and has not expired.
func (c *Cache) Get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[key]
	if !ok {
		return nil, false
	}
	if !c.now().Before(it.exp) {
		delete(c.items, key)
		return nil, false
	}
	return it.val, true
}

// Delete removes key.
func (c *Cache) Delete(key string) {
	c.mu.Lock()
	delete(c.items, key)
	c.mu.Unlock()
}

// Prune drops every expired entry and returns how many were removed.
func (c *Cache) Prune() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n, now := 0, c.now()
	for k, it := range c.items {
		if !now.Before(it.exp) {
			delete(c.items, k)
			n++
		}
	}
	return n
}

// Len returns the number of stored entries, expired or not.
func (c *Cache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.items)
}

// Limiter is a fixed-window rate limiter keyed by an arbitrary string.
type Limiter struct {
	mu      sync.Mutex
	windows map[string]*window
	now     func() time.Time
}

type window struct {
	start  time.Time
	period time.Duration
	count  int
}

// maxKeyLen is the longest key kept as it is. Keys often carry what a
// client sent (an email address), so a longer one is stored as its hash:
// the limiter's memory does not grow with the size of a request.
const maxKeyLen = 128

func limKey(key string) string {
	if len(key) <= maxKeyLen {
		return key
	}
	sum := sha256.Sum256([]byte(key))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// NewLimiter returns a limiter. now is the clock; pass nil for time.Now.
func NewLimiter(now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{windows: map[string]*window{}, now: now}
}

// Allow reports whether another event for key fits within max events per
// period, and counts it if so.
func (l *Limiter) Allow(key string, max int, period time.Duration) bool {
	key = limKey(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.windows[key]
	if !ok || now.Sub(w.start) >= period {
		l.windows[key] = &window{start: now, period: period, count: 1}
		return max >= 1
	}
	if w.count >= max {
		return false
	}
	w.count++
	return true
}

// Take is Allow that also says how many events are left in the window and
// when it ends, for rate-limit headers.
func (l *Limiter) Take(key string, max int, period time.Duration) (ok bool, left int, reset time.Duration) {
	key = limKey(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, found := l.windows[key]
	if !found || now.Sub(w.start) >= period {
		w = &window{start: now, period: period}
		l.windows[key] = w
	}
	reset = period - now.Sub(w.start)
	if w.count >= max {
		return false, 0, reset
	}
	w.count++
	return true, max - w.count, reset
}

// Full reports whether key has used up max events in the current period,
// without counting one. It lets a caller count only some outcomes (failed
// attempts) with Allow and still refuse everything once the limit is hit.
func (l *Limiter) Full(key string, max int, period time.Duration) bool {
	key = limKey(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	w, ok := l.windows[key]
	return ok && l.now().Sub(w.start) < period && w.count >= max
}

// Reset forgets the window for key.
func (l *Limiter) Reset(key string) {
	key = limKey(key)
	l.mu.Lock()
	delete(l.windows, key)
	l.mu.Unlock()
}

// Prune drops windows whose period is over and returns how many were
// removed. Such a window counts for nothing: the next event starts anew.
func (l *Limiter) Prune() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, now := 0, l.now()
	for k, w := range l.windows {
		if now.Sub(w.start) >= w.period {
			delete(l.windows, k)
			n++
		}
	}
	return n
}

// Len returns the number of windows kept, over or not.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.windows)
}
