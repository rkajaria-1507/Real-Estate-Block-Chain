# ADR 0001: Go for the backend service and the chaincode

- Status: Accepted (6 Dec 2026, Raghav)
- Deciders: Raghav

## Context

One backend developer builds and runs everything. The product needs a REST API,
a background worker, Postgres access with careful locking, and Hyperledger
Fabric chaincode.

## Decision

Write the service (`cmd/api`, `cmd/worker`, `cmd/ledgerctl`) and the chaincode
(`chaincode/recordanchor`) in Go.

Libraries: `pgx` v5 and `sqlc` for data access, `goose` for SQL migrations,
`chi` plus `oapi-codegen` from an OpenAPI 3.1 spec, `fabric-contract-api-go`
for chaincode, the Fabric Gateway client for Go, `slog` and OpenTelemetry.
Versions are pinned in `go.mod` in phase 1 after checking current releases.

## Alternatives considered

| Option | Why not |
|---|---|
| Java 21 + Spring Boot | Strong for enterprise and bank IT, but a second language for chaincode or Java chaincode, which is less used; heavier to run for one person |
| Python + FastAPI | Fastest to start, weakest at the concurrency and typing this ledger needs |
| Node/TypeScript | Fabric supports it, but no advantage over Go here |

## Consequences

- One language and toolchain across service and chain.
- No ORM: SQL is explicit, which suits the locking in doc 03 but means writing
  more SQL by hand. `sqlc` keeps it typed.
- Bank or government IT teams that prefer Java integrate over REST, so this
  does not leak to customers.
