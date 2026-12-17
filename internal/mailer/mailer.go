// Package mailer delivers the email outbox over SMTP.
package mailer

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net/smtp"
	"net/textproto"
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

// Outbox is the queue the worker drains.
type Outbox interface {
	ProcessOutbox(batch int, send func(models.OutboxMail) error) (sent, failed int, err error)
}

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
		MaxConns:        4,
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
	return s.pool.Send(smtppool.Email{
		From:    s.from,
		To:      []string{m.Recipient},
		Subject: m.Subject,
		HTML:    []byte(m.Body),
		Headers: textproto.MIMEHeader{},
	})
}

// LogSender writes mails to the log instead of sending them. It is used when
// SMTP is not configured, so local development still shows set-password links.
type LogSender struct{ Logger *log.Logger }

// Send logs the mail.
func (l LogSender) Send(m models.OutboxMail) error {
	l.Logger.Printf("mail (smtp not configured) to=%s subject=%q\n%s", m.Recipient, m.Subject, m.Body)
	return nil
}

// Run drains the outbox every interval until ctx is cancelled.
func Run(ctx context.Context, ob Outbox, s Sender, interval time.Duration, lo *log.Logger) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		Flush(ob, s, lo)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Flush sends pending mail until the outbox is empty or a batch makes no progress.
func Flush(ob Outbox, s Sender, lo *log.Logger) (total int) {
	for {
		sent, failed, err := ob.ProcessOutbox(20, s.Send)
		if err != nil {
			lo.Printf("mailer: processing outbox: %v", err)
			return total
		}
		if failed > 0 {
			lo.Printf("mailer: %d mail(s) failed and will be retried", failed)
		}
		total += sent
		if sent == 0 {
			return total
		}
	}
}
