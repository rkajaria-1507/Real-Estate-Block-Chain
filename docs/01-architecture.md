# 01 · Architecture

## 1. Shape: a modular monolith plus a blockchain network

One Go binary with two entry points (`api`, `worker`), one Postgres, one
S3-compatible object store, and a Fabric network. Module boundaries are package
boundaries inside the monolith, with no cross-module table access, so any module
can be split out later without a data migration.

```mermaid
flowchart LR
    subgraph Clients
        L[Lender / advocate<br/>REST client]
        W2[Portal users<br/>browser]
        G[Govt / NIC<br/>Property Chain]
    end

    subgraph App["Go monolith (cmd/api, cmd/worker)"]
        API[HTTP API<br/>OpenAPI 3.1]
        UI[portal pages<br/>html/template + htmx]
        PT[portal<br/>review, bank, credits]
        EV[evidence]
        PR[property]
        DI[diligence<br/>mismatch rules, reports]
        LG[ledger<br/>hash chain]
        PI[pii]
        OB[outbox relay]
        CA[chain anchor<br/>Fabric Gateway client]
        PC[propertychain adapter]
    end

    PG[(Postgres 16+<br/>registry, pii, ledger, ops)]
    S3[(Object store<br/>MinIO / S3<br/>encrypted docs)]
    KMS[[KMS / Vault<br/>data keys, PAN pepper]]
    TSA[[RFC 3161 TSA]]

    subgraph Fabric["Hyperledger Fabric channel: wb-records"]
        P1[Peer: PlatformMSP]
        P2[Peer: PartnerMSP<br/>phase 5]
        O[BFT / Raft orderers]
        CC{{chaincode<br/>recordanchor}}
    end

    L --> API
    W2 --> UI --> PT
    API --> PT
    PT --> EV & LG
    PT --> PG
    API --> EV & PR & DI
    EV --> S3
    EV --> KMS
    PI --> KMS
    EV & PR & DI & PI --> PG
    DI --> LG
    EV --> LG
    LG --> PG
    PG -- outbox rows --> OB
    OB --> CA --> P1
    OB --> TSA
    OB --> PC --> G
    P1 & P2 --- CC
    P1 & P2 --- O
```

## 2. Modules

| Module | Owns tables | Responsibility |
|---|---|---|
| `property` | `land_parcel`, `parcel_lineage`, `property_unit`, `unit_parcel`, `identifier`, `admin_area` | What exists and what it is called, over time |
| `evidence` | `source_snapshot`, `observation`, `source_system`, `attribute_definition` | Immutable evidence and the facts extracted from it |
| `diligence` | `diligence_case`, `case_snapshot`, `mismatch`, `report`, `report_finding` | Comparing evidence and issuing reports |
| `ledger` | `ledger.entry`, `ledger.head`, `ledger.anchor` | Hash chain, verification, anchor bookkeeping |
| `pii` | `pii.party` | Personal data, matching, erasure |
| `platform` | `organisation`, `actor`, `ops.outbox` | Tenancy, identity, plumbing |
| `portal` | `account_property`, `submission`, `search_request`, `credit_account`, `credit_entry`, `entitlement`, `snapshot_check`, `derived_document`, `access_log` | Customer portal, review queue, document bank, credits (doc 05) |

Rule: a module reads another module's data through its Go interface, never
through SQL joins in its own repository. Cross-module reads that are hot (for
example, report rendering) go through read-only views owned by the producing
module.

## 3. Request flow: issuing a report

```mermaid
sequenceDiagram
    autonumber
    participant C as Lender client
    participant API
    participant DI as diligence
    participant LG as ledger
    participant PG as Postgres
    participant W as worker
    participant F as Fabric

    C->>API: POST /cases/{id}/reports
    API->>DI: IssueReport(caseID)
    DI->>PG: BEGIN
    DI->>PG: read current observations + open mismatches
    DI->>DI: render findings, wording guard, SHA-256 of rendered PDF
    DI->>PG: INSERT report (status=issued), report_finding rows
    DI->>LG: Append("report","issued", payloadHash)
    LG->>PG: UPDATE ledger.head ... RETURNING (row lock serialises appends)
    LG->>PG: INSERT ledger.entry, INSERT ops.outbox
    DI->>PG: COMMIT
    API-->>C: 201 report{id, version, sha256, ledgerSeq}
    W->>PG: SELECT ... FROM ops.outbox FOR UPDATE SKIP LOCKED
    W->>F: SubmitTransaction(AnchorBatch, fromSeq, toSeq, headHash)
    F-->>W: txID, block number
    W->>PG: INSERT ledger.anchor, mark outbox published
```

