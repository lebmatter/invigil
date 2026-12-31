// Package mailer delivers the email outbox over SMTP.
package mailer

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net/smtp"
	"net/textproto"
	"strings"
	"sync"
	"time"

	"github.com/knadh/smtppool/v2"

	"github.com/lebmatter/invigil/models"
)

// Config is the SMTP configuration.
type Config struct {
	Host     string `koanf:"host"`
	Port     int    `koanf:"port"`
	Username string `koanf:"username"`
	Password string `koanf:"password"`
	// From is the sender address, e.g. "Invigil <noreply@example.com>".
	From string `koanf:"from"`
	// TLS is one of "none", "starttls" or "tls".
	TLS string `koanf:"tls"`
}

// Enabled reports whether SMTP is configured.
func (c Config) Enabled() bool { return c.Host != "" && c.From != "" }

// Validate checks an SMTP configuration. A host without a sender address or
// an invalid TLS mode is refused.
func (c Config) Validate() error {
	if c.Host == "" {
		return nil
	}
	if c.From == "" {
		return fmt.Errorf("smtp from address is required")
	}
	if c.Port < 1 || c.Port > 65535 {
		return fmt.Errorf("smtp port must be between 1 and 65535")
	}
	switch c.TLS {
	case "", "none", "starttls", "tls":
		return nil
	}
	return fmt.Errorf("unknown smtp tls mode %q", c.TLS)
}

// Sender delivers one mail.
type Sender interface {
	Send(m models.OutboxMail) error
}

// Outbox is the queue the worker drains. core.Core implements it.
type Outbox interface {
	// ClaimOutbox hands out up to batch due mails, hidden from other
	// workers while they are being sent.
	ClaimOutbox(batch int) ([]models.OutboxMail, error)
	// FinishOutbox records whether a claimed mail was sent.
	FinishOutbox(m models.OutboxMail, sendErr error) error
	// DeferOutbox puts back a claimed mail the provider would not take
	// yet, to be tried again after wait without counting it as a try.
	DeferOutbox(m models.OutboxMail, wait time.Duration, sendErr error) error
}

const (
	// batchSize is how many mails are claimed at a time.
	batchSize = 20
	// workers is how many mails are sent at once. It matches the SMTP
	// pool's connections.
	workers = 4
)

// SMTP sends mail through a connection pool.
type SMTP struct {
	pool *smtppool.Pool
	from string
}

// NewSMTP builds an SMTP sender. Certificates are always verified.
func NewSMTP(c Config) (*SMTP, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("smtp host and from address are required")
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	opt := smtppool.Opt{
		Host:            c.Host,
		Port:            c.Port,
		MaxConns:        workers,
		IdleTimeout:     15 * time.Second,
		PoolWaitTimeout: 10 * time.Second,
	}
	tlsCfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
	switch c.TLS {
	case "tls":
		opt.SSL = smtppool.SSLTLS
		opt.TLSConfig = tlsCfg
	case "starttls", "":
		opt.SSL = smtppool.SSLSTARTTLS
		opt.TLSConfig = tlsCfg
	case "none":
		opt.SSL = smtppool.SSLNone
	default:
		return nil, fmt.Errorf("unknown smtp tls mode %q", c.TLS)
	}
	if c.Username != "" {
		opt.Auth = smtp.PlainAuth("", c.Username, c.Password, c.Host)
	}
	pool, err := smtppool.New(opt)
	if err != nil {
		return nil, err
	}
	return &SMTP{pool: pool, from: c.From}, nil
}

// Close releases the connection pool.
func (s *SMTP) Close() { s.pool.Close() }

// Send delivers one HTML mail.
func (s *SMTP) Send(m models.OutboxMail) error {
	e := smtppool.Email{
		From:    s.from,
		To:      []string{m.Recipient},
		Subject: m.Subject,
		HTML:    []byte(m.Body),
		Headers: textproto.MIMEHeader{},
	}
	for _, a := range m.Attachments {
		if _, err := e.Attach(bytes.NewReader(a.Data), attachmentName(a), attachmentType(a)); err != nil {
			return err
		}
	}
	return smtpThrottled(s.pool.Send(e))
}

// attachmentName is a file name that is safe in a mail header.
func attachmentName(a models.Attachment) string {
	name := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || r == '"' || r == '\\' || r == '/' {
			return -1
		}
		return r
	}, a.Name)
	if name == "" {
		return "attachment"
	}
	return name
}

