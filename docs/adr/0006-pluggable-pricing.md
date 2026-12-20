# ADR 0006: Pricing is a pluggable policy; the prototype is free

- Status: Accepted (8 Dec 2026, Raghav: "the credits example was just an
  example; we have four pricing models to explore, maybe more")
- Supersedes in part: ADR 0005 (credits become one candidate policy, not the
  model)

## Context

ADR 0005 designed a credit ledger because the 6 Dec meeting used credits as
the example. The co-founders have since said pricing is open: credits,
prepaid tiers for lawyers, per-property packs, subscriptions, one-time buyer
fees and express fees are all candidates. Building credits into the schema now
would make every other model a migration and a rewrite of the unlock path.

## Decision

1. `internal/billing.Policy` is the only thing that knows about price. It has
   two methods: `Quote` (no side effects, shown in the UI) and `Charge`
   (inside the unlock transaction, after the entitlement row is inserted).
2. `portal.entitlement` stores `policy`, `price_minor` (integer) and
   `price_unit`, copied at unlock time. It has no credit columns.
3. `Free` is the default; `Credits` was added by ADR 0013. `BILLING_POLICY` selects the policy at start-up.
4. A new model is a new `Policy` plus its own migration for whatever state it
   needs (a credit account, a subscription period). ADR 0005's credit ledger
   design (append-only entries, row lock on the balance, `CHECK (balance >= 0)`)
   is the reference implementation for any balance-based policy.

## Why the unlock transaction is ordered the way it is

Insert the entitlement first (`ON CONFLICT DO NOTHING`), then call `Charge`.
Two concurrent unlocks of the same document both reach the insert; the
unique constraint lets exactly one through, and only that one is charged. The
reverse order (charge, then insert) charges both and fails one.

## Consequences

- Trying a pricing model in a demo is a code change in one package plus a
  config switch, not a schema rewrite.
- Mixing policies over time is safe: past entitlements keep the policy and
  price they were granted under.
