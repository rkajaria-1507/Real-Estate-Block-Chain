package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/ledger"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/ids"
)

// Service is everything around the credit ledger that is not the unlock path:
// balances, history, staff adjustments, packs, and buying credits.
//
// It works whatever BILLING_POLICY is. Loading credits before switching the
// policy to "credits" is a supported way to roll the model out.
type Service struct {
	pool       *pgxpool.Pool
	provider   PaymentProvider // nil: purchases are off
	policyName string
	log        *slog.Logger
}

// NewService builds the service. provider may be nil.
func NewService(pool *pgxpool.Pool, provider PaymentProvider, activePolicy string, log *slog.Logger) *Service {
	return &Service{pool: pool, provider: provider, policyName: activePolicy, log: log}
}

// Account is an organisation's credit position.
type Account struct {
	OrganisationID  uuid.UUID `json:"organisationId"`
	Balance         int64     `json:"balance"`
	ActivePolicy    string    `json:"activePolicy"`    // what unlocking charges today: free | credits
	PaymentsEnabled bool      `json:"paymentsEnabled"` // can this deployment sell credits at all
}

// visible reports whether p may see organisation org's credits. Anything else
// is "not found", so the existence of another organisation is not revealed.
func visible(p *auth.Principal, org uuid.UUID) error {
	if p.Can(auth.PermBillingManage) {
		return nil
	}
	if org != p.OrgID || !p.Can(auth.PermBillingView) {
		return apperr.NotFound("organisation not found")
	}
	return nil
}

// Account returns the balance of org.
func (s *Service) Account(ctx context.Context, p *auth.Principal, org uuid.UUID) (Account, error) {
	if err := visible(p, org); err != nil {
		return Account{}, err
	}
	if err := s.orgExists(ctx, s.pool, org); err != nil {
		return Account{}, err
	}
	bal, err := Balance(ctx, s.pool, org)
	if err != nil {
		return Account{}, err
	}
	return Account{OrganisationID: org, Balance: bal, ActivePolicy: s.policyName, PaymentsEnabled: s.provider != nil}, nil
}

func (s *Service) orgExists(ctx context.Context, q db.DBTX, org uuid.UUID) error {
	var one int
	err := q.QueryRow(ctx, `SELECT 1 FROM registry.organisation WHERE id = $1`, org).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return apperr.NotFound("organisation not found")
	}
	return err
}

type seqKey struct {
	Seq int64 `json:"s"`
}