func attachmentType(a models.Attachment) string {
	if a.ContentType == "" {
		return "application/octet-stream"
	}
	return a.ContentType
}

// Attaching wraps a sender so that each mail is sent with the files load
// returns for it. A mail whose files cannot be made is sent without them:
// load's error is logged and the mail goes out as it was queued.
func Attaching(s Sender, load func(context.Context, models.OutboxMail) ([]models.Attachment, error), lo *log.Logger) Sender {
	return attaching{s: s, load: load, lo: lo}
}

type attaching struct {
	s    Sender
	load func(context.Context, models.OutboxMail) ([]models.Attachment, error)
	lo   *log.Logger
}

func (a attaching) Send(m models.OutboxMail) error {
	files, err := a.load(context.Background(), m)
	if err != nil {
		a.lo.Printf("mailer: mail %d is sent without its attachment: %v", m.ID, err)
	} else {
		m.Attachments = append(m.Attachments, files...)
	}
	return a.s.Send(m)
}

// LogSender writes mails to the log instead of sending them. It is used when
// SMTP is not configured. With Bodies, it writes the whole mail, so local
// development still shows set-password links. Without, only who it was for
// and its subject: a body can hold a link that signs its reader in, and
// logs are read by more people, and kept longer, than a mailbox.
type LogSender struct {
	Logger *log.Logger
	Bodies bool
}

// Send logs the mail.
func (l LogSender) Send(m models.OutboxMail) error {
	if !l.Bodies {
		l.Logger.Printf("mail NOT sent (smtp not configured) to=%s subject=%q", m.Recipient, m.Subject)
		return nil
	}
	l.Logger.Printf("mail (smtp not configured) to=%s subject=%q\n%s", m.Recipient, m.Subject, m.Body)
	for _, a := range m.Attachments {
		l.Logger.Printf("mail attachment %q (%s, %d bytes)", attachmentName(a), attachmentType(a), len(a.Data))
	}
	return nil
}

// DiscardSender drops every mail: a demo site writes to nobody, and its
// visitors' addresses do not end up in the log.
type DiscardSender struct{}

// Send does nothing.
func (DiscardSender) Send(models.OutboxMail) error { return nil }

// Run drains the outbox whenever wake fires, and every interval regardless
// (for retries that have come due and mail queued by another process), until
// ctx is cancelled. A nil wake leaves only the timed passes.
func Run(ctx context.Context, ob Outbox, s Sender, wake <-chan struct{}, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		Flush(ctx, ob, s, lo)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-wake:
		}
	}
}

// Flush sends due mail, a few at a time, until none is left or ctx is
// cancelled, and returns how many were sent. A batch that has been claimed is
// always finished.
func Flush(ctx context.Context, ob Outbox, s Sender, lo *log.Logger) (total int) {
	for ctx.Err() == nil {
		mails, err := ob.ClaimOutbox(batchSize)
		if err != nil {
			lo.Printf("mailer: claiming from the outbox: %v", err)
			return total
		}
		if len(mails) == 0 {
			return total
		}
		sent, failed := sendAll(ob, s, mails, lo)
		if failed > 0 {
			lo.Printf("mailer: %d mail(s) failed and will be retried", failed)
		}
		total += sent
	}
	return total
}

// sendAll sends mails over a few workers and records each outcome.
func sendAll(ob Outbox, s Sender, mails []models.OutboxMail, lo *log.Logger) (sent, failed int) {
	var (
		wg   sync.WaitGroup
		mu   sync.Mutex
		next = make(chan models.OutboxMail)
	)
	for i := 0; i < min(workers, len(mails)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for m := range next {
				serr := s.Send(m)
				// A provider that asks to slow down gets the mail again
				// later; that is not one of its tries.
				var err error
				if wait, ok := AsThrottled(serr); ok {
					err = ob.DeferOutbox(m, wait, serr)
				} else {
					err = ob.FinishOutbox(m, serr)
				}
				if err != nil {
					lo.Printf("mailer: recording the outcome of mail %d: %v", m.ID, err)
				}
				mu.Lock()
				if serr != nil {
					failed++
				} else {
					sent++
				}
				mu.Unlock()
			}
		}()
	}
	for _, m := range mails {
		next <- m
	}
	close(next)
	wg.Wait()
	return sent, failed
}
