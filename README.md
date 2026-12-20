# Real Estate Block Chain

Tamper-evident property records for West Bengal, starting with Kolkata flats.

The system collects the public records a lender's legal team already pulls for a
property (registered deed, record of rights, municipal assessment and mutation,
charge registry, litigation), compares them, and issues a **mismatch report**
that states what each source said and when. Every piece of evidence and every
issued report is fingerprinted into an append-only hash chain; signed
checkpoints of that chain are witnessed by an RFC 3161 timestamp and anchored
on Base (ADR 0012), so anyone can later prove a report was not altered.

It is **not** a land registry and never claims a title is "verified". A report
says "matched source X on date Y", nothing more.

> Status: working prototype. Everything below runs; nothing charges money, and
> the sample properties are fictional.

## Run it

```sh
make up                      # docker compose: Postgres, API/portal, anchoring worker, seed
open http://localhost:8080
```

Without Docker (Go 1.26 and a local Postgres):

```sh
export DATABASE_URL=postgres://postgres@localhost:5432/registry?sslmode=disable
export BLOB_MASTER_KEY=$(openssl rand -base64 32) EMBEDDED_WORKER=true
go run ./cmd/seed && go run ./cmd/api
```

Demo logins (password `demo-password-2026`, set `SEED_PASSWORD` to change):

| Email | Who | What to try |
|---|---|---|
| advocate@demo.local | Admin of a law firm (first customer channel) | Property list, document bank, unlock, the "updated" badge, search requests |
| associate@demo.local | Member of the same firm | Sees what the firm unlocked; entitlements belong to the organisation |
| owner@demo.local | A flat owner | Upload a document; it waits in the review queue |
| otherfirm@demo.local | A second firm | Cannot see the first firm's properties or private documents (404, not 403) |
| reviewer@demo.local | Platform reviewer | Review queue: claim, accept, reject, ask for more |
| records@demo.local | Platform records team | Sourcing queue: start, attach what was obtained, close |
| admin@demo.local | Platform admin | Ledger page: chain check, anchors, inclusion proofs |

Seeded data: a flat (4B, "Sample Heights", Ward 999) and a rural plot (mouza
"Kalpanagar", JL 999, RS dag 777 now LR dag 9999). Both are invented.

## What is in the box

| Path | What |
|---|---|
| `db/migrations` | Schema in 8 goose migrations. Invariants live in the database: state machines, immutability triggers, exclusion constraints, the hash chain |
| `internal/ledger` | Append-only SHA-256 hash chain (single writer via `ledger.append()`), RFC 6962 Merkle batches, verification in Go and in SQL |
| `internal/chain` | Signed checkpoints and their witnesses: `rfc3161` (`chain/tsa`), `evm` on Base (`chain/evm`), `simulated` (development default), `fabric` (optional, off the launch path) |
| `contracts/` | `CheckpointAnchor` Solidity contract, pinned build and Base Sepolia deploy steps |
| `chaincode/recordanchor` | Fabric chaincode (own Go module), kept for a later consortium witness |
| `internal/billing` | Pricing behind a `Policy` interface (`free`, `credits`), the credit ledger, packs and the payment-provider adapter; see ADRs 0006 and 0013 |
| `internal/{property,documents,review,searchreq,auth}` | Domain services |
| `internal/web` | Portal: server-rendered Go templates, no JavaScript |
| `internal/httpapi`, `api/openapi.yaml` | JSON API (`/api/v1`, bearer tokens) |
| `internal/seed` | Demo organisations, users and the two sample properties |

Settings that change behaviour (`deploy/compose/app.env` lists them all):

| Variable | Default | Meaning |
|---|---|---|
| `DOCUMENT_SHARING` | `off` | `catalog` lets platform-sourced records be reused across customers |
| `BILLING_POLICY` | `free` | Which pricing strategy quotes and charges: `free` or `credits` |
| `CREDITS_PER_UNLOCK` | `1` | Flat price of an unlock under `credits` |
| `PAYMENT_PROVIDER` / `PAYMENT_WEBHOOK_SECRET` | off | `stub` is a no-money stand-in (refused in production); real gateways implement `billing.PaymentProvider` |
| `ANCHOR_WITNESSES` | `simulated` | Comma list of `rfc3161`, `evm`, `fabric`, `simulated`, or `none`; see `deploy/vercel/README.md` |
| `REVIEW_SLA` / `SEARCH_SLA` | 7 days / 14 days | Due dates in the queues |

## Tests

```sh
make test-unit                                     # no database needed
TEST_DATABASE_URL=postgres://postgres@localhost:5432/postgres make test   # creates a throwaway DB per test package
make chaincode-test lint
```

In production the app connects as the `registry_app` role (migration 00008),
which cannot update or delete ledger rows. Locally it connects as the owner.

## Documents

| Doc | What it answers |
|---|---|
| [Plan](docs/00-plan.md) | What we are building, in what order, and how we know it worked |
| [Architecture](docs/01-architecture.md) | Components, data flow, deployment, scaling path |
| [Domain model](docs/02-domain-model.md) | Entities, ERD, invariants, West Bengal identifiers |
| [Ledger and blockchain](docs/03-ledger-and-blockchain.md) | Hash chain, signed checkpoints, RFC 3161 and Base witnesses, proof bundles |
| [Data protection](docs/04-data-protection.md) | DPDP Act, no Aadhaar, erasure, report wording |
| [ADRs](docs/adr/) | Decisions and the alternatives we rejected |
