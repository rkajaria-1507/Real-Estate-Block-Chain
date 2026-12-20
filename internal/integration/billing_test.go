package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/rkajaria-1507/real-estate-block-chain/internal/apperr"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/auth"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/billing"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/page"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/config"
	"github.com/rkajaria-1507/real-estate-block-chain/internal/platform/db"
)

const stubSecret = "stub-webhook-secret-for-tests-0123456789" // gitleaks:allow (test-only)

func creditsWorld(t *testing.T, perUnlock int64) *world {
	t.Helper()
	return setup(t, func(c *config.Config) {
		c.BillingPolicy, c.CreditsPerUnlock = "credits", perUnlock
		c.PaymentProvider, c.PaymentWebhookSecret = "stub", stubSecret
	})
}

func (w *world) grant(t *testing.T, org uuid.UUID, n int64, key string) billing.Entry {
	t.Helper()
	e, _, err := w.a.Billing.Adjust(context.Background(), w.admin, org,
		billing.AdjustInput{Kind: billing.KindGrant, Amount: n, Reason: "test allowance"}, key)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	return e
}

func (w *world) balance(t *testing.T, org uuid.UUID) int64 {
	t.Helper()
	b, err := billing.Balance(context.Background(), w.a.Pool, org)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (w *world) reconciled(t *testing.T) {
	t.Helper()
	bad, err := billing.Reconcile(context.Background(), w.a.Pool)
	if err != nil || len(bad) != 0 {
		t.Fatalf("reconcile: %v %+v", err, bad)
	}
}

func TestCreditsUnlockSpendsAndRefuses(t *testing.T) {
	w := creditsWorld(t, 2)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999100001")
	d1 := w.sourced(t, unit, w.firm, "kmc_assessment", "110999100001", "2024-03-31", "c1")
	d2 := w.sourced(t, unit, w.firm, "cersai", "C-100", "2026-01-01", "c2")
	d3 := w.sourced(t, unit, w.firm, "kmc_assessment", "110999100001", "2026-06-01", "c3")

	// No credits: the quote says no, and an unlock is refused without a trace.
	q, err := w.a.Documents.Quote(ctx, w.firmMember, d1)
	if err != nil || q.Allowed || q.PriceMinor != 2 || q.PriceUnit != "credit" || q.DenyReason == "" {
		t.Fatalf("quote with no credits: %+v %v", q, err)
	}
	if _, err := w.a.Documents.Unlock(ctx, w.firmMember, d1, "credits-key-0001"); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("unlock with no credits: %v", err)
	}
	var n int
	_ = w.a.Pool.QueryRow(ctx, `SELECT count(*) FROM portal.entitlement`).Scan(&n)
	if n != 0 {
		t.Fatalf("a refused unlock left %d entitlements", n)
	}

	w.grant(t, w.firm.OrgID, 5, "grant-key-0001")
	ent, err := w.a.Documents.Unlock(ctx, w.firmMember, d1, "credits-key-0002")
	if err != nil || ent.PriceMinor != 2 || *ent.PriceUnit != "credit" || *ent.Policy != "credits" {
		t.Fatalf("unlock: %+v %v", ent, err)
	}
	if got := w.balance(t, w.firm.OrgID); got != 3 {
		t.Fatalf("balance after unlock = %d, want 3", got)
	}
	// The entry points at the entitlement.
	var ref string
	_ = w.a.Pool.QueryRow(ctx, `SELECT reference FROM portal.credit_entry WHERE kind = 'unlock'`).Scan(&ref)
	if ref != ent.ID.String() {
		t.Fatalf("unlock entry reference = %q, want %s", ref, ent.ID)
	}
	// Unlocking again, by anyone in the organisation, under any key, is free.
	again, err := w.a.Documents.Unlock(ctx, w.firm, d1, "credits-key-0003")
	if err != nil || !again.AlreadyHeld || w.balance(t, w.firm.OrgID) != 3 {
		t.Fatalf("repeat unlock: %+v %v balance=%d", again, err, w.balance(t, w.firm.OrgID))
	}
	if _, err := w.a.Documents.Unlock(ctx, w.firm, d2, "credits-key-0004"); err != nil {
		t.Fatal(err)
	}
	// 1 credit left; the third costs 2.
	if _, err := w.a.Documents.Unlock(ctx, w.firm, d3, "credits-key-0005"); kindOf(err) != apperr.KindForbidden || apperr.CodeOf(err) != "forbidden" && apperr.CodeOf(err) != "insufficient_credits" {
		t.Fatalf("unlock without enough credits: %v (%s)", err, apperr.CodeOf(err))
	}
	if got := w.balance(t, w.firm.OrgID); got != 1 {
		t.Fatalf("balance = %d, want 1", got)
	}
	// The other organisation's balance is untouched and separate.
	if got := w.balance(t, w.other.OrgID); got != 0 {
		t.Fatalf("other balance = %d", got)
	}
	w.reconciled(t)
}

