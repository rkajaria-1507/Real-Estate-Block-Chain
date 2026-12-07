# 03 · Ledger and blockchain

Two layers, each doing the job it is good at:

1. **Postgres hash chain** (`ledger` schema): every evidence and report event,
   in order, each entry hashing the one before it. Fast, transactional with the
   business write, verifiable with one SQL query.
2. **Hyperledger Fabric channel** (`wb-records`): batches of the hash chain are
   anchored here, endorsed by every organisation that runs a peer. This is what
   makes the history trustworthy to someone who does not trust us, because we
   alone can no longer rewrite it.

The chain never holds documents or personal data, only hashes and ids.

## 1. Postgres hash chain

### 1.1 Tables

```sql
ledger.head   (id smallint PK CHECK (id = 1), last_seq bigint, last_hash bytea)   -- exactly one row
ledger.entry  (seq bigint PK,              -- gap-free, assigned under the head lock
               recorded_at timestamptz,
               entity_type text,            -- 'source_snapshot' | 'report' | 'party' | ...
               entity_id uuid,
               event text,                  -- 'recorded' | 'issued' | 'withdrawn' | 'erased'
               payload_sha256 bytea(32),
               prev_hash bytea(32),
               entry_hash bytea(32),
               actor_id uuid)
ledger.anchor (id, from_seq, to_seq, head_hash, method, external_ref, proof, status, anchored_at)
```

### 1.2 Hash definition

```
entry_hash = SHA-256( prev_hash
                   || be64(seq)
                   || be64(recorded_at as Unix microseconds, UTC)
                   || len16(entity_type) || entity_type
                   || entity_id (16 bytes)
                   || len16(event) || event
                   || payload_sha256 )
genesis prev_hash = 32 zero bytes
```

Length prefixes and fixed-width integers make the encoding unambiguous, so no
two different entries can serialise to the same bytes. The Go `ledger` package
and the SQL verification function implement the same encoding and are tested
against shared vectors.

`payload_sha256` is the SHA-256 of a **canonical JSON** of the business row (keys
sorted, no whitespace, RFC 8785 JCS), excluding any personal data. For a
snapshot that includes `content_sha256`, so the document itself is covered.

### 1.3 Appending without corrupting the chain

The naive design (take `max(seq)` or an identity value, read the latest hash,
insert) **breaks under concurrency**: two transactions read the same "latest"
hash and fork the chain, or an identity value is taken before the lock so `seq`
order differs from chain order, or a rollback leaves a gap. The design avoids
all three:

```sql
-- inside the same transaction as the business write, as late as possible
UPDATE ledger.head
   SET last_seq = last_seq + 1,
       last_hash = :new_hash          -- computed in the same statement via a function
 WHERE id = 1
RETURNING last_seq, last_hash;
```

- The `UPDATE` takes a row lock on the single head row, so appends are
  serialised and the chain cannot fork.
- `seq` is derived from the locked row, so it is gap-free and in chain order.
  A rolled-back transaction rolls back its head update too, so no gaps.
- Under `READ COMMITTED`, a waiting transaction re-reads the committed head
  after the lock is released. Under `REPEATABLE READ` / `SERIALIZABLE` it gets a
  serialization failure instead, which is safe but must be retried. **Ledger
  writes run in `READ COMMITTED` and the app retries on SQLSTATE 40001.**
- Append is the **last** statement before `COMMIT` to keep the lock short.

Cost: one hot row. On a single Postgres node this sustains a few thousand
appends per second, which is orders of magnitude above pilot load. If it ever
matters: one head per organisation, and anchor a Merkle root over all heads.

### 1.4 Immutability

- `BEFORE UPDATE OR DELETE` triggers on `ledger.entry` raise an error;
  `TRUNCATE` is blocked by a statement trigger.
- The app role has `INSERT, SELECT` only on `ledger.entry`.
- None of this stops a database superuser. That is exactly why section 2 exists:
  a superuser can rewrite Postgres, but not the copies held by other Fabric
  peers or an RFC 3161 timestamp.

### 1.5 Verification

`ledgerctl verify [--from N] [--to M]` and the SQL function
`ledger.verify_chain(from, to)` recompute every hash and return the first seq
that does not match. A nightly job also recomputes each entity's
`payload_sha256` from its current business row, which catches edits to the
business tables themselves, and checks each anchor's `head_hash` against
Fabric.

## 2. Fabric network

### 2.1 Why Fabric (summary of ADR 0002)

Permissioned membership (known organisations, no tokens, no gas), Go
chaincode, private data collections if ever needed. It is what Indian
government land pilots use: Andhra Pradesh's Mee Bhoomi blockchain (launched
July 2026 with NIC) is described as Hyperledger Fabric on NIC's PropertyChain
framework. Fabric 3.x adds a BFT ordering service.

What the chain does **not** do, and we never claim: stop a forged deed being
registered, make a record conclusive, or remove the need for a BSA section 63
certificate. In court, an anchored hash is an electronic record like any other;
a chain with a named government or lender node is easier to certify than one we
run alone.

### 2.2 Topology by phase

| Phase | Organisations | Orderers | What it proves |
|---|---|---|---|
| Dev / CI | `PlatformMSP`, `PartnerMSP` (both ours, Fabric test network) | 1 Raft | The code works |
| Pilot | `PlatformMSP` only, 2 peers | 3 Raft | Little on its own. **We also anchor every batch with an RFC 3161 timestamp**, and say so to customers. |
| Government / consortium | `PlatformMSP`, plus a lender, advocates' body or department running a peer | 4 BFT (tolerates 1 faulty) | Nobody can rewrite history alone |

