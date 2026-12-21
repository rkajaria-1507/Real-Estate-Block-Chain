// Package billing decides what unlocking a document costs and settles it.
//
// Pricing is NOT decided (four or more models are being explored: credits,
// prepaid tiers for lawyers, per-property packs, subscriptions, a one-time
// buyer fee, express fees...). So nothing outside this package knows about
// money. The document service asks a Policy two questions:
//
//  1. Quote: what would unlocking this document cost this organisation,
//     and is it allowed at all? (no side effects; shown in the UI)
//  2. Charge: settle exactly that quote, inside the unlock transaction.
//
// A new pricing model is a new Policy implementation plus, if it needs state
// (a credit balance, a subscription period), its own migration. The
// entitlement row stores the policy name and what it charged, so switching
// policies never rewrites past unlocks.
//
// Only the Free policy is built, matching the co-founders' decision that the
// prototype charges nothing.
package billing

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

// Request describes one unlock.
type Request struct {
	OrganisationID uuid.UUID
	OrgKind        string
	ActorID        uuid.UUID
	SnapshotID     uuid.UUID
	EntitlementID  uuid.UUID // the entitlement being created; set for Charge, zero for Quote
	SourceSystem   string
	RecordAsOf     time.Time
	IdempotencyKey string
}

// Quote is a policy's answer to "what would this cost?".
//
// BUG FIXED: the fields had no JSON tags, so GET /documents/{id}/quote
// answered {"Allowed":...} while the contract said {"allowed":...}.
type Quote struct {
	Allowed     bool   `json:"allowed"`
	DenyReason  string `json:"denyReason,omitempty"`  // shown to the user when !Allowed; must follow ADR 0004 wording
	PriceMinor  int64  `json:"priceMinor"`            // integer minor units of PriceUnit; never floats
	PriceUnit   string `json:"priceUnit"`             // e.g. "none", "credit", "inr_paise"
	Description string `json:"description,omitempty"` // short human text, e.g. "Free during the pilot"
}

// Charge is what a policy recorded when settling.
type Charge struct {
	PriceMinor int64
	PriceUnit  string
	Ref        string // policy-specific reference (ledger row, invoice id...)
}

// Policy is a pricing model.
type Policy interface {
	// Name is stored on every entitlement; it must be stable and match
	// ^[a-z][a-z0-9_]{0,39}$.
	Name() string
	// Quote must not write anything.
	Quote(ctx context.Context, q db.DBTX, req Request) (Quote, error)
	// Charge runs inside the unlock transaction, after the entitlement row
	// has been inserted (so a concurrent duplicate unlock has already lost the
	// unique-constraint race and never reaches Charge). It must charge exactly
	// quote, or return an error, which rolls the whole unlock back. Any balance
	// it touches must be locked (SELECT ... FOR UPDATE) to prevent overspend.
	Charge(ctx context.Context, tx pgx.Tx, req Request, quote Quote) (Charge, error)
}

// Free grants every unlock at no cost.
type Free struct{}

// Name implements Policy.
func (Free) Name() string { return "free" }

// Quote implements Policy.
func (Free) Quote(context.Context, db.DBTX, Request) (Quote, error) {
	return Quote{Allowed: true, PriceMinor: 0, PriceUnit: "none", Description: "Free during the pilot"}, nil
}

// Charge implements Policy.
func (Free) Charge(_ context.Context, _ pgx.Tx, _ Request, q Quote) (Charge, error) {
	return Charge{PriceMinor: q.PriceMinor, PriceUnit: q.PriceUnit}, nil
}

// Registry maps policy names to implementations.
type Registry struct{ policies map[string]Policy }

// NewRegistry registers the built-in policies.
func NewRegistry(extra ...Policy) *Registry {
	r := &Registry{policies: map[string]Policy{}}
	for _, p := range append([]Policy{Free{}}, extra...) {
		r.policies[p.Name()] = p
	}
	return r
}

// Get returns the policy called name.
func (r *Registry) Get(name string) (Policy, error) {
	p, ok := r.policies[name]
	if !ok {
		names := make([]string, 0, len(r.policies))
		for n := range r.policies {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, fmt.Errorf("billing: unknown policy %q (have %v)", name, names)
	}
	return p, nil
}
