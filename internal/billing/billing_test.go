package billing

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
)

func TestStubWebhookAuthentication(t *testing.T) {
	const secret = "0123456789abcdef0123456789abcdef" // gitleaks:allow (test-only)
	p := NewStubProvider(secret)
	body := []byte(`{"id":"e1","type":"payment.captured","orderId":"o1","amountPaise":100,"currency":"INR"}`)

	h := http.Header{}
	h.Set(StubSignatureHeader, p.Sign(body))
	ev, err := p.ParseWebhook(h, body)
	if err != nil || ev == nil || ev.Outcome != OutcomePaid || ev.OrderID != "o1" || ev.AmountPaise != 100 {
		t.Fatalf("valid delivery: %+v %v", ev, err)
	}

	// Any change to the body invalidates the signature.
	tampered := []byte(strings.Replace(string(body), `"amountPaise":100`, `"amountPaise":1`, 1))
	if _, err := p.ParseWebhook(h, tampered); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("tampered body: %v", err)
	}
	for name, sig := range map[string]string{"empty": "", "not hex": "zz", "short": "00", "upper-case of a valid one differs only in case": strings.ToUpper(p.Sign(body)) + "00"} {
		g := http.Header{}
		g.Set(StubSignatureHeader, sig)
		if _, err := p.ParseWebhook(g, body); !errors.Is(err, ErrBadSignature) {
			t.Errorf("%s: err = %v, want bad signature", name, err)
		}
	}
	// Upper-case hex of the right MAC is the same bytes and is accepted.
	g := http.Header{}
	g.Set(StubSignatureHeader, strings.ToUpper(p.Sign(body)))
	if _, err := p.ParseWebhook(g, body); err != nil {
		t.Errorf("upper-case hex: %v", err)
	}

	// An authentic event of a type nobody acts on is not an error.
	other := []byte(`{"id":"e2","type":"order.paid_out","orderId":"o1"}`)
	g.Set(StubSignatureHeader, p.Sign(other))
	if ev, err := p.ParseWebhook(g, other); ev != nil || err != nil {
		t.Fatalf("ignorable event: %+v %v", ev, err)
	}
	// Authentic but malformed.
	bad := []byte(`{"type":"payment.captured"}`)
	g.Set(StubSignatureHeader, p.Sign(bad))
	if _, err := p.ParseWebhook(g, bad); err == nil || errors.Is(err, ErrBadSignature) {
		t.Fatalf("malformed body: %v", err)
	}
}

func TestNewProvider(t *testing.T) {
	if p, err := NewProvider("", ""); p != nil || err != nil {
		t.Fatalf("off: %v %v", p, err)
	}
	if _, err := NewProvider("stub", "short"); err == nil {
		t.Fatal("stub with a short secret must be refused")
	}
	if _, err := NewProvider("paypal", strings.Repeat("x", 40)); err == nil {
		t.Fatal("unknown provider must be refused")
	}
	p, err := NewProvider("stub", strings.Repeat("x", 40))
	if err != nil || p.Name() != "stub" {
		t.Fatalf("stub: %v %v", p, err)
	}
	a, _ := p.CreateOrder(context.Background(), OrderInput{Receipt: "r", AmountPaise: 1, Currency: "INR"})
	b, _ := p.CreateOrder(context.Background(), OrderInput{Receipt: "r", AmountPaise: 1, Currency: "INR"})
	if a.ID == "" || a.ID == b.ID {
		t.Fatalf("order ids must be unique: %q %q", a.ID, b.ID)
	}
}

func TestRegistryHasBothPolicies(t *testing.T) {
	r := NewRegistry(Credits{PerUnlock: 3})
	for _, n := range []string{"free", "credits"} {
		p, err := r.Get(n)
		if err != nil || p.Name() != n {
			t.Fatalf("%s: %v %v", n, p, err)
		}
	}
	if _, err := r.Get("subscription"); err == nil {
		t.Fatal("unknown policy must fail")
	}
}
