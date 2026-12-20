package billing

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

// PaymentProvider is the boundary to a payment gateway. The platform never
// sees card or bank details: the provider hosts checkout, and tells us the
// result by a signed webhook. Credits are only ever granted from a verified
// webhook, never from a browser redirect or a client's claim.
//
// To add a real gateway (Razorpay is the usual choice in India) implement
// this interface, register it in NewProvider, and set PAYMENT_PROVIDER and
// the secrets it needs; see ADR 0013 for the checklist.
type PaymentProvider interface {
	// Name is stored on each purchase; ^[a-z][a-z0-9_]{0,19}$.
	Name() string
	// CreateOrder asks the gateway for a payable order. Receipt is our
	// purchase id: the gateway echoes it back and shows it on statements.
	CreateOrder(ctx context.Context, in OrderInput) (Order, error)
	// ParseWebhook authenticates a delivery and extracts the event. It must
	// fail on a bad or missing signature, comparing in constant time. It
	// returns (nil, nil) for an authentic event the platform does not act on.
	ParseWebhook(h http.Header, body []byte) (*WebhookEvent, error)
}

// OrderInput is what a provider needs to open an order.
type OrderInput struct {
	Receipt     string // our purchase id
	AmountPaise int64
	Currency    string // always "INR"
}

// Order is the provider's answer.
type Order struct {
	ID string // provider's order id, unique per provider
	// Checkout carries what the browser needs to open the provider's hosted
	// checkout (a URL, or the public key id and order id for a script). It
	// holds no secret.
	Checkout map[string]string
}

// WebhookEvent is a verified provider event.
type WebhookEvent struct {
	ID          string // unique per delivery attempt group; our dedupe key
	Type        string
	OrderID     string
	AmountPaise int64
	Currency    string
	Outcome     Outcome
}

// Outcome is what an event means for the order.
type Outcome int

// Outcomes.
const (
	OutcomeIgnore Outcome = iota
	OutcomePaid
	OutcomeFailed
)

// ErrBadSignature is returned for an unauthentic webhook.
var ErrBadSignature = errors.New("billing: webhook signature is not valid")

// NewProvider builds the provider called name. "" means payments are off.
func NewProvider(name, webhookSecret string) (PaymentProvider, error) {
	switch name {
	case "":
		return nil, nil
	case "stub":
		if len(webhookSecret) < 32 {
			return nil, errors.New("billing: the stub provider needs a webhook secret of at least 32 characters")
		}
		return NewStubProvider(webhookSecret), nil
	default:
		return nil, fmt.Errorf("billing: unknown payment provider %q (have stub)", name)
	}
}

// StubProvider is a stand-in gateway for development, tests and demos. It
// charges no money: "payment" is a webhook someone signs with the shared
// secret. Config refuses it in production.
type StubProvider struct{ secret []byte }

// StubSignatureHeader carries the hex HMAC-SHA256 of the body.
const StubSignatureHeader = "X-Stub-Signature"

// NewStubProvider returns a stub that verifies webhooks with secret.
func NewStubProvider(secret string) *StubProvider { return &StubProvider{secret: []byte(secret)} }

// Name implements PaymentProvider.
func (*StubProvider) Name() string { return "stub" }

// CreateOrder implements PaymentProvider.
func (*StubProvider) CreateOrder(_ context.Context, in OrderInput) (Order, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return Order{}, err
	}
	return Order{ID: "stub_order_" + hex.EncodeToString(b[:]), Checkout: map[string]string{"mode": "stub"}}, nil
}

// stubEvent is the stub's webhook body.
type stubEvent struct {
	ID          string `json:"id"`
	Type        string `json:"type"` // payment.captured | payment.failed
	OrderID     string `json:"orderId"`
	AmountPaise int64  `json:"amountPaise"`
	Currency    string `json:"currency"`
}

// Sign returns the signature header value for body (tests and the dev CLI).
func (p *StubProvider) Sign(body []byte) string {
	m := hmac.New(sha256.New, p.secret)
	m.Write(body)
	return hex.EncodeToString(m.Sum(nil))
}

// ParseWebhook implements PaymentProvider.
func (p *StubProvider) ParseWebhook(h http.Header, body []byte) (*WebhookEvent, error) {
	got, err := hex.DecodeString(strings.TrimSpace(h.Get(StubSignatureHeader)))
	if err != nil || !hmac.Equal(got, mustDecode(p.Sign(body))) {
		return nil, ErrBadSignature
	}
	var ev stubEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.OrderID == "" {
		return nil, fmt.Errorf("billing: malformed webhook body")
	}
	out := &WebhookEvent{ID: ev.ID, Type: ev.Type, OrderID: ev.OrderID, AmountPaise: ev.AmountPaise, Currency: ev.Currency}
	switch ev.Type {
	case "payment.captured":
		out.Outcome = OutcomePaid
	case "payment.failed":
		out.Outcome = OutcomeFailed
	default:
		return nil, nil
	}
	return out, nil
}

func mustDecode(s string) []byte {
	b, _ := hex.DecodeString(s)
	return b
}