func TestCreditsConcurrentSpendNeverOverdraws(t *testing.T) {
	w := creditsWorld(t, 1)
	ctx := context.Background()
	unit := w.flat(t, w.firm, "110999100002")
	var docs []uuid.UUID
	for i := 0; i < 6; i++ {
		docs = append(docs, w.sourced(t, unit, w.firm, "cersai", fmt.Sprintf("C-%d", i), "2026-02-01", fmt.Sprintf("race%d", i)))
	}
	w.grant(t, w.firm.OrgID, 4, "grant-key-0002")
	members := []*auth.Principal{w.firm, w.firmMember}
	var wg sync.WaitGroup
	res := make(chan error, len(docs))
	for i, d := range docs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.a.Documents.Unlock(ctx, members[i%2], d, fmt.Sprintf("race-key-%04d", i))
			res <- err
		}()
	}
	wg.Wait()
	close(res)
	var ok, refused int
	for err := range res {
		switch {
		case err == nil:
			ok++
		case kindOf(err) == apperr.KindForbidden:
			refused++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if ok != 4 || refused != 2 {
		t.Fatalf("succeeded=%d refused=%d, want 4 and 2", ok, refused)
	}
	if got := w.balance(t, w.firm.OrgID); got != 0 {
		t.Fatalf("balance = %d, want 0", got)
	}
	var ents int
	_ = w.a.Pool.QueryRow(ctx, `SELECT count(*) FROM portal.entitlement WHERE organisation_id = $1`, w.firm.OrgID).Scan(&ents)
	if ents != 4 {
		t.Fatalf("entitlements = %d, want 4", ents)
	}
	w.reconciled(t)
}

func TestCreditAdjustments(t *testing.T) {
	w := creditsWorld(t, 1)
	ctx := context.Background()
	org := w.firm.OrgID
	in := billing.AdjustInput{Kind: billing.KindGrant, Amount: 10, Reason: "pilot allowance"}

	e1, replayed, err := w.a.Billing.Adjust(ctx, w.admin, org, in, "adjust-key-0001")
	if err != nil || replayed || e1.BalanceAfter != 10 {
		t.Fatalf("grant: %+v replayed=%v %v", e1, replayed, err)
	}
	e2, replayed, err := w.a.Billing.Adjust(ctx, w.admin, org, in, "adjust-key-0001")
	if err != nil || !replayed || e2.ID != e1.ID || w.balance(t, org) != 10 {
		t.Fatalf("replay: %+v replayed=%v %v balance=%d", e2, replayed, err, w.balance(t, org))
	}
	// The same key for a different change is a client bug, not a replay.
	if _, _, err := w.a.Billing.Adjust(ctx, w.admin, org, billing.AdjustInput{Kind: billing.KindGrant, Amount: 11, Reason: "x"}, "adjust-key-0001"); kindOf(err) != apperr.KindConflict {
		t.Fatalf("key reuse: %v", err)
	}
	// Validation.
	for name, c := range map[string]billing.AdjustInput{
		"zero":            {Kind: billing.KindGrant, Amount: 0, Reason: "x"},
		"no reason":       {Kind: billing.KindGrant, Amount: 1, Reason: "  "},
		"negative grant":  {Kind: billing.KindGrant, Amount: -1, Reason: "x"},
		"positive expiry": {Kind: billing.KindExpiry, Amount: 1, Reason: "x"},
		"unlock by hand":  {Kind: billing.KindUnlock, Amount: -1, Reason: "x"},
		"huge":            {Kind: billing.KindGrant, Amount: 100_001, Reason: "x"},
	} {
		if _, _, err := w.a.Billing.Adjust(ctx, w.admin, org, c, "adjust-key-"+name); kindOf(err) != apperr.KindInvalid {
			t.Errorf("%s: err = %v, want invalid", name, err)
		}
	}
	// Cannot go below zero.
	if _, _, err := w.a.Billing.Adjust(ctx, w.admin, org, billing.AdjustInput{Kind: billing.KindAdjustment, Amount: -11, Reason: "oops"}, "adjust-key-0002"); kindOf(err) != apperr.KindConflict {
		t.Fatalf("overdraw: %v", err)
	}
	if _, _, err := w.a.Billing.Adjust(ctx, w.admin, org, billing.AdjustInput{Kind: billing.KindAdjustment, Amount: -4, Reason: "duplicate grant"}, "adjust-key-0003"); err != nil {
		t.Fatal(err)
	}
	if got := w.balance(t, org); got != 6 {
		t.Fatalf("balance = %d, want 6", got)
	}
	// Customers cannot adjust; not even their own organisation.
	if _, _, err := w.a.Billing.Adjust(ctx, w.firm, org, in, "adjust-key-0004"); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("customer adjust: %v", err)
	}
	// Unknown organisation.
	if _, _, err := w.a.Billing.Adjust(ctx, w.admin, uuid.New(), in, "adjust-key-0005"); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("unknown org: %v", err)
	}

	// Visibility: a member sees their own organisation, another firm's is not found.
	if a, err := w.a.Billing.Account(ctx, w.firmMember, org); err != nil || a.Balance != 6 || a.ActivePolicy != "credits" || !a.PaymentsEnabled {
		t.Fatalf("own account: %+v %v", a, err)
	}
	if _, err := w.a.Billing.Account(ctx, w.other, org); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other firm account: %v", err)
	}
	if _, err := w.a.Billing.Entries(ctx, w.other, org, page.Params{Limit: 10}); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other firm entries: %v", err)
	}
	// Customers do not see staff notes or actors; staff do. Newest first.
	l, err := w.a.Billing.Entries(ctx, w.firmMember, org, page.Params{Limit: 1})
	if err != nil || len(l.Items) != 1 || l.NextCursor == nil || l.Items[0].Amount != -4 {
		t.Fatalf("entries page: %+v %v", l, err)
	}
	if l.Items[0].Reason != nil || l.Items[0].ActorID != nil {
		t.Fatal("customers must not see staff reasons or actors")
	}
	next, err := w.a.Billing.Entries(ctx, w.firmMember, org, page.Params{Limit: 1, Cursor: *l.NextCursor})
	if err != nil || len(next.Items) != 1 || next.NextCursor != nil || next.Items[0].Amount != 10 {
		t.Fatalf("second page: %+v %v", next, err)
	}
	if s, _ := w.a.Billing.Entries(ctx, w.admin, org, page.Params{Limit: 5}); s.Items[0].Reason == nil {
		t.Fatal("staff should see the reason")
	}
	// The credit events are on the hash-chained ledger without personal data.
	var evs int
	_ = w.a.Pool.QueryRow(ctx, `SELECT count(*) FROM ledger.entry WHERE entity_type = 'credit_entry'`).Scan(&evs)
	if evs != 2 {
		t.Fatalf("ledger credit events = %d, want 2", evs)
	}
	w.reconciled(t)
}

