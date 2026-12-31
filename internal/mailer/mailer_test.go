package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/mail"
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
	deferred map[int64]time.Duration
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

func (f *fakeOutbox) DeferOutbox(m models.OutboxMail, wait time.Duration, sendErr error) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.deferred == nil {
		f.deferred = map[int64]time.Duration{}
	}
	f.deferred[m.ID] = wait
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
	mail := models.OutboxMail{Recipient: "x@example.com", Subject: "Hi", Body: "<p>/set-password?token=secret</p>"}
	ls := LogSender{Logger: log.New(&buf, "", 0), Bodies: true}
	if err := ls.Send(mail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "x@example.com") || !strings.Contains(buf.String(), "token=secret") {
		t.Fatal("log sender did not log the mail")
	}
	// Without Bodies (a server, not a laptop), the link stays out of the log.
	buf.Reset()
	ls.Bodies = false
	if err := ls.Send(mail); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "x@example.com") || !strings.Contains(buf.String(), `"Hi"`) || strings.Contains(buf.String(), "secret") {
		t.Fatalf("log sender without bodies: %q", buf.String())
	}
}

// recordingSender keeps the mails it was asked to send.
type recordingSender struct{ mails []models.OutboxMail }

func (r *recordingSender) Send(m models.OutboxMail) error {
	r.mails = append(r.mails, m)
	return nil
}

func TestAttaching(t *testing.T) {
	var buf bytes.Buffer
	rec := &recordingSender{}
	pdf := models.Attachment{Name: "certificate-CERT-1.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}
	s := Attaching(rec, func(_ context.Context, m models.OutboxMail) ([]models.Attachment, error) {
		switch m.ID {
		case 1:
			return []models.Attachment{pdf}, nil
		case 2:
			return nil, errors.New("renderer is down")
		}
		return nil, nil
	}, log.New(&buf, "", 0))
	for id := int64(1); id <= 3; id++ {
		if err := s.Send(models.OutboxMail{ID: id, Recipient: "x@example.com"}); err != nil {
			t.Fatal(err)
		}
	}
	if len(rec.mails) != 3 || len(rec.mails[0].Attachments) != 1 || rec.mails[0].Attachments[0].Name != pdf.Name {
		t.Fatalf("sent: %+v", rec.mails)
	}
	// The mail whose file could not be made still goes out, and it is logged.
	if len(rec.mails[1].Attachments) != 0 || len(rec.mails[2].Attachments) != 0 {
		t.Fatalf("unexpected attachments: %+v", rec.mails[1:])
	}
	if !strings.Contains(buf.String(), "mail 2 is sent without its attachment: renderer is down") || strings.Contains(buf.String(), "mail 3") {
		t.Fatalf("log: %q", buf.String())
	}

	// The log sender names the files.
	buf.Reset()
	ls := LogSender{Logger: log.New(&buf, "", 0), Bodies: true}
	if err := ls.Send(models.OutboxMail{Recipient: "x@example.com", Attachments: []models.Attachment{pdf}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), `"certificate-CERT-1.pdf" (application/pdf, 8 bytes)`) {
		t.Fatalf("log sender: %q", buf.String())
	}
}

func TestMimeMessageWithAttachment(t *testing.T) {
	data := bytes.Repeat([]byte("%PDF-1.4 certificate "), 20)
	raw, err := mimeMessage("Invigil <from@example.com>", "to@example.com", "Your certificate", "<p>Hello</p>",
		[]models.Attachment{{Name: "bad\r\n\"name/.pdf", Data: data}})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	mt, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		t.Fatalf("content type %q: %v", mt, err)
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	html, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(html)
	if !strings.HasPrefix(html.Header.Get("Content-Type"), "text/html") || string(body) != "<p>Hello</p>" {
		t.Fatalf("html part: %q %q", html.Header.Get("Content-Type"), body)
	}
	file, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	// The name is made safe for a header, and the type has a default.
	if file.FileName() != "badname.pdf" || file.Header.Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("file part: %q %q", file.FileName(), file.Header.Get("Content-Type"))
	}
	enc, _ := io.ReadAll(file)
	for _, line := range strings.Split(strings.TrimSpace(string(enc)), "\r\n") {
		if len(line) > 76 {
			t.Fatalf("a base64 line of %d characters", len(line))
		}
	}
	got, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(string(enc), "\r\n", ""))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatalf("attachment did not survive: %v", err)
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Fatalf("a third part: %v", err)
	}

	// Without files the message is the plain HTML one.
	raw, err = mimeMessage("from@example.com", "to@example.com", "Hi", "<p>Hello</p>", nil)
	if err != nil || !bytes.Contains(raw, []byte("Content-Type: text/html; charset=UTF-8")) || bytes.Contains(raw, []byte("multipart")) {
		t.Fatalf("plain message: %v %s", err, raw)
	}
}
