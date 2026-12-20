# ADR 0013: Credits as the first pricing policy, behind the billing module

- Status: Accepted (20 Dec 2026). Builds on ADR 0006 (pricing is a pluggable policy) and implements the balance design from ADR 0005 as one policy, not as the model.

## Context

The 6 Dec co-founder meeting chose credits for the document bank: an organisation holds credits, opening a document spends them and unlocks it for good. Raghav has since said pricing is not settled and four or more models are being explored. So credits are built as the first stateful `billing.Policy`, with everything that moves money behind interfaces that another model can reuse or replace.

## Decision

1. **Policy.** `billing.Credits{PerUnlock}` implements `Policy`. `BILLING_POLICY=credits` turns it on; `CREDITS_PER_UNLOCK` sets a flat price (default 1). `free` stays the default. Per-source or per-kind pricing is a change to `Credits.PriceFor` only.
2. **Account per organisation, not per person** (reversible default). A firm buys credits and every member spends them. Changing to per person means a second account key; the ledger code does not change.
3. **Append-only ledger.** `portal.credit_entry` holds signed integer amounts (`grant`, `purchase`, `unlock`, `refund`, `expiry`, `adjustment`), each with `balance_after`, a per-organisation `seq`, and an `idempotency_key` unique per organisation. Rows are never updated or deleted (trigger). `portal.credit_account.balance` is a cache moved by a database trigger in the same statement as the entry, so the two cannot drift, and `CHECK (balance >= 0)` makes overdraw impossible.
4. **Concurrency.** `ApplyEntry` locks the account row `FOR UPDATE`, checks the idempotency key, then inserts. The trigger rejects any entry that does not follow from the locked balance, so a caller that skips the lock fails instead of corrupting. Unlock charging runs after the entitlement insert (ADR 0006), so a duplicate unlock never reaches `Charge`; its entry key is `unlock:<snapshot id>`.
5. **Reconciliation.** `billing.Reconcile` checks balance = sum of entries and the `balance_after` chain for every account. The nightly `/internal/cron/verify` runs it and answers 500 with `creditDiscrepancies` on any difference.
6. **Audit.** Grants, refunds, adjustments and purchases are appended to the hash-chained ledger as `credit_entry` events (ids and numbers only, no personal data). Unlocks are already covered by the entitlement event. Staff entries need a reason, visible to staff only.
7. **Payments are an adapter.** `PaymentProvider` has `CreateOrder` and `ParseWebhook`. Credits are granted only from a signature-verified webhook, never from a browser redirect. The webhook is deduplicated by event id (`portal.payment_event`), locks the purchase row, checks amount and currency against the purchase (never grants on a mismatch), and uses the entry key `purchase:<purchase id>` so a provider that resends under a new event id still credits once. A failed attempt can still turn paid (gateways let customers retry an order); paid is terminal.
8. **Packs are data.** `portal.credit_pack` rows (placeholder prices, inactive) are enabled by platform admins with `PUT /billing/packs/{code}`. A purchase copies credits and price at creation, so a later price change cannot rewrite it.
9. **Only a stub provider is built.** `PAYMENT_PROVIDER=stub` takes no money: "payment" is a webhook signed with `PAYMENT_WEBHOOK_SECRET`. Config refuses it when `APP_ENV=production`. With no provider, purchase answers 503 `payments_disabled`, and staff grants still work, which is how a pilot is loaded.

## Why no real gateway yet

Taking money raises questions that are not engineering: GST on credit sales, whether prepaid credits are a regulated prepaid instrument, refund and expiry terms, and the gateway's KYC. ADR 0005 already asked a CA and counsel to answer these before `purchase` is used with real money. The adapter keeps the code ready.

## What a real provider (Razorpay) needs

- A Razorpay business account with KYC done, and test-mode keys first.
- Implement `PaymentProvider`: `CreateOrder` is `POST /v1/orders` (amount in paise, `receipt` = our purchase id) and returns `{keyId, orderId}` as `Checkout` for the hosted checkout script; `ParseWebhook` verifies `X-Razorpay-Signature` (HMAC-SHA256 of the raw body with the webhook secret), takes the dedupe id from `X-Razorpay-Event-Id`, and maps `payment.captured` to paid and `payment.failed` to failed.
- Secrets in the environment: key id, key secret, webhook secret. Register `https://<api>/api/v1/webhooks/payments/razorpay`.
- Decide GST invoicing, refund policy and credit expiry; add an invoice record per paid purchase.
- Web: a checkout page that loads the provider script with `checkout` values and then polls the purchase until `paid`.

## Consequences

- A new pricing model is a new `Policy` (and a migration for its own state); the payment adapter, packs and webhook path are reusable by a prepaid-tier or subscription policy.
- Switching `BILLING_POLICY` never rewrites past entitlements; they keep the policy and price they were granted under.
- A refund for a withdrawn document is a staff `refund` entry for now; automation waits for a decided refund policy.
