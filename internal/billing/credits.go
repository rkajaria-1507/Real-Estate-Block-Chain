package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Credit entry kinds (portal.credit_entry.kind).
const (
	KindGrant      = "grant"      // staff gift or pilot allowance (+)
	KindPurchase   = "purchase"   // paid for through a payment provider (+)
	KindUnlock     = "unlock"     // spent on a document (-)
	KindRefund     = "refund"     // returned after a mistake or a withdrawn document (+)
	KindExpiry     = "expiry"     // lapsed (-)
	KindAdjustment = "adjustment" // staff correction, either direction; needs a reason
)

// CreditUnit is the price unit credits are quoted and charged in.
const CreditUnit = "credit"

// ErrInsufficient is returned when an entry would take a balance below zero.
var ErrInsufficient = errors.New("billing: insufficient credits")

// Entry is one row of an organisation's credit ledger.
type Entry struct {
	ID             uuid.UUID  `json:"id"`
	Kind           string     `json:"kind"`
	Amount         int64      `json:"amount"`
	BalanceAfter   int64      `json:"balanceAfter"`
	Reference      *string    `json:"reference"`
	Reason         *string    `json:"reason"`
	ActorID        *uuid.UUID `json:"actorId"`
	CreatedAt      time.Time  `json:"createdAt"`
	Seq            int64      `json:"-"` // apply order within the organisation; the list cursor
	IdempotencyKey string     `json:"-"`
}

// NewEntry describes a change to apply with ApplyEntry.
type NewEntry struct {
	OrganisationID uuid.UUID
	Kind           string
	Amount         int64 // signed; the sign must match Kind (the database checks it too)
	Reference      string
	Reason         string
	ActorID        *uuid.UUID
	IdempotencyKey string
}

// ApplyEntry appends an entry and moves the balance, inside tx.
//
// It is idempotent: a second call with the same organisation and key returns
// the first entry unchanged and moves nothing (replayed = true). A replay
// that disagrees with the original on kind or amount is a client bug and
// fails loudly instead of silently returning something else.
//
// Concurrency: the account row is locked FOR UPDATE before the balance is
// read, so two spends cannot both see the same balance. The database trigger
// credit_entry_apply refuses any entry that does not follow from the locked
// balance, so a caller that forgot the lock fails instead of corrupting it.
func ApplyEntry(ctx context.Context, tx pgx.Tx, n NewEntry) (e Entry, replayed bool, err error) {
	if n.Amount == 0 {
		return Entry{}, false, apperr.Invalid("amount must not be zero")
	}
	// Create the account lazily. DO NOTHING keeps this safe under races.
	if _, err := tx.Exec(ctx, `INSERT INTO portal.credit_account (organisation_id) VALUES ($1)
	                           ON CONFLICT DO NOTHING`, n.OrganisationID); err != nil {
		return Entry{}, false, err
	}
	var balance int64
	if err := tx.QueryRow(ctx, `SELECT balance FROM portal.credit_account
	                             WHERE organisation_id = $1 FOR UPDATE`, n.OrganisationID).Scan(&balance); err != nil {
		return Entry{}, false, err
	}
	// Replay check happens under the lock, so a concurrent first delivery has
	// either committed (we see it) or is waiting behind us.
	prev, err := entryByKey(ctx, tx, n.OrganisationID, n.IdempotencyKey)
	if err != nil {
		return Entry{}, false, err
	}
	if prev != nil {
		if prev.Kind != n.Kind || prev.Amount != n.Amount {
			return Entry{}, false, apperr.Conflict("this Idempotency-Key was already used for a different credit change").
				WithCode("idempotency_key_reused")
		}
		return *prev, true, nil
	}
	after := balance + n.Amount
	if after < 0 {
		return Entry{}, false, ErrInsufficient
	}
	e = Entry{ID: ids.New(), Kind: n.Kind, Amount: n.Amount, BalanceAfter: after, ActorID: n.ActorID, IdempotencyKey: n.IdempotencyKey}
	err = tx.QueryRow(ctx, `
		INSERT INTO portal.credit_entry (id, organisation_id, kind, amount, balance_after, reference, reason, actor_id, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,NULLIF($6,''),NULLIF($7,''),$8,$9)
		RETURNING seq, created_at, reference, reason`,
		e.ID, n.OrganisationID, n.Kind, n.Amount, after, n.Reference, n.Reason, n.ActorID, n.IdempotencyKey).
		Scan(&e.Seq, &e.CreatedAt, &e.Reference, &e.Reason)
	if err != nil {
		return Entry{}, false, fmt.Errorf("billing: append credit entry: %w", err)
	}
	return e, false, nil
}