// Entries lists org's credit history, newest first.
func (s *Service) Entries(ctx context.Context, p *auth.Principal, org uuid.UUID, pp page.Params) (page.Page[Entry], error) {
	if err := visible(p, org); err != nil {
		return page.Page[Entry]{}, err
	}
	var k seqKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Entry]{}, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, seq, kind, amount, balance_after, reference, reason, actor_id, created_at, idempotency_key
		  FROM portal.credit_entry
		 WHERE organisation_id = $1 AND (NOT $2::boolean OR seq < $3)
		 ORDER BY seq DESC LIMIT $4`, org, has, k.Seq, pp.Fetch())
	if err != nil {
		return page.Page[Entry]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Entry, error) {
		var e Entry
		err := r.Scan(&e.ID, &e.Seq, &e.Kind, &e.Amount, &e.BalanceAfter, &e.Reference, &e.Reason, &e.ActorID, &e.CreatedAt, &e.IdempotencyKey)
		return e, err
	})
	if err != nil {
		return page.Page[Entry]{}, err
	}
	// Staff reasons are internal notes; customers see the kind and reference only.
	if !p.Can(auth.PermBillingManage) {
		for i := range l {
			l[i].Reason, l[i].ActorID = nil, nil
		}
	}
	return page.Build(l, pp, func(e Entry) any { return seqKey{Seq: e.Seq} }), nil
}

// AdjustInput is a staff change to a balance.
type AdjustInput struct {
	Kind   string `json:"kind"`   // grant | refund | adjustment | expiry
	Amount int64  `json:"amount"` // signed; must match the kind
	Reason string `json:"reason"` // required; internal note
}

// Adjust applies a staff entry to org and returns it. The Idempotency-Key
// makes a retried request harmless.
func (s *Service) Adjust(ctx context.Context, p *auth.Principal, org uuid.UUID, in AdjustInput, idemKey string) (Entry, bool, error) {
	if err := p.Require(auth.PermBillingManage); err != nil {
		return Entry{}, false, err
	}
	idemKey = strings.TrimSpace(idemKey)
	if len(idemKey) < 8 || len(idemKey) > 200 {
		return Entry{}, false, apperr.Invalid("Idempotency-Key must be 8 to 200 characters")
	}
	in.Reason = strings.TrimSpace(in.Reason)
	switch {
	case in.Reason == "" || len(in.Reason) > 500:
		return Entry{}, false, apperr.Invalid("reason is required (1 to 500 characters)")
	case in.Amount == 0 || in.Amount > maxAdjust || in.Amount < -maxAdjust:
		return Entry{}, false, apperr.Invalid("amount must be a non-zero whole number of credits, at most %d either way", maxAdjust)
	}
	switch in.Kind {
	case KindGrant, KindRefund:
		if in.Amount < 0 {
			return Entry{}, false, apperr.Invalid("a %s adds credits; use a positive amount", in.Kind)
		}
	case KindExpiry:
		if in.Amount > 0 {
			return Entry{}, false, apperr.Invalid("an expiry removes credits; use a negative amount")
		}
	case KindAdjustment:
	default:
		return Entry{}, false, apperr.Invalid("kind must be grant, refund, adjustment or expiry")
	}
	var out Entry
	var replayed bool
	err := db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		if err := s.orgExists(ctx, tx, org); err != nil {
			return err
		}
		actor := p.ActorID
		e, rep, err := ApplyEntry(ctx, tx, NewEntry{
			OrganisationID: org, Kind: in.Kind, Amount: in.Amount, Reason: in.Reason,
			ActorID: &actor, IdempotencyKey: idemKey,
		})
		if errors.Is(err, ErrInsufficient) {
			return apperr.Conflict("the organisation has fewer credits than that").WithCode("insufficient_credits")
		}
		if err != nil {
			return err
		}
		out, replayed = e, rep
		if rep {
			return nil
		}
		return appendLedger(ctx, tx, e, org, &actor)
	})
	return out, replayed, err
}

var packCode = regexp.MustCompile(`^[a-z][a-z0-9_]{1,39}$`)

// maxAdjust bounds a single staff entry so a typo cannot mint a fortune.
const maxAdjust = 100_000

// appendLedger records a credit event on the hash-chained ledger. The payload
// holds ids and numbers only. Unlocks are not appended here: their
// entitlement event already says what was spent.
func appendLedger(ctx context.Context, tx pgx.Tx, e Entry, org uuid.UUID, actor *uuid.UUID) error {
	ref := ""
	if e.Reference != nil {
		ref = *e.Reference
	}
	_, err := ledger.Append(ctx, tx, "credit_entry", e.ID, e.Kind, map[string]any{
		"id": e.ID.String(), "organisationId": org.String(), "kind": e.Kind,
		"amount": e.Amount, "balanceAfter": e.BalanceAfter, "reference": ref,
	}, actor)
	return err
}

// ---------------------------------------------------------------- packs

// Pack is something an organisation can buy.
type Pack struct {
	Code       string `json:"code"`
	Label      string `json:"label"`
	Credits    int64  `json:"credits"`
	PricePaise int64  `json:"pricePaise"`
	Currency   string `json:"currency"`
	IsActive   bool   `json:"isActive"`
}

// Packs lists packs: active ones for customers, all for staff.
func (s *Service) Packs(ctx context.Context, p *auth.Principal) ([]Pack, error) {
	if !p.Can(auth.PermBillingManage) && !p.Can(auth.PermBillingView) {
		return nil, apperr.Forbidden("you do not have access to billing")
	}
	rows, err := s.pool.Query(ctx, `SELECT code, label, credits, price_paise, currency, is_active
	                                  FROM portal.credit_pack WHERE is_active OR $1::boolean ORDER BY price_paise, code`,
		p.Can(auth.PermBillingManage))
	if err != nil {
		return nil, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Pack, error) {
		var k Pack
		err := r.Scan(&k.Code, &k.Label, &k.Credits, &k.PricePaise, &k.Currency, &k.IsActive)
		return k, err
	})
	if l == nil {
		l = []Pack{}
	}
	return l, err
}

// PackInput creates or replaces a pack.
type PackInput struct {
	Label      string `json:"label"`
	Credits    int64  `json:"credits"`
	PricePaise int64  `json:"pricePaise"`
	IsActive   bool   `json:"isActive"`
}

// PutPack creates or updates the pack called code. Existing purchases keep
// the credits and price they were made at.
func (s *Service) PutPack(ctx context.Context, p *auth.Principal, code string, in PackInput) (Pack, error) {
	if err := p.Require(auth.PermBillingManage); err != nil {
		return Pack{}, err
	}
	in.Label = strings.TrimSpace(in.Label)
	switch {
	case !packCode.MatchString(code):
		return Pack{}, apperr.Invalid("pack code must be 2 to 40 lower-case letters, digits or underscores, starting with a letter")
	case in.Label == "" || len([]rune(in.Label)) > 80:
		return Pack{}, apperr.Invalid("label must be 1 to 80 characters")
	case in.Credits < 1 || in.Credits > 1_000_000:
		return Pack{}, apperr.Invalid("credits must be between 1 and 1,000,000")
	case in.PricePaise < 100 || in.PricePaise > 100_000_000_00:
		return Pack{}, apperr.Invalid("pricePaise must be between 100 (1 rupee) and 10,00,00,000 (1 crore rupees)")
	}
	var k Pack
	err := s.pool.QueryRow(ctx, `
		INSERT INTO portal.credit_pack (code, label, credits, price_paise, is_active)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (code) DO UPDATE SET label = EXCLUDED.label, credits = EXCLUDED.credits,
		       price_paise = EXCLUDED.price_paise, is_active = EXCLUDED.is_active, updated_at = now()
		RETURNING code, label, credits, price_paise, currency, is_active`,
		code, in.Label, in.Credits, in.PricePaise, in.IsActive).
		Scan(&k.Code, &k.Label, &k.Credits, &k.PricePaise, &k.Currency, &k.IsActive)
	if err == nil {
		s.log.Info("credit pack saved", "pack", k.Code, "credits", k.Credits, "price_paise", k.PricePaise, "active", k.IsActive, "actor_id", p.ActorID.String())
	}
	return k, err
}

// ---------------------------------------------------------------- purchases

// Purchase is one attempt to buy a pack.
type Purchase struct {
	ID              uuid.UUID         `json:"id"`
	OrganisationID  uuid.UUID         `json:"organisationId"`
	PackCode        string            `json:"packCode"`
	Credits         int64             `json:"credits"`
	AmountPaise     int64             `json:"amountPaise"`
	Currency        string            `json:"currency"`
	Provider        string            `json:"provider"`
	ProviderOrderID string            `json:"providerOrderId"`
	Status          string            `json:"status"` // created | paid | failed
	Checkout        map[string]string `json:"checkout"`
	CreatedAt       time.Time         `json:"createdAt"`
	SettledAt       *time.Time        `json:"settledAt"`
}

const purchaseCols = `id, organisation_id, pack_code, credits, amount_paise, currency, provider, provider_order_id,
	status, checkout, created_at, settled_at`

func scanPurchase(r pgx.Row) (Purchase, error) {
	var k Purchase
	var raw []byte
	if err := r.Scan(&k.ID, &k.OrganisationID, &k.PackCode, &k.Credits, &k.AmountPaise, &k.Currency, &k.Provider,
		&k.ProviderOrderID, &k.Status, &raw, &k.CreatedAt, &k.SettledAt); err != nil {
		return k, err
	}
	k.Checkout = map[string]string{}
	return k, json.Unmarshal(raw, &k.Checkout)
}

// CreatePurchase opens a payable order for a pack. Only an organisation's
// admin may buy for it. A repeat with the same Idempotency-Key and pack
// returns the same purchase and opens no second order.
func (s *Service) CreatePurchase(ctx context.Context, p *auth.Principal, org uuid.UUID, packCode, idemKey string) (Purchase, bool, error) {
	if err := p.Require(auth.PermBillingPurchase); err != nil {
		return Purchase{}, false, err
	}
	if org != p.OrgID {
		return Purchase{}, false, apperr.NotFound("organisation not found")
	}
	idemKey = strings.TrimSpace(idemKey)
	if len(idemKey) < 8 || len(idemKey) > 200 {
		return Purchase{}, false, apperr.Invalid("Idempotency-Key must be 8 to 200 characters")
	}
	if s.provider == nil {
		return Purchase{}, false, apperr.New(apperr.KindUnavailable, "buying credits is not available yet").WithCode("payments_disabled")
	}
	if prev, err := s.purchaseByKey(ctx, s.pool, org, idemKey); err != nil || prev != nil {
		if err != nil {
			return Purchase{}, false, err
		}
		if prev.PackCode != packCode {
			return Purchase{}, false, apperr.Conflict("this Idempotency-Key was already used for a different pack").WithCode("idempotency_key_reused")
		}
		return *prev, true, nil
	}
	var pack Pack
	err := s.pool.QueryRow(ctx, `SELECT code, label, credits, price_paise, currency, is_active
	                               FROM portal.credit_pack WHERE code = $1`, packCode).
		Scan(&pack.Code, &pack.Label, &pack.Credits, &pack.PricePaise, &pack.Currency, &pack.IsActive)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !pack.IsActive) {
		return Purchase{}, false, apperr.NotFound("no such credit pack")
	}
	if err != nil {
		return Purchase{}, false, err
	}
	id := ids.New()
	// The gateway call is outside any transaction: never hold a database
	// connection across a network call. A crash after it leaves an unused
	// order at the gateway, which is harmless; the retry opens another.
	order, err := s.provider.CreateOrder(ctx, OrderInput{Receipt: id.String(), AmountPaise: pack.PricePaise, Currency: pack.Currency})
	if err != nil {
		s.log.Error("payment provider refused to open an order", "provider", s.provider.Name(), "err", err)
		return Purchase{}, false, apperr.New(apperr.KindUnavailable, "the payment provider could not be reached; try again shortly").
			WithCode("payments_unavailable")
	}
	checkout, _ := json.Marshal(order.Checkout)
	if order.Checkout == nil {
		checkout = []byte("{}")
	}
	var k Purchase
	row := s.pool.QueryRow(ctx, `
		INSERT INTO portal.credit_purchase (id, organisation_id, pack_code, credits, amount_paise, currency, provider,
		                                    provider_order_id, checkout, created_by, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (organisation_id, idempotency_key) DO NOTHING
		RETURNING `+purchaseCols,
		id, org, pack.Code, pack.Credits, pack.PricePaise, pack.Currency, s.provider.Name(), order.ID, checkout, p.ActorID, idemKey)
	k, err = scanPurchase(row)
	if errors.Is(err, pgx.ErrNoRows) {
		// A concurrent request with the same key won; return its purchase.
		prev, err := s.purchaseByKey(ctx, s.pool, org, idemKey)
		if err != nil || prev == nil {
			return Purchase{}, false, errors.Join(err, errors.New("billing: purchase vanished"))
		}
		if prev.PackCode != packCode {
			return Purchase{}, false, apperr.Conflict("this Idempotency-Key was already used for a different pack").WithCode("idempotency_key_reused")
		}
		return *prev, true, nil
	}
	return k, false, err
}

func (s *Service) purchaseByKey(ctx context.Context, q db.DBTX, org uuid.UUID, key string) (*Purchase, error) {
	k, err := scanPurchase(q.QueryRow(ctx, `SELECT `+purchaseCols+` FROM portal.credit_purchase
	                                         WHERE organisation_id = $1 AND idempotency_key = $2`, org, key))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &k, err
}

type purchaseKey struct {
	At time.Time `json:"a"`
	ID uuid.UUID `json:"i"`
}

// Purchases lists org's purchases, newest first.
func (s *Service) Purchases(ctx context.Context, p *auth.Principal, org uuid.UUID, pp page.Params) (page.Page[Purchase], error) {
	if err := visible(p, org); err != nil {
		return page.Page[Purchase]{}, err
	}
	var k purchaseKey
	has, err := pp.Decode(&k)
	if err != nil {
		return page.Page[Purchase]{}, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+purchaseCols+` FROM portal.credit_purchase
	  WHERE organisation_id = $1 AND (NOT $2::boolean OR (created_at, id) < ($3, $4))
	  ORDER BY created_at DESC, id DESC LIMIT $5`, org, has, k.At, k.ID, pp.Fetch())
	if err != nil {
		return page.Page[Purchase]{}, err
	}
	l, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Purchase, error) { return scanPurchase(r) })
	if err != nil {
		return page.Page[Purchase]{}, err
	}
	return page.Build(l, pp, func(x Purchase) any { return purchaseKey{At: x.CreatedAt, ID: x.ID} }), nil
}

// ---------------------------------------------------------------- webhook

// WebhookResult says what a delivery did, for the response body and logs.
type WebhookResult struct {
	Status string `json:"status"` // applied | duplicate | ignored
}

// HandleWebhook authenticates and applies a provider delivery. It is the only
// code path that turns a payment into credits.
//
// Deliveries are at-least-once and unordered, so everything here is
// idempotent: the event id is deduplicated, the purchase row is locked, and
// the credit entry has a key derived from the purchase id, so even a
// different event id for the same payment (a provider quirk) cannot grant
// twice.
func (s *Service) HandleWebhook(ctx context.Context, provider string, h http.Header, body []byte) (WebhookResult, error) {
	if s.provider == nil || s.provider.Name() != provider {
		return WebhookResult{}, apperr.NotFound("no such endpoint")
	}
	ev, err := s.provider.ParseWebhook(h, body)
	if errors.Is(err, ErrBadSignature) {
		return WebhookResult{}, apperr.New(apperr.KindUnauthenticated, "webhook signature is not valid")
	}
	if err != nil {
		return WebhookResult{}, apperr.BadRequest("webhook body is not understood")
	}
	if ev == nil || ev.Outcome == OutcomeIgnore {
		return WebhookResult{Status: "ignored"}, nil
	}
	res := WebhookResult{Status: "applied"}
	err = db.InTx(ctx, s.pool, func(tx pgx.Tx) error {
		res = WebhookResult{Status: "applied"}
		k, err := scanPurchase(tx.QueryRow(ctx, `SELECT `+purchaseCols+` FROM portal.credit_purchase
		                                          WHERE provider = $1 AND provider_order_id = $2 FOR UPDATE`, provider, ev.OrderID))
		if errors.Is(err, pgx.ErrNoRows) {
			// A non-2xx makes the provider retry and shows up in its dashboard.
			return apperr.NotFound("unknown order")
		}
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO portal.payment_event (provider, event_id, event_type, purchase_id)
		                          VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, provider, ev.ID, ev.Type, k.ID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			res.Status = "duplicate"
			return nil
		}
		switch ev.Outcome {
		case OutcomeFailed:
			if k.Status == "created" {
				_, err = tx.Exec(ctx, `UPDATE portal.credit_purchase SET status = 'failed', settled_at = now() WHERE id = $1`, k.ID)
			}
			return err
		case OutcomePaid:
			if k.Status == "paid" {
				res.Status = "duplicate"
				return nil
			}
			if ev.AmountPaise != k.AmountPaise || ev.Currency != k.Currency {
				// Never grant on a mismatch. Fail the delivery so it stays
				// visible, and alert: either the order was altered at the
				// gateway or our records are wrong.
				s.log.Error("payment amount does not match the purchase", "purchase_id", k.ID.String(),
					"expected_paise", k.AmountPaise, "amount_matches", ev.AmountPaise == k.AmountPaise, "currency_matches", ev.Currency == k.Currency, "alert", true)
				return apperr.Conflict("payment does not match the purchase").WithCode("payment_mismatch")
			}
			e, _, err := ApplyEntry(ctx, tx, NewEntry{
				OrganisationID: k.OrganisationID, Kind: KindPurchase, Amount: k.Credits,
				Reference: k.ID.String(), IdempotencyKey: "purchase:" + k.ID.String(),
			})
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE portal.credit_purchase SET status = 'paid', settled_at = now() WHERE id = $1`, k.ID); err != nil {
				return err
			}
			return appendLedger(ctx, tx, e, k.OrganisationID, nil)
		}
		return nil
	})
	return res, err
}

