package mailer

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/lebmatter/invigil/models"
)

func TestGmailSender(t *testing.T) {
	var tokenCalls, sendCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if err := r.ParseForm(); err != nil || r.Form.Get("refresh_token") != "refresh" {
				http.Error(w, "bad token request", 400)
				return
			}
			io.WriteString(w, `{"access_token":"access-1","token_type":"Bearer","expires_in":3600}`)
		case "/send":
			sendCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer access-1" {
				http.Error(w, "bad auth", 401)
				return
			}
			var body struct {
				Raw string `json:"raw"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Raw == "" {
				http.Error(w, "bad body", 400)
				return
			}
			raw, err := base64.RawURLEncoding.DecodeString(body.Raw)
			if err != nil {
				http.Error(w, "bad raw", 400)
				return
			}
			text := string(raw)
			if !strings.Contains(text, "To: to@example.com") || !strings.Contains(text, "Subject: Hi") || !strings.Contains(text, "<p>Hello</p>") {
				http.Error(w, "unexpected message: "+text, 400)
				return
			}
			io.WriteString(w, `{"id":"1"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := NewGmail(GmailConfig{
		ClientID: "id", ClientSecret: "secret", RefreshToken: "refresh", From: "from@example.com",
		TokenURL: srv.URL + "/token", APIURL: srv.URL + "/send",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := models.OutboxMail{Recipient: "to@example.com", Subject: "Hi", Body: "<p>Hello</p>"}
	for i := 0; i < 2; i++ {
		if err := s.Send(m); err != nil {
			t.Fatal(err)
		}
	}
	if tokenCalls.Load() != 1 || sendCalls.Load() != 2 {
		t.Fatalf("token calls %d send calls %d", tokenCalls.Load(), sendCalls.Load())
	}
	if _, err := NewGmail(GmailConfig{}); err == nil {
		t.Fatal("expected an error for empty Gmail config")
	}
}

func TestMicrosoftSender(t *testing.T) {
	var tokenCalls, sendCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			tokenCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			if err := r.ParseForm(); err != nil || r.Form.Get("client_secret") != "secret" || r.Form.Get("grant_type") != "client_credentials" {
				http.Error(w, "bad token request", 400)
				return
			}
			io.WriteString(w, `{"access_token":"graph-token","expires_in":3600}`)
		case "/sendMail":
			sendCalls.Add(1)
			if r.Header.Get("Authorization") != "Bearer graph-token" {
				http.Error(w, "bad auth", 401)
				return
			}
			var body struct {
				Message struct {
					Subject string `json:"subject"`
					Body    struct {
						ContentType string `json:"contentType"`
						Content     string `json:"content"`
					} `json:"body"`
					ToRecipients []struct {
						EmailAddress struct {
							Address string `json:"address"`
						} `json:"emailAddress"`
					} `json:"toRecipients"`
					Attachments []struct {
						Type         string `json:"@odata.type"`
						Name         string `json:"name"`
						ContentType  string `json:"contentType"`
						ContentBytes string `json:"contentBytes"`
					} `json:"attachments"`
				} `json:"message"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Message.Subject != "Hi" ||
				body.Message.Body.ContentType != "HTML" || body.Message.Body.Content != "<p>Hello</p>" ||
				len(body.Message.ToRecipients) != 1 || body.Message.ToRecipients[0].EmailAddress.Address != "to@example.com" {
				http.Error(w, "bad message", 400)
				return
			}
			// The second mail of the test carries a file.
			if n := len(body.Message.Attachments); n != int(sendCalls.Load())-1 {
				http.Error(w, "unexpected attachments", 400)
				return
			} else if n == 1 {
				a := body.Message.Attachments[0]
				data, err := base64.StdEncoding.DecodeString(a.ContentBytes)
				if err != nil || string(data) != "%PDF-1.4" || a.Name != "c.pdf" || a.ContentType != "application/pdf" || a.Type != "#microsoft.graph.fileAttachment" {
					http.Error(w, "bad attachment", 400)
					return
				}
			}
			w.WriteHeader(http.StatusAccepted)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	s, err := NewMicrosoft(MicrosoftConfig{
		TenantID: "tenant", ClientID: "id", ClientSecret: "secret", From: "from@example.com",
		TokenURL: srv.URL + "/token", APIURL: srv.URL + "/sendMail",
	})
	if err != nil {
		t.Fatal(err)
	}
	m := models.OutboxMail{Recipient: "to@example.com", Subject: "Hi", Body: "<p>Hello</p>"}
	for i := 0; i < 2; i++ {
		if err := s.Send(m); err != nil {
			t.Fatal(err)
		}
		m.Attachments = []models.Attachment{{Name: "c.pdf", ContentType: "application/pdf", Data: []byte("%PDF-1.4")}}
	}
	if tokenCalls.Load() != 1 || sendCalls.Load() != 2 {
		t.Fatalf("token calls %d send calls %d", tokenCalls.Load(), sendCalls.Load())
	}
	if _, err := NewMicrosoft(MicrosoftConfig{}); err == nil {
		t.Fatal("expected an error for empty Microsoft config")
	}
}

func TestEmailConfigAndSwitch(t *testing.T) {
	if (EmailConfig{Adapter: AdapterGmail, Gmail: GmailConfig{ClientID: "id"}}).Enabled() {
		t.Fatal("incomplete Gmail config reported enabled")
	}
	if err := (EmailConfig{Adapter: "carrier-pigeon"}).Validate(); err == nil {
		t.Fatal("unknown adapter accepted")
	}
	if err := (EmailConfig{Adapter: AdapterGmail, Gmail: GmailConfig{ClientID: "id"}}).Validate(); err == nil {
		t.Fatal("incomplete Gmail config validated")
	}
	if err := (EmailConfig{Adapter: AdapterMicrosoft, Microsoft: MicrosoftConfig{TenantID: "t"}}).Validate(); err == nil {
		t.Fatal("incomplete Microsoft config validated")
	}

	rec := &recSender{}
	sw := NewSwitch(rec)
	if err := sw.Configure(EmailConfig{Adapter: AdapterSMTP}, log.New(io.Discard, "", 0)); err != nil {
		t.Fatal(err)
	}
	// Falls back to logging without SMTP configured; Send must not panic.
	if err := sw.Send(models.OutboxMail{Recipient: "x@example.com", Subject: "s", Body: "b"}); err != nil {
		t.Fatal(err)
	}
	// A complete SMTP config swaps the sender in.
	sw2 := NewSwitch(LogSender{Logger: log.New(io.Discard, "", 0)})
	if err := sw2.Configure(EmailConfig{Adapter: AdapterSMTP, SMTP: Config{Host: "localhost", Port: 2525, From: "a@b.c", TLS: "none"}}, nil); err != nil {
		t.Fatal(err)
	}
	if _, ok := sw2.sender.(*SMTP); !ok {
		t.Fatalf("SMTP sender not installed: %T", sw2.sender)
	}
	// Clearing the settings goes back to the sender the server started with:
	// mail bodies stay out of a server's log, and a demo keeps discarding.
	if err := sw2.Configure(EmailConfig{Adapter: AdapterSMTP}, nil); err != nil {
		t.Fatal(err)
	}
	if ls, ok := sw2.sender.(LogSender); !ok || ls.Bodies {
		t.Fatalf("fallback: %#v", sw2.sender)
	}
	sw3 := NewSwitch(DiscardSender{})
	if err := sw3.Configure(EmailConfig{Adapter: AdapterSMTP}, log.New(io.Discard, "", 0)); err != nil {
		t.Fatal(err)
	}
	if _, ok := sw3.sender.(DiscardSender); !ok {
		t.Fatalf("demo fallback: %T", sw3.sender)
	}
}