func entryByKey(ctx context.Context, q db.DBTX, org uuid.UUID, key string) (*Entry, error) {
	var e Entry
	err := q.QueryRow(ctx, `SELECT id, seq, kind, amount, balance_after, reference, reason, actor_id, created_at, idempotency_key
	                          FROM portal.credit_entry WHERE organisation_id = $1 AND idempotency_key = $2`, org, key).
		Scan(&e.ID, &e.Seq, &e.Kind, &e.Amount, &e.BalanceAfter, &e.Reference, &e.Reason, &e.ActorID, &e.CreatedAt, &e.IdempotencyKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &e, err
}

// Balance reads an organisation's balance (0 when it has no account yet).
func Balance(ctx context.Context, q db.DBTX, org uuid.UUID) (int64, error) {
	var b int64
	err := q.QueryRow(ctx, `SELECT balance FROM portal.credit_account WHERE organisation_id = $1`, org).Scan(&b)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return b, err
}

// Credits is the balance-based pricing policy: every unlock costs a flat
// number of credits, taken from the organisation's balance.
//
// A flat price is the simplest thing that can be demonstrated. Pricing by
// source system, by record age or by organisation kind is a change to
// PriceFor only; the ledger underneath does not care.
type Credits struct {
	// PerUnlock is the number of credits one unlock costs. Zero makes every
	// unlock free but still recorded under this policy.
	PerUnlock int64
}

// Name implements Policy.
func (Credits) Name() string { return "credits" }

// PriceFor is the price of one unlock.
func (c Credits) PriceFor(Request) int64 { return c.PerUnlock }

// Quote implements Policy. It reads the balance without locking: the answer
// is advice for the UI, and Charge re-checks under the lock.
func (c Credits) Quote(ctx context.Context, q db.DBTX, req Request) (Quote, error) {
	price := c.PriceFor(req)
	out := Quote{Allowed: true, PriceMinor: price, PriceUnit: CreditUnit, Description: describeCredits(price)}
	bal, err := Balance(ctx, q, req.OrganisationID)
	if err != nil {
		return Quote{}, err
	}
	if bal < price {
		out.Allowed = false
		out.DenyReason = fmt.Sprintf("Your organisation has %d %s and this document costs %d. Add credits to open it.",
			bal, plural(bal), price)
	}
	return out, nil
}

// Charge implements Policy. It runs inside the unlock transaction after the
// entitlement row exists, so a duplicate unlock has already been turned away
// and the entry key (one per organisation and document) is only ever used
// once. The entry references the entitlement for audit.
func (c Credits) Charge(ctx context.Context, tx pgx.Tx, req Request, q Quote) (Charge, error) {
	if q.PriceUnit != CreditUnit {
		return Charge{}, fmt.Errorf("billing: credits policy asked to charge a %q quote", q.PriceUnit)
	}
	if q.PriceMinor == 0 {
		return Charge{PriceMinor: 0, PriceUnit: CreditUnit}, nil
	}
	actor := req.ActorID
	e, _, err := ApplyEntry(ctx, tx, NewEntry{
		OrganisationID: req.OrganisationID, Kind: KindUnlock, Amount: -q.PriceMinor,
		Reference: req.EntitlementID.String(), ActorID: &actor,
		IdempotencyKey: "unlock:" + req.SnapshotID.String(),
	})
	if errors.Is(err, ErrInsufficient) {
		// Lost a race with another spend between Quote and Charge. Rolls the
		// whole unlock back, entitlement included.
		return Charge{}, apperr.Forbidden("Your organisation does not have enough credits to open this document.").
			WithCode("insufficient_credits")
	}
	if err != nil {
		return Charge{}, err
	}
	return Charge{PriceMinor: q.PriceMinor, PriceUnit: CreditUnit, Ref: e.ID.String()}, nil
}

func plural(n int64) string {
	if n == 1 {
		return "credit"
	}
	return "credits"
}

func describeCredits(price int64) string {
	switch price {
	case 0:
		return "No credits needed"
	default:
		return fmt.Sprintf("%d %s", price, plural(price))
	}
}