func TestCreditLedgerIsTamperEvident(t *testing.T) {
	w := creditsWorld(t, 1)
	ctx := context.Background()
	org := w.firm.OrgID
	e := w.grant(t, org, 3, "tamper-key-0001")

	for name, q := range map[string]string{
		"update entry":     `UPDATE portal.credit_entry SET amount = 99 WHERE id = '` + e.ID.String() + `'`,
		"delete entry":     `DELETE FROM portal.credit_entry WHERE id = '` + e.ID.String() + `'`,
		"negative balance": `UPDATE portal.credit_account SET balance = -1 WHERE organisation_id = '` + org.String() + `'`,
		"wrong sign": `INSERT INTO portal.credit_entry (id, organisation_id, kind, amount, balance_after, idempotency_key)
		               VALUES (gen_random_uuid(), '` + org.String() + `', 'unlock', 5, 8, 'sign-key-0001')`,
		"balance_after that does not follow": `INSERT INTO portal.credit_entry (id, organisation_id, kind, amount, balance_after, idempotency_key)
		               VALUES (gen_random_uuid(), '` + org.String() + `', 'grant', 5, 100, 'follow-key-0001')`,
	} {
		if _, err := w.a.Pool.Exec(ctx, q); err == nil {
			t.Errorf("%s: the database accepted it", name)
		}
	}
	w.reconciled(t)
	// A balance edited behind the application's back is caught by reconcile.
	if _, err := w.a.Pool.Exec(ctx, `UPDATE portal.credit_account SET balance = balance + 7 WHERE organisation_id = $1`, org); err != nil {
		t.Fatal(err)
	}
	bad, err := billing.Reconcile(ctx, w.a.Pool)
	if err != nil || len(bad) != 1 || bad[0].OrganisationID != org || bad[0].Balance != 10 || bad[0].EntriesTotal != 3 {
		t.Fatalf("reconcile after tamper: %v %+v", err, bad)
	}
}

