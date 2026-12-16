package jobs

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeSweeper has a backlog of due submissions and closes up to limit per call.
type fakeSweeper struct {
	mu      sync.Mutex
	backlog int
	calls   int
	failAt  int // fail on this call number (1-based); 0 never
}

func (f *fakeSweeper) Sweep(limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failAt == f.calls {
		return 0, errors.New("database is down")
	}
	n := min(limit, f.backlog)
	f.backlog -= n
	return n, nil
}

func (f *fakeSweeper) state() (backlog, calls int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.backlog, f.calls
}

func TestSweepOnce(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)

	// A backlog larger than one batch is drained in one go.
	f := &fakeSweeper{backlog: 2*sweepBatch + 5}
	if n := SweepOnce(f, lo); n != 2*sweepBatch+5 {
		t.Fatalf("closed %d", n)
	}
	if _, calls := f.state(); calls != 3 {
		t.Fatalf("%d passes, want 3", calls)
	}
	// Nothing due: one cheap pass.
	f = &fakeSweeper{}
	if n := SweepOnce(f, lo); n != 0 || f.calls != 1 {
		t.Fatalf("closed %d in %d passes", n, f.calls)
	}
	// An error stops the pass, is logged, and what was done still counts.
	f = &fakeSweeper{backlog: 3 * sweepBatch, failAt: 2}
	if n := SweepOnce(f, lo); n != sweepBatch {
		t.Fatalf("closed %d before the error", n)
	}
	if !strings.Contains(buf.String(), "database is down") {
		t.Fatalf("error not logged: %q", buf.String())
	}
}

func TestRunSweeper(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&syncWriter{w: &buf}, "", 0)
	f := &fakeSweeper{backlog: 3}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		RunSweeper(ctx, f, 5*time.Millisecond, lo)
		close(done)
	}()

	// It sweeps at once on start, then keeps going on the interval.
	deadline := time.After(2 * time.Second)
	for {
		if _, calls := f.state(); calls >= 3 {
			break
		}
		select {
		case <-deadline:
			t.Fatal("sweeper did not keep running")
		case <-time.After(2 * time.Millisecond):
		}
	}
	if backlog, _ := f.state(); backlog != 0 {
		t.Fatalf("backlog left: %d", backlog)
	}

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("sweeper did not stop when cancelled")
	}
}

type syncWriter struct {
	mu sync.Mutex
	w  *bytes.Buffer
}

func (s *syncWriter) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.w.Write(p)
}