Key property: the business write, the ledger entry and the outbox row commit in
**one Postgres transaction**. Fabric is reached asynchronously, so a Fabric
outage delays anchoring but never loses or blocks a report.

## 4. Repository layout (planned)

```
cmd/
  api/            HTTP server
  worker/         outbox relay, anchoring, scheduled verification
  ledgerctl/      offline verify / export tool
internal/
  property/       domain types, service, postgres repo
  evidence/
  diligence/
    rules/        one file per mismatch rule, table-driven tests
  ledger/
  pii/
  portal/         submissions, review queue, document bank, credits
  web/            server-rendered pages (templates, htmx)
  platform/       config, db, logging, authn/z, outbox
  chain/          ChainAnchor interface + fabric implementation
  propertychain/  NIC Property Chain adapter (stub in v0.1)
api/openapi.yaml
chaincode/recordanchor/   separate Go module, deployed to Fabric
db/migrations/            goose SQL migrations
deploy/
  compose/        postgres, minio, fabric test network
docs/
```

## 5. Technology choices

| Concern | Choice | Why |
|---|---|---|
| Language | Go (ADR 0001) | Same language for service and chaincode; static binary |
| DB driver | `pgx` v5 + `sqlc` | Typed queries from SQL; no ORM hiding locking behaviour |
| Migrations | `goose` (SQL files) | Plain SQL, runs embedded at startup or via CLI |
| HTTP | `net/http` + `chi`, OpenAPI 3.1 with `oapi-codegen` | Spec-first, minimal framework |
| Object store | S3 API (MinIO locally) | Portable across clouds and on-prem |
| Blockchain | Hyperledger Fabric 3.x (ADR 0002) | Permissioned, Go chaincode, matches how Indian govt chains are built |
| Fabric client | Fabric Gateway SDK for Go | The supported client since Fabric 2.4 |
| Timestamping | RFC 3161 TSA | Independent proof of time while Fabric has one org |
| Tests | `go test`, Testcontainers for Postgres, Fabric test network in CI nightly | Real Postgres in tests, not mocks |
| Observability | `slog` JSON logs, OpenTelemetry traces, Prometheus metrics | Standard, vendor-neutral |

Exact versions get pinned in `go.mod` in phase 1 after checking current releases.

## 6. Scaling path

Expected load is small (hundreds of reports a month in the pilot), so the design
targets correctness first. The known limits and their next step:

| Pressure | First limit | Next step |
|---|---|---|
| Ledger appends | Single `ledger.head` row lock; roughly a few thousand appends/s on one node | Shard the chain per organisation (one head per tenant), anchor a Merkle root of all heads |
| Observation table size | Tens of millions of rows | Partition by `created_at` month; observations are append-only so old partitions are read-only |
| Fabric throughput | Not a concern: we anchor one batch per N entries or per minute, not per row | — |
| Read load from reports | Report rendering joins many tables | Materialised report snapshot stored as JSON alongside the PDF |
| Multi-tenant isolation | App-level `organisation_id` filters | Postgres row-level security policies keyed on a session variable (phase 4) |

## 7. Failure modes

| Failure | Effect | Handling |
|---|---|---|
| Fabric down | Anchors lag | Outbox retries with backoff; `/health` reports anchor lag; alert after 1 h |
| Object store down | Cannot ingest new evidence | Ingest fails fast; no snapshot row without a stored object |
| Upload succeeds, DB commit fails | Orphan object | Objects are written under a pending prefix and promoted after commit; a sweeper deletes stale pending objects |
| Duplicate submit of the same document | — | Unique `(organisation_id, content_sha256)`; API returns the existing snapshot |
| Worker crashes mid-anchor | Fabric tx may or may not have committed | Chaincode `AnchorBatch` is idempotent on `(fromSeq, toSeq)`; retry is safe |
| Someone edits rows directly in Postgres | Silent tampering | Hash chain breaks; nightly `ledger verify` compares with Fabric and alerts |

## 8. Open questions

1. Hosting: one VM with Docker Compose is enough for the pilot. Do you have a
   preference (AWS Mumbai, Azure India, on-prem)? Government partners may
   require MeghRaj / empanelled clouds later.
2. Identity provider for phase 4: Keycloak self-hosted, or a managed OIDC?