type stubBody struct {
	ID          string `json:"id"`
	Type        string `json:"type"`
	OrderID     string `json:"orderId"`
	AmountPaise int64  `json:"amountPaise"`
	Currency    string `json:"currency"`
}

func (w *world) deliver(t *testing.T, b stubBody) (billing.WebhookResult, error) {
	t.Helper()
	body, _ := json.Marshal(b)
	h := http.Header{}
	h.Set(billing.StubSignatureHeader, billing.NewStubProvider(stubSecret).Sign(body))
	return w.a.Billing.HandleWebhook(context.Background(), "stub", h, body)
}

func TestPurchaseAndWebhook(t *testing.T) {
	w := creditsWorld(t, 1)
	ctx := context.Background()
	org := w.firm.OrgID

	// Nothing is on sale until staff enable a pack: the seeded ones are inactive.
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.firm, org, "starter", "buy-key-00001"); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("inactive pack: %v", err)
	}
	if l, err := w.a.Billing.Packs(ctx, w.firm); err != nil || len(l) != 0 {
		t.Fatalf("customer packs: %v %v", l, err)
	}
	if _, err := w.a.Billing.PutPack(ctx, w.firm, "starter", billing.PackInput{Label: "x", Credits: 1, PricePaise: 100, IsActive: true}); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("customer put pack: %v", err)
	}
	if _, err := w.a.Billing.PutPack(ctx, w.admin, "Bad Code", billing.PackInput{Label: "x", Credits: 1, PricePaise: 100}); kindOf(err) != apperr.KindInvalid {
		t.Fatalf("bad pack code: %v", err)
	}
	if _, err := w.a.Billing.PutPack(ctx, w.admin, "starter", billing.PackInput{Label: "Starter", Credits: 10, PricePaise: 500000, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	if l, _ := w.a.Billing.Packs(ctx, w.firm); len(l) != 1 || l[0].Code != "starter" {
		t.Fatalf("customer packs after enabling: %+v", l)
	}

	// Only an organisation admin, only for their own organisation.
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.firmMember, org, "starter", "buy-key-00002"); kindOf(err) != apperr.KindForbidden {
		t.Fatalf("member purchase: %v", err)
	}
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.other, org, "starter", "buy-key-00003"); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other org purchase: %v", err)
	}
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.firm, org, "starter", "short"); kindOf(err) != apperr.KindInvalid {
		t.Fatalf("short key: %v", err)
	}
	p, replayed, err := w.a.Billing.CreatePurchase(ctx, w.firm, org, "starter", "buy-key-00004")
	if err != nil || replayed || p.Status != "created" || p.Credits != 10 || p.AmountPaise != 500000 || p.Provider != "stub" {
		t.Fatalf("purchase: %+v replayed=%v %v", p, replayed, err)
	}
	again, replayed, err := w.a.Billing.CreatePurchase(ctx, w.firm, org, "starter", "buy-key-00004")
	if err != nil || !replayed || again.ID != p.ID || again.ProviderOrderID != p.ProviderOrderID {
		t.Fatalf("replayed purchase: %+v %v", again, err)
	}
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.firm, org, "firm", "buy-key-00004"); kindOf(err) != apperr.KindConflict {
		t.Fatalf("key reused for another pack: %v", err)
	}
	// A later price change does not touch an open purchase.
	if _, err := w.a.Billing.PutPack(ctx, w.admin, "starter", billing.PackInput{Label: "Starter", Credits: 10, PricePaise: 900000, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	ev := stubBody{ID: "evt_1", Type: "payment.captured", OrderID: p.ProviderOrderID, AmountPaise: 500000, Currency: "INR"}

	// Authenticity.
	body, _ := json.Marshal(ev)
	h := http.Header{}
	h.Set(billing.StubSignatureHeader, "00"+billing.NewStubProvider(stubSecret).Sign(body)[2:])
	if _, err := w.a.Billing.HandleWebhook(ctx, "stub", h, body); kindOf(err) != apperr.KindUnauthenticated {
		t.Fatalf("bad signature: %v", err)
	}
	if _, err := w.a.Billing.HandleWebhook(ctx, "stub", http.Header{}, body); kindOf(err) != apperr.KindUnauthenticated {
		t.Fatalf("missing signature: %v", err)
	}
	other := billing.NewStubProvider("a-different-secret-of-sufficient-length")
	h.Set(billing.StubSignatureHeader, other.Sign(body))
	if _, err := w.a.Billing.HandleWebhook(ctx, "stub", h, body); kindOf(err) != apperr.KindUnauthenticated {
		t.Fatalf("wrong secret: %v", err)
	}
	if _, err := w.a.Billing.HandleWebhook(ctx, "razorpay", h, body); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other provider: %v", err)
	}
	if w.balance(t, org) != 0 {
		t.Fatal("an unauthenticated webhook moved a balance")
	}

	// The wrong amount is never credited, and does not burn the event id.
	bad := ev
	bad.AmountPaise = 100
	if _, err := w.deliver(t, bad); kindOf(err) != apperr.KindConflict {
		t.Fatalf("wrong amount: %v", err)
	}
	// Unknown order: not found, so the provider retries and ops see it.
	unknown := ev
	unknown.OrderID = "stub_order_nope"
	if _, err := w.deliver(t, unknown); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("unknown order: %v", err)
	}
	// A failed attempt does not credit; a later success on the same order does.
	failed := ev
	failed.ID, failed.Type = "evt_0", "payment.failed"
	if r, err := w.deliver(t, failed); err != nil || r.Status != "applied" {
		t.Fatalf("failed event: %+v %v", r, err)
	}
	if w.balance(t, org) != 0 {
		t.Fatal("a failed payment credited")
	}
	// Eight concurrent deliveries, half of them the same event id and half
	// retries under a new id: credited exactly once.
	var wg sync.WaitGroup
	statuses := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e := ev
			if i%2 == 1 {
				e.ID = fmt.Sprintf("evt_retry_%d", i)
			}
			r, err := w.deliver(t, e)
			if err != nil {
				t.Errorf("delivery %d: %v", i, err)
			}
			statuses <- r.Status
		}()
	}
	wg.Wait()
	close(statuses)
	applied := 0
	for s := range statuses {
		if s == "applied" {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("applied %d times, want 1", applied)
	}
	if got := w.balance(t, org); got != 10 {
		t.Fatalf("balance = %d, want 10 (credits at the price the order was made at)", got)
	}
	got, err := w.a.Billing.Purchases(ctx, w.firmMember, org, page.Params{Limit: 5})
	if err != nil || len(got.Items) != 1 || got.Items[0].Status != "paid" || got.Items[0].SettledAt == nil {
		t.Fatalf("purchases: %+v %v", got, err)
	}
	if _, err := w.a.Billing.Purchases(ctx, w.other, org, page.Params{Limit: 5}); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("other org purchases: %v", err)
	}
	var kind, ref string
	_ = w.a.Pool.QueryRow(ctx, `SELECT kind, reference FROM portal.credit_entry WHERE organisation_id = $1`, org).Scan(&kind, &ref)
	if kind != "purchase" || ref != p.ID.String() {
		t.Fatalf("entry = %s %s", kind, ref)
	}
	// A purchase is a financial record: nothing but its status may change.
	if _, err := w.a.Pool.Exec(ctx, `UPDATE portal.credit_purchase SET credits = 1000 WHERE id = $1`, p.ID); err == nil {
		t.Fatal("purchase credits were editable")
	}
	if _, err := w.a.Pool.Exec(ctx, `UPDATE portal.credit_purchase SET status = 'created', settled_at = NULL WHERE id = $1`, p.ID); err == nil {
		t.Fatal("a paid purchase went back")
	}
	// Spending what was bought works end to end.
	unit := w.flat(t, w.firm, "110999100003")
	d := w.sourced(t, unit, w.firm, "cersai", "C-900", "2026-03-01", "buy")
	if _, err := w.a.Documents.Unlock(ctx, w.firm, d, "spend-key-0001"); err != nil {
		t.Fatal(err)
	}
	if got := w.balance(t, org); got != 9 {
		t.Fatalf("balance after spending = %d, want 9", got)
	}
	w.reconciled(t)
}

