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

// fakeOutbox hands out its mails once, like the real queue.
type fakeOutbox struct {
	mu    sync.Mutex
	mails []models.OutboxMail
	err   error
}

func (f *fakeOutbox) ProcessOutbox(batch int, send func(models.OutboxMail) error) (int, int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return 0, 0, f.err
	}
	sent, failed := 0, 0
	var keep []models.OutboxMail
	for i, m := range f.mails {
		if i >= batch {
			keep = append(keep, m)
			continue
		}
		if err := send(m); err != nil {
			failed++
			continue
		}
		sent++
	}
	f.mails = keep
	return sent, failed, nil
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

	if n := Flush(ob, s, lo); n != 44 {
		t.Fatalf("flushed %d, want 44", n)
	}
	if !strings.Contains(buf.String(), "failed and will be retried") {
		t.Fatal("failure was not logged")
	}

	buf.Reset()
	if n := Flush(&fakeOutbox{err: errors.New("db gone")}, s, lo); n != 0 {
		t.Fatal("flush reported progress on error")
	}
	if !strings.Contains(buf.String(), "db gone") {
		t.Fatal("outbox error was not logged")
	}
}

func TestRunStopsOnCancel(t *testing.T) {
	ob := &fakeOutbox{mails: []models.OutboxMail{{ID: 1, Recipient: "a@example.com"}}}
	s := &recSender{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Run(ctx, ob, s, 5*time.Millisecond, log.New(&bytes.Buffer{}, "", 0))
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
