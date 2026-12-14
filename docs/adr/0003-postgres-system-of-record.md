# ADR 0003: Postgres is the system of record; the chain holds hashes only

- Status: Accepted (6 Dec 2026)

## Context

We could store records on the chain (world state), or keep them in a database
and put only fingerprints on the chain.

## Decision

Postgres holds all business data. Documents live encrypted in an S3-compatible
object store. The `ledger` schema keeps a gap-free SHA-256 hash chain of every
evidence and report event, written in the same transaction as the business
row. Batches of that chain are anchored to Fabric and RFC 3161 asynchronously
through a transactional outbox.

## Why

- Erasure: data on a chain cannot be erased; DPDP requires it (doc 04).
- Queries: mismatch detection is relational work (joins across sources,
  identifiers over time). Fabric world state is a key-value store.
- Availability: a Fabric outage must not stop a lender getting a report.
- Cost: one Postgres is cheap to run and back up; chain storage is not.
- NIC's own Property Chain concept note uses the same split: hashes on chain,
  documents off chain.

## Consequences

- A database superuser can alter rows; detection relies on the hash chain plus
  external anchors (doc 03, section 1.5). Nightly verification is mandatory.
- Ledger appends serialise on one row; fine at pilot scale, sharding path in
  doc 01.