A single-organisation blockchain is a slow database; we are honest about that
and treat the second organisation as the real milestone.

### 2.3 Channel and policies

- Channel: `wb-records`. One channel per state later (`<state>-records`).
- State database: **LevelDB**. Chaincode only does key lookups, so CouchDB rich
  queries are not needed, and LevelDB avoids phantom-read surprises.
- Endorsement policy for `recordanchor`:
  - pilot: `OR('PlatformMSP.peer')`
  - consortium: `AND('PlatformMSP.peer', OutOf(1, 'PartnerA.peer', 'PartnerB.peer'))`
  Changing it is a chaincode definition update approved by the orgs.

### 2.4 Chaincode `recordanchor` (Go)

Separate Go module at `chaincode/recordanchor`, built with
`fabric-contract-api-go`. Thin on purpose: it stores fingerprints and enforces
ordering, nothing else.

**World state**

| Key | Value |
|---|---|
| `batch~<state>~<toSeq zero-padded to 20>` | `AnchorBatch` |
| `head~<state>` | `{lastToSeq, lastHeadHash}` |
| `report~<reportId>~<version>` | `ReportRecord` |

```go
// AnchorBatch fingerprints ledger entries fromSeq..toSeq of the off-chain chain.
type AnchorBatch struct {
    State        string `json:"state"`        // "WB"
    FromSeq      uint64 `json:"fromSeq"`
    ToSeq        uint64 `json:"toSeq"`
    HeadHash     string `json:"headHash"`     // hex entry_hash at ToSeq
    MerkleRoot   string `json:"merkleRoot"`   // over entry_hash[FromSeq..ToSeq], for per-entry proofs
    EntryCount   uint32 `json:"entryCount"`
    SubmitterMSP string `json:"submitterMsp"` // from the client identity, never from args
    TxTime       string `json:"txTime"`       // from stub.GetTxTimestamp(), never time.Now()
}

// ReportRecord lets a third party check a report PDF against the chain.
type ReportRecord struct {
    ReportID      string `json:"reportId"`
    Version       uint32 `json:"version"`
    ContentSHA256 string `json:"contentSha256"`
    LedgerSeq     uint64 `json:"ledgerSeq"`
    Status        string `json:"status"` // "issued" | "withdrawn"
    IssuerMSP     string `json:"issuerMsp"`
    TxTime        string `json:"txTime"`
}
```

**Functions**

| Function | Rules |
|---|---|
| `AnchorBatch(state, fromSeq, toSeq, headHash, merkleRoot, count)` | `fromSeq == head.lastToSeq + 1` (no gaps, no overlaps). Re-submitting an identical batch returns the existing one (idempotent retry). A different batch for the same range is rejected. |
| `RecordReport(reportId, version, sha256, ledgerSeq)` | Write-once per `(reportId, version)`. |
| `WithdrawReport(reportId, version, reasonHash)` | Only from `issued`; the reason text stays off-chain. |
| `GetBatch`, `GetReport`, `GetHead` | Read-only queries. |
| `GetReportHistory(reportId, version)` | Uses `GetHistoryForKey`. |

**Chaincode rules** (non-determinism causes endorsement mismatches between peers):

- No `time.Now()`, random numbers, map iteration order, network or file I/O.
- All timestamps from `GetTxTimestamp()`; submitter from `GetClientIdentity()`.
- Validate every hex hash is 64 lowercase hex characters before writing.
- Keys built with `CreateCompositeKey`, never string concatenation.

### 2.5 Off-chain to on-chain flow

1. Business transaction appends `ledger.entry` and an `ops.outbox` row.
2. The worker claims pending outbox rows (`FOR UPDATE SKIP LOCKED`), groups
   them into a batch (every 500 entries or 60 seconds, whichever first), builds
   the Merkle root, and calls `AnchorBatch` through the Fabric Gateway client.
3. On commit it writes `ledger.anchor(method='fabric', external_ref=txID)` and
   marks the outbox rows published. It also requests an RFC 3161 token for the
   same head hash and stores it as a second anchor.
4. On failure it retries with exponential backoff. Because `AnchorBatch` is
   idempotent and ordered, a crash at any point is safe to retry.

### 2.6 Proving a single report to an outsider

Given a report PDF: compute its SHA-256, call `GetReport` on any peer, and
compare. For a single evidence snapshot: we hand over the entry, its Merkle
path, and the batch; they recompute the root and compare with `GetBatch`. No
access to our database is needed.

## 3. NIC Property Chain integration (phase 5)

NIC's Property Chain concept note describes the same pattern: document hashes on
chain, documents off chain, nodes run by revenue and urban bodies, APIs for
verification agencies. We position as a **feeder and consumer**, not a rival:

- Outbound: an adapter (`internal/propertychain`) that submits our snapshot
  hashes in whatever schema Property Chain asks onboarding stakeholders to
  define.
- Inbound: Property Chain becomes one more `source_system`
  (`nic_property_chain`), so its records are compared like any other source.
- The adapter sits behind the same `ChainAnchor` interface as Fabric, so the
  core does not change when the integration does.

The concept note does not publish an API or name its platform, so this stays a
stub until we have a contact there.

## 4. Open questions

1. Do you want the Fabric test network in Docker Compose in phase 2, or
   Kubernetes (Fabric operator) from the start? Compose is far simpler for one
   developer; this doc assumes Compose.
2. Which RFC 3161 timestamp authority? A free TSA is fine for the pilot;
   a licensed Indian CA's TSA carries more weight in court.
