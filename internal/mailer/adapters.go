package mailer

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"

	"github.com/lebmatter/invigil/models"
)

// Email adapters. The UI lets an admin pick one; the others stay ignored.
const (
	AdapterSMTP      = "smtp"
	AdapterGmail     = "gmail"
	AdapterMicrosoft = "microsoft"
)

// EmailConfig is the complete outgoing-mail configuration.
type EmailConfig struct {
	Adapter   string
	SMTP      Config
	Gmail     GmailConfig
	Microsoft MicrosoftConfig
	// RatePerMinute is how many mails go out a minute at most; 0 is the
	// adapter's default (DefaultRate).
	RatePerMinute int
}

// GmailConfig sends mail through the Gmail API using an OAuth refresh token.
type GmailConfig struct {
	ClientID     string
	ClientSecret string
	RefreshToken string
	From         string
	// TokenURL and APIURL can be overridden in tests.
	TokenURL string
	APIURL   string
}

// MicrosoftConfig sends mail through Microsoft Graph using an app registration.
type MicrosoftConfig struct {
	TenantID     string
	ClientID     string
	ClientSecret string
	From         string
	// TokenURL and APIURL can be overridden in tests.
	TokenURL string
	APIURL   string
}

// Enabled reports whether the chosen adapter has the values it needs.
func (e EmailConfig) Enabled() bool {
	switch e.Adapter {
	case AdapterGmail:
		return e.Gmail.Enabled()
	case AdapterMicrosoft:
		return e.Microsoft.Enabled()
	default:
		return e.SMTP.Enabled()
	}
}

// Enabled reports whether the Gmail adapter has all its credentials.
func (c GmailConfig) Enabled() bool {
	return c.ClientID != "" && c.ClientSecret != "" && c.RefreshToken != "" && c.From != ""
}

// Enabled reports whether the Microsoft Graph adapter has all its credentials.
func (c MicrosoftConfig) Enabled() bool {
	return c.TenantID != "" && c.ClientID != "" && c.ClientSecret != "" && c.From != ""
}

// Validate checks the chosen adapter. An unconfigured adapter is allowed so
// development installations can keep the log sender.
func (e EmailConfig) Validate() error {
	if e.RatePerMinute != 0 && (e.RatePerMinute < MinRate || e.RatePerMinute > MaxRate) {
		return fmt.Errorf("send %d to %d emails a minute", MinRate, MaxRate)
	}
	switch e.Adapter {
	case "", AdapterSMTP:
		return e.SMTP.Validate()
	case AdapterGmail:
		if e.Gmail.empty() {
			return nil
		}
		if e.Gmail.ClientID == "" || e.Gmail.ClientSecret == "" || e.Gmail.RefreshToken == "" {
			return errors.New("gmail api needs client_id, client_secret and refresh_token")
		}
		if e.Gmail.From == "" {
			return errors.New("gmail api needs a from address")
		}
		return nil
	case AdapterMicrosoft:
		if e.Microsoft.empty() {
			return nil
		}
		if e.Microsoft.TenantID == "" || e.Microsoft.ClientID == "" || e.Microsoft.ClientSecret == "" {
			return errors.New("microsoft graph needs tenant_id, client_id and client_secret")
		}
		if e.Microsoft.From == "" {
			return errors.New("microsoft graph needs a from address")
		}
		return nil
	default:
		return fmt.Errorf("unknown email adapter %q", e.Adapter)
	}
}

func (c GmailConfig) empty() bool {
	return c.ClientID == "" && c.ClientSecret == "" && c.RefreshToken == "" && c.From == ""
}

func (c MicrosoftConfig) empty() bool {
	return c.TenantID == "" && c.ClientID == "" && c.ClientSecret == "" && c.From == ""
}

// NewEmailSender builds the sender for the chosen adapter.
func NewEmailSender(e EmailConfig) (Sender, error) {
	if err := e.Validate(); err != nil {
		return nil, err
	}
	switch e.Adapter {
	case AdapterGmail:
		return NewGmail(e.Gmail)
	case AdapterMicrosoft:
		return NewMicrosoft(e.Microsoft)
	case "", AdapterSMTP:
		return NewSMTP(e.SMTP)
	default:
		return nil, fmt.Errorf("unknown email adapter %q", e.Adapter)
	}
}

// Switch is a reloadable sender: the mailer worker keeps using the same
// value while admin settings replace the transport in place.
type Switch struct {
	mu     sync.RWMutex
	sender Sender
	// pace keeps sends to the rate of the transport in use.
	pace *pacer
	// fallback is what Configure uses when mail is not configured: the
	// initial sender when it is not a real transport, so a demo keeps
	// discarding mail and a server keeps mail bodies out of its log.
	fallback Sender
}

// NewSwitch builds a switch around an initial sender.
func NewSwitch(s Sender) *Switch {
	if s == nil {
		s = LogSender{Logger: log.Default()}
	}
	fallback := Sender(LogSender{Logger: log.Default()})
	switch s.(type) {
	case LogSender, DiscardSender:
		fallback = s
	}
	// A sender from the config file is SMTP; one that only logs or
	// discards mail needs no pacing.
	rate := DefaultSMTPRate
	if s == fallback {
		rate = 0
	}
	return &Switch{sender: s, fallback: fallback, pace: newPacer(rate)}
}

