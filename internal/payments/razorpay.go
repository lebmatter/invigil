// Package payments talks to the Razorpay payment gateway.
//
// Card and bank details never reach this application: the candidate pays in
// Razorpay's own checkout, and all that comes back is an order id, a payment
// id and a signature over the two.
package payments

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Config is the [payments] section of the config file. The secret comes
// from the environment (INVIGIL_PAYMENTS__KEY_SECRET), never from the
// database or the admin page.
type Config struct {
	KeyID     string `koanf:"key_id"`
	KeySecret string `koanf:"key_secret"`
	// BaseURL is the gateway's API root. Defaults to Razorpay's.
	BaseURL string `koanf:"base_url"`
}

const defaultBaseURL = "https://api.razorpay.com"

// Client creates orders and checks payment signatures.
type Client struct {
	cfg  Config
	http *http.Client
}

// New builds a client. With no key it is disabled: Enabled reports false
// and CreateOrder fails.
func New(cfg Config) (*Client, error) {
	cfg.BaseURL = strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = defaultBaseURL
	}
	if (cfg.KeyID == "") != (cfg.KeySecret == "") {
		return nil, errors.New("payments: key_id and key_secret must be set together")
	}
	if cfg.KeyID != "" && !strings.HasPrefix(cfg.BaseURL, "https://") && !isLoopback(cfg.BaseURL) {
		return nil, errors.New("payments: base_url must use https")
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: 30 * time.Second}}, nil
}

// isLoopback allows a plain-HTTP gateway on this machine, which is what
// tests use.
func isLoopback(u string) bool {
	return strings.HasPrefix(u, "http://127.0.0.1:") || strings.HasPrefix(u, "http://localhost:")
}

// Enabled reports whether the gateway's keys are configured.
func (c *Client) Enabled() bool { return c != nil && c.cfg.KeyID != "" && c.cfg.KeySecret != "" }

// KeyID is the public key the checkout page needs.
func (c *Client) KeyID() string {
	if c == nil {
		return ""
	}
	return c.cfg.KeyID
}

// CreateOrder opens an order for amount (in the currency's smallest unit)
// and returns the gateway's order id. receipt is our own reference for the
// order; nothing about the payer is sent.
func (c *Client) CreateOrder(ctx context.Context, amount int64, currency, receipt string) (string, error) {
	if !c.Enabled() {
		return "", errors.New("payments: gateway is not configured")
	}
	if amount <= 0 {
		return "", errors.New("payments: amount must be positive")
	}
	body, err := json.Marshal(map[string]any{"amount": amount, "currency": currency, "receipt": receipt})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.BaseURL+"/v1/orders", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.SetBasicAuth(c.cfg.KeyID, c.cfg.KeySecret)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("payments: creating order: %w", err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("payments: reading order response: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		// The body is not put in the error: it ends up in logs.
		return "", fmt.Errorf("payments: gateway answered %d", res.StatusCode)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.ID == "" {
		return "", errors.New("payments: gateway sent no order id")
	}
	return out.ID, nil
}

// VerifySignature checks the signature the checkout returns for a payment:
// HMAC-SHA256 of "order_id|payment_id" under the key secret, as the gateway
// specifies. The comparison takes the same time whatever the input.
func (c *Client) VerifySignature(orderID, paymentID, signature string) bool {
	if !c.Enabled() || orderID == "" || paymentID == "" || signature == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(c.cfg.KeySecret))
	mac.Write([]byte(orderID + "|" + paymentID))
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(strings.ToLower(strings.TrimSpace(signature))))
}
