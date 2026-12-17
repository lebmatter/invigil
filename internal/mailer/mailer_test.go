package mailer

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

// fakeOutbox hands out its mails once, like the real queue, and keeps what
// became of each.
type fakeOutbox struct {
	mu       sync.Mutex
	mails    []models.OutboxMail
	err      error
	finished map[int64]error
}

func (f *fakeOutbox) ClaimOutbox(batch int) ([]models.OutboxMail, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	n := min(batch, len(f.mails))
	out := f.mails[:n]
	f.mails = f.mails[n:]
	return out, nil
}

func (f *fakeOutbox) FinishOutbox(m models.OutboxMail, sendErr error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.finished == nil {
		f.finished = map[int64]error{}
	}
	if _, dup := f.finished[m.ID]; dup {
		panic("mail finished twice")
	}
	f.finished[m.ID] = sendErr
	return nil
}

type recSender struct {
	mu   sync.Mutex
	got  []string
	fail string
}

func (r *recSender) Send(m models.OutboxMail) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if m.Recipient == r.fail {
		return errors.New("rejected")
	}
	r.got = append(r.got, m.Recipient)
	return nil
}

func TestFlush(t *testing.T) {
	var buf bytes.Buffer
	lo := log.New(&buf, "", 0)

	ob := &fakeOutbox{}
	for i := 0; i < 45; i++ {
		ob.mails = append(ob.mails, models.OutboxMail{ID: int64(i), Recipient: "ok@example.com"})
	}
	ob.mails[3].Recipient = "bad@example.com"
	s := &recSender{fail: "bad@example.com"}

	ctx := context.Background()
	if n := Flush(ctx, ob, s, lo); n != 44 {
		t.Fatalf("flushed %d, want 44", n)
	}
	// Every mail was reported on, the rejected one with its error.
	if len(ob.finished) != 45 || ob.finished[3] == nil || ob.finished[4] != nil {
		t.Fatalf("outcomes recorded: %d, mail 3: %v", len(ob.finished), ob.finished[3])
	}
	if !strings.Contains(buf.String(), "failed and will be retried") {
		t.Fatal("failure was not logged")
	}

	buf.Reset()
	if n := Flush(ctx, &fakeOutbox{err: errors.New("db gone")}, s, lo); n != 0 {
		t.Fatal("flush reported progress on error")
	}
	if !strings.Contains(buf.String(), "db gone") {
		t.Fatal("outbox error was not logged")
	}

	// Nothing is claimed once the worker has been told to stop.
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	left := &fakeOutbox{mails: []models.OutboxMail{{ID: 1, Recipient: "ok@example.com"}}}
	if n := Flush(stopped, left, s, lo); n != 0 || len(left.mails) != 1 {
		t.Fatal("flush claimed mail after cancel")
	}
}

// slowSender counts how many sends run at the same time.
type slowSender struct {
	mu        sync.Mutex
	now, most int
}

func (s *slowSender) Send(models.OutboxMail) error {
	s.mu.Lock()
	s.now++
	s.most = max(s.most, s.now)
	s.mu.Unlock()
	time.Sleep(20 * time.Millisecond)
	s.mu.Lock()
	s.now--
	s.mu.Unlock()
	return nil
}

func TestFlushSendsConcurrently(t *testing.T) {
	ob := &fakeOutbox{}
	for i := 0; i < 12; i++ {
		ob.mails = append(ob.mails, models.OutboxMail{ID: int64(i)})
	}
	s := &slowSender{}
	if n := Flush(context.Background(), ob, s, log.New(&bytes.Buffer{}, "", 0)); n != 12 {
		t.Fatalf("flushed %d, want 12", n)
	}
	if s.most != workers {
		t.Fatalf("%d sends at once, want %d", s.most, workers)
	}
}

// A wake-up sends new mail without waiting for the next timed pass.
func TestRunWakes(t *testing.T) {
	ob := &fakeOutbox{}
	s := &recSender{}
	wake := make(chan struct{}, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Run(ctx, ob, s, wake, time.Hour, log.New(&bytes.Buffer{}, "", 0))

	time.Sleep(20 * time.Millisecond) // let the first pass find nothing
	ob.mu.Lock()
	ob.mails = append(ob.mails, models.OutboxMail{ID: 1, Recipient: "now@example.com"})
	ob.mu.Unlock()
	wake <- struct{}{}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		n := len(s.got)
		s.mu.Unlock()
		if n == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the woken worker did not send the mail")
}

func TestRunStopsOnCancel(t *testing.T) {
	ob := &fakeOutbox{mails: []models.OutboxMail{{ID: 1, Recipient: "a@example.com"}}}
	s := &recSender{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Run(ctx, ob, s, nil, 5*time.Millisecond, log.New(&bytes.Buffer{}, "", 0))
		close(done)
	}()
	time.Sleep(30 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop after cancel")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.got) != 1 {
		t.Fatalf("sent %d mails, want 1", len(s.got))
	}
}

func TestConfigAndSenders(t *testing.T) {
	if (Config{}).Enabled() || (Config{Host: "h"}).Enabled() || !(Config{Host: "h", From: "a@b.c"}).Enabled() {
		t.Fatal("Enabled is wrong")
	}
	if _, err := NewSMTP(Config{}); err == nil {
		t.Fatal("expected an error for an empty config")
	}
	if _, err := NewSMTP(Config{Host: "localhost", Port: 2525, From: "a@b.c", TLS: "bogus"}); err == nil {
		t.Fatal("expected an error for an unknown tls mode")
	}
	for _, mode := range []string{"none", "starttls", "tls", ""} {
		s, err := NewSMTP(Config{Host: "localhost", Port: 2525, From: "a@b.c", TLS: mode, Username: "u", Password: "p"})
		if err != nil || s == nil {
			t.Fatalf("mode %q: %v", mode, err)
		}
	}

	var buf bytes.Buffer
	ls := LogSender{Logger: log.New(&buf, "", 0)}
	if err := ls.Send(models.OutboxMail{Recipient: "x@example.com", Subject: "Hi", Body: "<p>link</p>"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "x@example.com") || !strings.Contains(buf.String(), "<p>link</p>") {
		t.Fatal("log sender did not log the mail")
	}
}