func TestFailedPaymentCanStillSucceed(t *testing.T) {
	w := creditsWorld(t, 1)
	ctx := context.Background()
	if _, err := w.a.Billing.PutPack(ctx, w.admin, "starter", billing.PackInput{Label: "Starter", Credits: 10, PricePaise: 500000, IsActive: true}); err != nil {
		t.Fatal(err)
	}
	p, _, err := w.a.Billing.CreatePurchase(ctx, w.firm, w.firm.OrgID, "starter", "buy-key-00010")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.deliver(t, stubBody{ID: "e1", Type: "payment.failed", OrderID: p.ProviderOrderID, AmountPaise: 500000, Currency: "INR"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := w.a.Billing.Purchases(ctx, w.firm, w.firm.OrgID, page.Params{Limit: 5}); l.Items[0].Status != "failed" {
		t.Fatalf("status = %s, want failed", l.Items[0].Status)
	}
	if _, err := w.deliver(t, stubBody{ID: "e2", Type: "payment.captured", OrderID: p.ProviderOrderID, AmountPaise: 500000, Currency: "INR"}); err != nil {
		t.Fatal(err)
	}
	if got := w.balance(t, w.firm.OrgID); got != 10 {
		t.Fatalf("balance = %d, want 10", got)
	}
	// A late failure never takes credits back or reopens a paid purchase.
	if _, err := w.deliver(t, stubBody{ID: "e3", Type: "payment.failed", OrderID: p.ProviderOrderID, AmountPaise: 500000, Currency: "INR"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := w.a.Billing.Purchases(ctx, w.firm, w.firm.OrgID, page.Params{Limit: 5}); l.Items[0].Status != "paid" || w.balance(t, w.firm.OrgID) != 10 {
		t.Fatalf("late failure changed a paid purchase: %+v", l.Items[0])
	}
	w.reconciled(t)
}

func TestPaymentsOffAndFreePolicy(t *testing.T) {
	// Default test config: free policy, no payment provider.
	w := setup(t)
	ctx := context.Background()
	if _, _, err := w.a.Billing.CreatePurchase(ctx, w.firm, w.firm.OrgID, "starter", "buy-key-00020"); kindOf(err) != apperr.KindUnavailable {
		t.Fatalf("payments off: %v", err)
	}
	if _, err := w.a.Billing.HandleWebhook(ctx, "stub", http.Header{}, []byte(`{}`)); kindOf(err) != apperr.KindNotFound {
		t.Fatalf("webhook with payments off: %v", err)
	}
	a, err := w.a.Billing.Account(ctx, w.firm, w.firm.OrgID)
	if err != nil || a.ActivePolicy != "free" || a.PaymentsEnabled || a.Balance != 0 {
		t.Fatalf("account: %+v %v", a, err)
	}
	// Credits can be loaded ahead of switching the policy on, and the free
	// policy neither reads nor spends them.
	w.grant(t, w.firm.OrgID, 3, "grant-key-0100")
	unit := w.flat(t, w.firm, "110999100004")
	d := w.sourced(t, unit, w.firm, "cersai", "C-1000", "2026-04-01", "free")
	if e, err := w.a.Documents.Unlock(context.Background(), w.firm, d, "free-key-00001"); err != nil || e.PriceMinor != 0 || *e.Policy != "free" {
		t.Fatalf("free unlock: %+v %v", e, err)
	}
	if got := w.balance(t, w.firm.OrgID); got != 3 {
		t.Fatalf("free unlock spent credits: balance = %d", got)
	}
}

func TestApplyEntryRequiresTheLock(t *testing.T) {
	// The trigger is the backstop for a caller that computes balance_after
	// without locking the account row.
	w := creditsWorld(t, 1)
	ctx := context.Background()
	org := w.firm.OrgID
	w.grant(t, org, 5, "lock-key-00001")
	err := db.InTx(ctx, w.a.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO portal.credit_entry (id, organisation_id, kind, amount, balance_after, idempotency_key)
		                        VALUES (gen_random_uuid(), $1, 'grant', 1, 7, 'lock-key-00002')`, org)
		return err
	})
	if err == nil {
		t.Fatal("an entry that does not follow from the locked balance was accepted")
	}
	if got := w.balance(t, org); got != 5 {
		t.Fatalf("balance = %d, want 5", got)
	}
}
