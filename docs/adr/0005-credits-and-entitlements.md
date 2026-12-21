# ADR 0005: Credits are an append-only ledger; unlocks are entitlements

- Status: Superseded in part by ADR 0006 (8 Dec 2026). The credit ledger below is kept as the reference design for a balance-based pricing policy; it is now built as one policy by ADR 0013.

## Context

The meeting chose a credit system for the document bank: customers hold
credits, opening a document spends credits and unlocks it for good. Prices are
not settled and the prototype charges nothing, but the flow must be real for
the demo, and the model must not need rework when money arrives.

Money-like balances fail in known ways: double spend under concurrency, double
charge on retries, balances that cannot be explained, and price changes that
rewrite history.

## Decision

1. `portal.credit_account` (one per organisation) holds a cached `balance`
   with `CHECK (balance >= 0)` and a `row_version`.
2. `portal.credit_entry` is append-only: `account_id`, signed `amount`,
   `kind` (`grant`, `purchase`, `unlock`, `refund`, `expiry`, `adjustment`),
   `reference` (entitlement, payment or grant id), `actor_id`, `created_at`,
   `idempotency_key` unique per account. No UPDATE or DELETE (trigger, as I5).
3. Every change to `balance` happens in the same transaction as its entry,
   under `SELECT ... FOR UPDATE` on the account row. A nightly job checks
   `balance = SUM(amount)` per account and alerts on any difference.
4. `portal.entitlement` is unique on `(organisation_id, snapshot_id)` and
   stores the price paid and the snapshot's `record_as_of`. Unlocking an
   already-unlocked document returns the existing entitlement and charges
   nothing.
5. Credits are integers. Rupee prices, when they exist, are integer paise in a
   separate `price` table with validity ranges; never floats.
6. Credit and entitlement events are appended to the hash-chained ledger
   (doc 03) with no personal data in the payload.

## Consequences

- The prototype issues `grant` entries to demo organisations; no payment code
  exists yet.
- Selling credits for money later raises tax (GST) and possibly prepaid
  payment instrument questions. A CA and counsel answer those before the
  `purchase` kind is used.
- Per-organisation balances serialise unlocks within one organisation, which is
  fine at expected volumes (doc 01, scaling path).