// Set replaces the sender, closing the old one when it holds connections.
func (s *Switch) Set(sender Sender) {
	if sender == nil {
		return
	}
	s.mu.Lock()
	old := s.sender
	s.sender = sender
	s.mu.Unlock()
	if c, ok := old.(interface{ Close() }); ok && old != sender {
		c.Close()
	}
}

// Configure builds the sender for cfg and swaps it in. With no configuration
// it falls back to logging outgoing mail, as development expects.
func (s *Switch) Configure(cfg EmailConfig, lo *log.Logger) error {
	if err := cfg.Validate(); err != nil {
		return err
	}
	if !cfg.Enabled() {
		fb := s.fallback
		if ls, ok := fb.(LogSender); ok && lo != nil {
			ls.Logger = lo
			fb = ls
		}
		s.Set(fb)
		s.pace.setRate(0)
		return nil
	}
	sender, err := NewEmailSender(cfg)
	if err != nil {
		return err
	}
	s.Set(sender)
	s.pace.setRate(cfg.Rate())
	return nil
}

// Send implements Sender. It waits for its turn at the rate first, then
// holds the read lock while sending so a concurrent settings change cannot
// close a connection in use. A refusal that asks to slow down pauses every
// send.
func (s *Switch) Send(m models.OutboxMail) error {
	if wait := s.pace.slot(); wait > 0 {
		time.Sleep(wait)
	}
	s.mu.RLock()
	err := s.sender.Send(m)
	s.mu.RUnlock()
	if wait, ok := AsThrottled(err); ok {
		s.pace.pause(wait)
	}
	return err
}

// --- Gmail API -------------------------------------------------------------

// Gmail sends mail through the Gmail API.
type Gmail struct {
	cfg  GmailConfig
	http *http.Client
	src  oauth2.TokenSource
}

// NewGmail builds a Gmail API sender.
func NewGmail(cfg GmailConfig) (*Gmail, error) {
	if !cfg.Enabled() {
		return nil, errors.New("gmail api credentials and from address are required")
	}
	tokenURL := cfg.TokenURL
	if tokenURL == "" {
		tokenURL = "https://oauth2.googleapis.com/token"
	}
	oc := &oauth2.Config{
		ClientID:     cfg.ClientID,
		ClientSecret: cfg.ClientSecret,
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://accounts.google.com/o/oauth2/auth",
			TokenURL: tokenURL,
		},
	}
	base := &oauth2.Token{RefreshToken: cfg.RefreshToken}
	return &Gmail{
		cfg:  cfg,
		http: &http.Client{Timeout: 30 * time.Second},
		src:  oc.TokenSource(context.Background(), base),
	}, nil
}