// ---------------------------------------------------------------- reconcile

// Discrepancy is an account that breaks invariant B1 or the entry chain.
type Discrepancy struct {
	OrganisationID uuid.UUID `json:"organisationId"`
	Balance        int64     `json:"balance"`
	EntriesTotal   int64     `json:"entriesTotal"`
	Problem        string    `json:"problem"`
}

// Reconcile checks every account: the cached balance equals the sum of its
// entries (B1) and each entry's balance_after follows from the previous one.
// An empty result is healthy. Run it nightly; anything it returns is an alert.
func Reconcile(ctx context.Context, q db.DBTX) ([]Discrepancy, error) {
	rows, err := q.Query(ctx, `
		SELECT a.organisation_id, a.balance, COALESCE(s.total, 0), 'balance differs from the sum of entries'
		  FROM portal.credit_account a
		  LEFT JOIN (SELECT organisation_id, SUM(amount) AS total FROM portal.credit_entry GROUP BY 1) s USING (organisation_id)
		 WHERE a.balance <> COALESCE(s.total, 0)
		UNION ALL
		SELECT DISTINCT x.organisation_id, a.balance, 0, 'an entry does not follow from the one before it'
		  FROM (SELECT organisation_id, balance_after - amount AS expected_prev,
		               lag(balance_after, 1, 0::bigint) OVER (PARTITION BY organisation_id ORDER BY seq) AS prev
		          FROM portal.credit_entry) x
		  JOIN portal.credit_account a USING (organisation_id)
		 WHERE x.expected_prev <> x.prev`)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Discrepancy, error) {
		var d Discrepancy
		err := r.Scan(&d.OrganisationID, &d.Balance, &d.EntriesTotal, &d.Problem)
		return d, err
	})
	if err != nil {
		return nil, fmt.Errorf("billing: reconcile: %w", err)
	}
	return out, nil
}
