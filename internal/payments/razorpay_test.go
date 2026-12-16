package payments_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/payments"
)

// Throwaway values for the fake gateway; nothing real.
const (
	testKeyID  = "rzp_test_placeholder"
	testSecret = "placeholder-secret-for-tests"
)

func sign(orderID, paymentID string) string {
	mac := hmac.New(sha256.New, []byte(testSecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	return hex.EncodeToString(mac.Sum(nil))
}

func TestConfig(t *testing.T) {
	c, err := payments.New(payments.Config{})
	if err != nil || c.Enabled() || c.KeyID() != "" {
		t.Fatalf("no keys: %v enabled=%v", err, c.Enabled())
	}
	if _, err := c.CreateOrder(context.Background(), 100, "INR", "r"); err == nil {
		t.Fatal("a disabled client created an order")
	}
	if c.VerifySignature("o", "p", sign("o", "p")) {
		t.Fatal("a disabled client verified a signature")
	}
	var none *payments.Client
	if none.Enabled() || none.KeyID() != "" {
		t.Fatal("nil client is enabled")
	}
	if _, err := payments.New(payments.Config{KeyID: testKeyID}); err == nil {
		t.Fatal("a key without its secret was accepted")
	}
	// The gateway is only ever reached over TLS.
	if _, err := payments.New(payments.Config{KeyID: testKeyID, KeySecret: testSecret, BaseURL: "http://gateway.example.com"}); err == nil {
		t.Fatal("a plain-http gateway was accepted")
	}
	c, err = payments.New(payments.Config{KeyID: testKeyID, KeySecret: testSecret})
	if err != nil || !c.Enabled() || c.KeyID() != testKeyID {
		t.Fatalf("configured: %v", err)
	}
}

func TestCreateOrder(t *testing.T) {
	var got map[string]any
	status, reply := 200, `{"id":"order_123"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != testKeyID || pass != testSecret || r.URL.Path != "/v1/orders" || r.Method != http.MethodPost {
			http.Error(w, "bad request", http.StatusUnauthorized)
			return
		}
		raw, _ := io.ReadAll(r.Body)
		got = nil
		_ = json.Unmarshal(raw, &got)
		w.WriteHeader(status)
		io.WriteString(w, reply)
	}))
	defer srv.Close()
	c, err := payments.New(payments.Config{KeyID: testKeyID, KeySecret: testSecret, BaseURL: srv.URL + "/"})
	if err != nil {
		t.Fatal(err)
	}

	id, err := c.CreateOrder(context.Background(), 49900, "INR", "pay_abc")
	if err != nil || id != "order_123" {
		t.Fatalf("order: %q %v", id, err)
	}
	// Amount, currency and our reference: nothing about the payer.
	if len(got) != 3 || got["amount"] != float64(49900) || got["currency"] != "INR" || got["receipt"] != "pay_abc" {
		t.Fatalf("sent: %v", got)
	}

	if _, err := c.CreateOrder(context.Background(), 0, "INR", "r"); err == nil {
		t.Fatal("a zero amount was accepted")
	}
	status, reply = 400, `{"error":{"description":"details the logs should not carry"}}`
	_, err = c.CreateOrder(context.Background(), 100, "INR", "r")
	if err == nil || strings.Contains(err.Error(), "details") {
		t.Fatalf("gateway error: %v", err)
	}
	status, reply = 200, `{}`
	if _, err := c.CreateOrder(context.Background(), 100, "INR", "r"); err == nil {
		t.Fatal("an answer without an order id was accepted")
	}
	srv.Close()
	if _, err := c.CreateOrder(context.Background(), 100, "INR", "r"); err == nil {
		t.Fatal("no error with the gateway down")
	}
}

func TestVerifySignature(t *testing.T) {
	c, err := payments.New(payments.Config{KeyID: testKeyID, KeySecret: testSecret})
	if err != nil {
		t.Fatal(err)
	}
	good := sign("order_1", "pay_1")
	if !c.VerifySignature("order_1", "pay_1", good) || !c.VerifySignature("order_1", "pay_1", strings.ToUpper(good)) {
		t.Fatal("a good signature was refused")
	}
	for name, tc := range map[string][3]string{
		"another order":   {"order_2", "pay_1", good},
		"another payment": {"order_1", "pay_2", good},
		"empty":           {"order_1", "pay_1", ""},
		"garbage":         {"order_1", "pay_1", "not-a-signature"},
		"no order":        {"", "pay_1", good},
		"shifted fields":  {"order_1|pay", "_1", good},
	} {
		if c.VerifySignature(tc[0], tc[1], tc[2]) {
			t.Errorf("%s: signature accepted", name)
		}
	}
	other, _ := payments.New(payments.Config{KeyID: testKeyID, KeySecret: "another-placeholder"})
	if other.VerifySignature("order_1", "pay_1", good) {
		t.Fatal("a signature made with another secret was accepted")
	}
}
