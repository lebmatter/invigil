package testutil

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// Gateway is a fake payment gateway. Orders are numbered; the signature of
// a payment is Sign(order, payment).
type Gateway struct {
	mu sync.Mutex
	// Off makes the gateway report itself as not configured.
	Off bool
	// Fail makes CreateOrder fail, as when the provider is down.
	Fail bool
	// Orders records every order created.
	Orders []GatewayOrder
}

// GatewayOrder is one order the fake gateway was asked for.
type GatewayOrder struct {
	ID       string
	Amount   int64
	Currency string
	Receipt  string
}

// NewGateway returns an enabled fake gateway.
func NewGateway() *Gateway { return &Gateway{} }

func (g *Gateway) Enabled() bool { return !g.Off }
func (g *Gateway) KeyID() string { return "rzp_test_placeholder" }

func (g *Gateway) CreateOrder(_ context.Context, amount int64, currency, receipt string) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.Fail {
		return "", errors.New("gateway down")
	}
	id := fmt.Sprintf("order_%d", len(g.Orders)+1)
	g.Orders = append(g.Orders, GatewayOrder{ID: id, Amount: amount, Currency: currency, Receipt: receipt})
	return id, nil
}

// Sign is the signature this gateway gives a payment.
func (g *Gateway) Sign(orderID, paymentID string) string { return "sig:" + orderID + ":" + paymentID }

func (g *Gateway) VerifySignature(orderID, paymentID, signature string) bool {
	return signature == g.Sign(orderID, paymentID)
}
