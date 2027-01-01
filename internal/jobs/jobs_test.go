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
	// skipped makes every call also report a paper it could not close,
	// alongside the ones it did.
	skipped bool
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
	if f.skipped {
		return n, errors.New("1 submission(s) could not be closed")
	}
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
	// A paper that will not close is logged, but full batches go on: the
	// rest of the backlog is not left for later passes.
	buf.Reset()
	f = &fakeSweeper{backlog: 2*sweepBatch + 5, skipped: true}
	if n := SweepOnce(f, lo); n != 2*sweepBatch+5 {
		t.Fatalf("closed %d with a skipped paper, want the whole backlog", n)
	}
	if !strings.Contains(buf.String(), "could not be closed") {
		t.Fatalf("skipped paper not logged: %q", buf.String())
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

// fakeImporter has a queue of imports and runs one per call.
type fakeImporter struct {
	mu     sync.Mutex
	queued int
	ran    int
	err    error
}

func (f *fakeImporter) RunNextUserImport(context.Context, func(string, ...any)) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	if f.queued == 0 {
		return false, nil
	}
	f.queued--
	f.ran++
	return true, nil
}

func (f *fakeImporter) add(n int) {
	f.mu.Lock()
	f.queued += n
	f.mu.Unlock()
}

func (f *fakeImporter) done() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ran
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestRunImports(t *testing.T) {
	var buf syncBuffer
	lo := log.New(&buf, "", 0)
	f := &fakeImporter{queued: 2}
	wake := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		// The timed pass is far off: only wake-ups bring more work.
		RunImports(ctx, f, wake, time.Hour, lo)
		close(done)
	}()

	// Everything queued at the start is run, one after the other.
	waitFor(t, "the backlog", func() bool { return f.done() == 2 })
	// A wake-up runs what was queued since.
	f.add(1)
	wake <- struct{}{}
	waitFor(t, "the woken run", func() bool { return f.done() == 3 })

	// An error is logged and the worker lives on.
	f.mu.Lock()
	f.err = errors.New("database is down")
	f.mu.Unlock()
	wake <- struct{}{}
	waitFor(t, "the error", func() bool { return strings.Contains(buf.String(), "database is down") })
	f.mu.Lock()
	f.err, f.queued = nil, 1
	f.mu.Unlock()
	wake <- struct{}{}
	waitFor(t, "the run after the error", func() bool { return f.done() == 4 })

	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunImports did not stop after cancel")
	}
}

// The timed pass finds imports nobody woke the worker for.
func TestRunImportsPolls(t *testing.T) {
	f := &fakeImporter{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go RunImports(ctx, f, nil, 5*time.Millisecond, log.New(&syncBuffer{}, "", 0))
	time.Sleep(15 * time.Millisecond)
	f.add(1)
	waitFor(t, "the polled run", func() bool { return f.done() == 1 })
}

// syncBuffer is a log sink that can be read while it is written to.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

type fakePurger struct {
	mu      sync.Mutex
	backlog int
	calls   int
	fail    bool
	// The outbox's, apart from the recordings'.
	outbox, outboxCalls int
	outboxFail          bool
}

func (f *fakePurger) PurgeOutbox(limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outboxCalls++
	if f.outboxFail {
		return 0, errors.New("database down")
	}
	n := min(limit, f.outbox)
	f.outbox -= n
	return n, nil
}

func (f *fakePurger) PurgeRecordings(_ context.Context, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.fail {
		return 0, errors.New("bucket down")
	}
	n := min(limit, f.backlog)
	f.backlog -= n
	return n, nil
}

func TestPurgeOnce(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)
	f := &fakePurger{backlog: 2*purgeBatch + 5}
	if n := PurgeOnce(context.Background(), f, lo); n != 2*purgeBatch+5 || f.calls != 3 {
		t.Fatalf("purged %d in %d calls", n, f.calls)
	}
	f = &fakePurger{fail: true}
	if n := PurgeOnce(context.Background(), f, lo); n != 0 || !strings.Contains(buf.String(), "bucket down") {
		t.Fatalf("failure: %d, log %q", n, buf.String())
	}
	// A cancelled context stops at once.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f = &fakePurger{backlog: 10}
	if n := PurgeOnce(ctx, f, lo); n != 0 || f.calls != 0 {
		t.Fatalf("cancelled: %d in %d calls", n, f.calls)
	}
}

func TestPurgeOutboxOnce(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)
	f := &fakePurger{outbox: outboxBatch + 7}
	if n := PurgeOutboxOnce(context.Background(), f, lo); n != outboxBatch+7 || f.outboxCalls != 2 {
		t.Fatalf("purged %d in %d calls", n, f.outboxCalls)
	}
	f = &fakePurger{outboxFail: true}
	if n := PurgeOutboxOnce(context.Background(), f, lo); n != 0 || f.outboxCalls != 1 || !strings.Contains(buf.String(), "database down") {
		t.Fatalf("failure: %d in %d calls, log %q", n, f.outboxCalls, buf.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f = &fakePurger{outbox: 10}
	if n := PurgeOutboxOnce(ctx, f, lo); n != 0 || f.outboxCalls != 0 {
		t.Fatalf("cancelled: %d in %d calls", n, f.outboxCalls)
	}
}

// One pass of the retention job clears both the recordings and the
// outbox; a failing bucket does not keep the outbox from being purged.
func TestRunRetention(t *testing.T) {
	var buf syncBuffer
	lo := log.New(&buf, "", 0)
	f := &fakePurger{fail: true, outbox: 3}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { RunRetention(ctx, f, time.Hour, lo); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for !strings.Contains(buf.String(), "3 outbox message(s)") {
		if time.Now().After(deadline) {
			t.Fatalf("no outbox purge: %q", buf.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}

type fakeReminder struct {
	due, calls int
	fail       bool
}

func (f *fakeReminder) SendExamReminders(limit int) (int, error) {
	f.calls++
	if f.fail {
		return 0, errors.New("database down")
	}
	n := min(limit, f.due)
	f.due -= n
	return n, nil
}

func TestRemindOnce(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)
	f := &fakeReminder{due: reminderBatch + 3}
	if n := RemindOnce(context.Background(), f, lo); n != reminderBatch+3 || f.calls != 2 {
		t.Fatalf("reminded %d in %d calls", n, f.calls)
	}
	f = &fakeReminder{fail: true}
	if n := RemindOnce(context.Background(), f, lo); n != 0 || !strings.Contains(buf.String(), "database down") {
		t.Fatalf("failure: %d, log %q", n, buf.String())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f = &fakeReminder{due: 5}
	if n := RemindOnce(ctx, f, lo); n != 0 || f.calls != 0 {
		t.Fatalf("cancelled: %d in %d calls", n, f.calls)
	}
}

type fakeNotifier struct{ fakeReminder }

func (f *fakeNotifier) SendTrainingNotices(limit int) (int, error) { return f.SendExamReminders(limit) }

func TestNotifyOnce(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)
	f := &fakeNotifier{fakeReminder{due: noticeBatch + 1}}
	if n := NotifyOnce(context.Background(), f, lo); n != noticeBatch+1 || f.calls != 2 {
		t.Fatalf("queued %d in %d calls", n, f.calls)
	}
	f = &fakeNotifier{fakeReminder{fail: true}}
	if n := NotifyOnce(context.Background(), f, lo); n != 0 || !strings.Contains(buf.String(), "training emails: database down") {
		t.Fatalf("failure: %d, log %q", n, buf.String())
	}
}