// Send delivers one HTML mail through Gmail.
func (g *Gmail) Send(m models.OutboxMail) error {
	if err := validAddress(m.Recipient); err != nil {
		return err
	}
	tok, err := g.src.Token()
	if err != nil {
		return fmt.Errorf("gmail api token: %w", err)
	}
	raw, err := mimeMessage(g.cfg.From, m.Recipient, m.Subject, m.Body, m.Attachments)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"raw": base64.RawURLEncoding.EncodeToString(raw)})
	api := g.cfg.APIURL
	if api == "" {
		api = "https://gmail.googleapis.com/gmail/v1/users/me/messages/send"
	}
	req, err := http.NewRequest(http.MethodPost, api, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	res, err := g.http.Do(req)
	if err != nil {
		return fmt.Errorf("gmail api: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		// Gmail says "too fast" with a 429, or a 403 whose reason is a
		// rate limit (a daily limit is not: that mail fails).
		if res.StatusCode == http.StatusForbidden {
			raw, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
			if strings.Contains(string(raw), "ateLimitExceeded") {
				return &Throttled{Wait: retryAfter(res.Header.Get("Retry-After")), Err: fmt.Errorf("gmail api answered %d", res.StatusCode)}
			}
		}
		return httpThrottled("gmail api", res)
	}
	return nil
}

func validAddress(addr string) error {
	addr = strings.TrimSpace(addr)
	if addr == "" || strings.ContainsAny(addr, "\r\n") || !strings.Contains(addr, "@") {
		return errors.New("invalid email address")
	}
	return nil
}

func headerValue(v string) string {
	return strings.NewReplacer("\r", "", "\n", "").Replace(v)
}

// mimeMessage builds an HTML mail, as multipart/mixed when it has files.
func mimeMessage(from, to, subject, htmlBody string, files []models.Attachment) ([]byte, error) {
	if err := validAddress(from); err != nil {
		return nil, err
	}
	from = strings.TrimPrefix(strings.TrimSpace(from), "mailto:")
	if strings.Contains(from, "<") {
		// Already "Name <address>"; keep it as configured.
	} else if err := validAddress(from); err != nil {
		return nil, err
	}
	var b bytes.Buffer
	fmt.Fprintf(&b, "From: %s\r\n", headerValue(from))
	fmt.Fprintf(&b, "To: %s\r\n", headerValue(strings.TrimSpace(to)))
	fmt.Fprintf(&b, "Subject: %s\r\n", mime.QEncoding.Encode("UTF-8", headerValue(subject)))
	fmt.Fprintf(&b, "MIME-Version: 1.0\r\n")
	if len(files) == 0 {
		fmt.Fprintf(&b, "Content-Type: text/html; charset=UTF-8\r\n")
		fmt.Fprintf(&b, "Content-Transfer-Encoding: 8bit\r\n\r\n")
		b.WriteString(htmlBody)
		return b.Bytes(), nil
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fmt.Fprintf(&b, "Content-Type: multipart/mixed; boundary=%s\r\n\r\n", w.Boundary())
	part, err := w.CreatePart(textproto.MIMEHeader{
		"Content-Type":              {"text/html; charset=UTF-8"},
		"Content-Transfer-Encoding": {"8bit"},
	})
	if err != nil {
		return nil, err
	}
	if _, err := part.Write([]byte(htmlBody)); err != nil {
		return nil, err
	}
	for _, f := range files {
		part, err := w.CreatePart(textproto.MIMEHeader{
			"Content-Type":              {attachmentType(f)},
			"Content-Transfer-Encoding": {"base64"},
			"Content-Disposition":       {mime.FormatMediaType("attachment", map[string]string{"filename": attachmentName(f)})},
		})
		if err != nil {
			return nil, err
		}
		// Lines of 76 characters, as RFC 2045 asks.
		enc := base64.StdEncoding.EncodeToString(f.Data)
		for len(enc) > 0 {
			n := min(76, len(enc))
			if _, err := part.Write([]byte(enc[:n] + "\r\n")); err != nil {
				return nil, err
			}
			enc = enc[n:]
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	b.Write(body.Bytes())
	return b.Bytes(), nil
}

// --- Microsoft Graph -------------------------------------------------------

// Microsoft sends mail through Microsoft Graph.
type Microsoft struct {
	cfg  MicrosoftConfig
	http *http.Client
	mu   sync.Mutex
	tok  string
	exp  time.Time
}

// NewMicrosoft builds a Microsoft Graph sender.
func NewMicrosoft(cfg MicrosoftConfig) (*Microsoft, error) {
	if !cfg.Enabled() {
		return nil, errors.New("microsoft graph tenant, client credentials and from address are required")
	}
	return &Microsoft{cfg: cfg, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

func (m *Microsoft) token(ctx context.Context) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tok != "" && time.Now().Before(m.exp.Add(-time.Minute)) {
		return m.tok, nil
	}
	tokenURL := m.cfg.TokenURL
	if tokenURL == "" {
		tokenURL = "https://login.microsoftonline.com/" + url.PathEscape(m.cfg.TenantID) + "/oauth2/v2.0/token"
	}
	form := url.Values{
		"grant_type":    {"client_credentials"},
		"client_id":     {m.cfg.ClientID},
		"client_secret": {m.cfg.ClientSecret},
		"scope":         {"https://graph.microsoft.com/.default"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := m.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("microsoft graph token: %w", err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return "", fmt.Errorf("microsoft graph token answered %d", res.StatusCode)
	}
	var out struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.AccessToken == "" {
		return "", errors.New("microsoft graph returned no access token")
	}
	m.tok = out.AccessToken
	ttl := time.Duration(out.ExpiresIn) * time.Second
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	m.exp = time.Now().Add(ttl)
	return m.tok, nil
}

// Send delivers one HTML mail through Microsoft Graph.
func (m *Microsoft) Send(msg models.OutboxMail) error {
	if err := validAddress(msg.Recipient); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tok, err := m.token(ctx)
	if err != nil {
		return err
	}
	api := m.cfg.APIURL
	if api == "" {
		api = "https://graph.microsoft.com/v1.0/users/" + url.PathEscape(m.cfg.From) + "/sendMail"
	}
	message := map[string]any{
		"subject": headerValue(msg.Subject),
		"body": map[string]string{
			"contentType": "HTML",
			"content":     msg.Body,
		},
		"toRecipients": []map[string]any{{
			"emailAddress": map[string]string{"address": strings.TrimSpace(msg.Recipient)},
		}},
	}
	if len(msg.Attachments) > 0 {
		files := make([]map[string]any, 0, len(msg.Attachments))
		for _, f := range msg.Attachments {
			files = append(files, map[string]any{
				"@odata.type":  "#microsoft.graph.fileAttachment",
				"name":         attachmentName(f),
				"contentType":  attachmentType(f),
				"contentBytes": base64.StdEncoding.EncodeToString(f.Data),
			})
		}
		message["attachments"] = files
	}
	payload := map[string]any{"message": message, "saveToSentItems": false}
	raw, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, api, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	res, err := m.http.Do(req)
	if err != nil {
		return fmt.Errorf("microsoft graph: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return httpThrottled("microsoft graph", res)
	}
	return nil
}
