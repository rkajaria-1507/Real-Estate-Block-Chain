# 03 · Ledger and blockchain

Two layers, each doing the job it is good at:

1. **Postgres hash chain** (`ledger` schema): every evidence and report event,
   in order, each entry hashing the one before it. Fast, transactional with the
   business write, verifiable with one SQL query.
2. **Signed checkpoints, witnessed outside our systems** (ADR 0012): each
   batch of the hash chain becomes a checkpoint signed with our key, and its
   hash is stamped by an RFC 3161 timestamp authority and anchored on Base, a
   public Ethereum L2. This is what makes the history trustworthy to someone
   who does not trust us, because we alone can no longer rewrite it.

Nothing outside Postgres holds documents, personal data or even entry
hashes: only checkpoint hashes leave our systems.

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
ledger.signing_key (key_id PK, alg 'ES256', public_key_der UNIQUE, valid_from, valid_to)
ledger.checkpoint  (id, log_id, from_seq UNIQUE, to_seq, head_hash, merkle_root, entry_count,
                    prev_checkpoint_hash UNIQUE, issued_at, body bytea,   -- the exact signed bytes
                    checkpoint_hash CHECK (= sha256(body)), signature, key_id FK)
ledger.witness     (id, checkpoint_id, method, status, external_ref, proof jsonb, evidence bytea,
                    raw_tx, tx_hashes text[], nonce, attempts, last_error, next_attempt_at,
                    submitted_at, confirmed_at, UNIQUE (checkpoint_id, method))
ledger.anchor      -- before migration 00020; read-only history, no longer written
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
- Checkpoints are immutable the same way; witnesses may only move forward
  through their state machine (section 2.4), and `tx_hashes` only grows.
- None of this stops a database superuser. That is exactly why section 2 exists:
  a superuser can rewrite Postgres, but not a TSA's signed timestamp or a
  transaction on Base.

### 1.5 Verification

`ledgerctl verify` and the SQL function
`ledger.verify_chain(from, to)` recompute every hash and return the first seq
that does not match. A nightly job also recomputes each entity's
`payload_sha256` from its current business row, which catches edits to the
business tables themselves, and checks every checkpoint again (canonical body,
hash, signature under a key valid at `issued_at`, contiguity, Merkle root and
head recomputed from the entries). The same report is
`GET /internal/cron/verify`, scheduled nightly by
[deploy/supabase/cron.sql](../deploy/supabase/cron.sql).

## 2. Checkpoints and witnesses

The full rules are in the [anchoring spec](research/anchoring-spec.md); this
section says how the code implements them.

### 2.1 Checkpoint

One checkpoint per batch (up to `ANCHOR_BATCH_MAX` entries), independent of
any witness. Its body is RFC 8785 canonical JSON (`internal/jcs`):

```json
{"entry_count":500,"from_seq":1001,"head_hash":"<hex>","issued_at":"2026-12-13T06:40:00Z",
 "log_id":"wb-records/prod","merkle_root":"<hex RFC 6962 root over entry_hash[from..to]>",
 "prev_checkpoint_hash":"<hex, 64 zeros for the first>","to_seq":1500,"v":1}
```

`checkpoint_hash = SHA-256(body)`, signed ES256 by `CHECKPOINT_KMS_KEY_ID`
([ledger-keys.md](ledger-keys.md)). The database checks what it can on
insert: the hash matches the stored body, `from_seq` follows the newest
checkpoint and names its hash (no forks, no gaps), `issued_at` does not go
back, and `head_hash` is the entry hash at `to_seq`.

### 2.2 Worker

`chain.Worker.Run(ctx, budget)` runs from `cmd/worker` (a loop) or from
`/internal/cron/anchor` (bounded, 50 s by default, every 10 minutes):

1. Take the `ledger.worker_lease` row; a second runner finds it busy and
   stops. Every witness write is fenced by the lease, so a runner that lost it
   cannot overwrite the new holder's state.
2. Check the chain links of the new entries, then build and sign checkpoints
   until caught up. The checkpoint and its pending witness rows are inserted
   in one transaction.
3. Drive due witnesses, oldest checkpoint first, each with exponential
   backoff (15 s doubling to 30 min). A permanent error sets the witness to
   `failed`; an operator sets it back to `pending` after fixing the cause.
4. Log an alert when the oldest unwitnessed entry is older than
   `ANCHOR_ALERT_AFTER`.

### 2.3 Witnesses

| Method | Confirmed when | Stored |
|---|---|---|
| `rfc3161` | The TSA response parses as strict DER, its `messageImprint` is SHA-256 = checkpoint hash, the nonce matches, the signer has the timeStamping EKU and chains to `TSA_CA_CERTS`, `genTime` is within 5 minutes | DER `TimeStampResp` (`evidence`), serial, policy, genTime |
| `evm` | `anchor(checkpointHash)` receipt has status 1 and `EVM_CONFIRMATIONS` (10) blocks on top, and `anchoredAt` is non-zero | tx hash, block, log index, submitter, every tx hash tried |
| `fabric` | Optional, off the launch path (section 4) | tx id |
| `simulated` | Immediately; development only, refused in production | nothing that proves anything |

EVM idempotency, per spec section 3: read `anchoredAt` first and adopt an
existing anchor; sign, then **persist the raw transaction, hash and nonce
before broadcast**; on retry rebroadcast the same bytes; replace a stuck
transaction with the same nonce and fees 25% higher, keeping every hash; the
nonce is never below the highest one still open in the database. A crash at
any point therefore never sends two anchors for one checkpoint with
different nonces, and a re-anchor of a hash already on chain sends nothing.

### 2.4 Witness states

```
pending -> submitting -> submitted -> confirmed
   |           |             |
   +-----------+-------------+--> failed --(operator)--> pending
```

`confirmed` is final. A trigger enforces the transitions and that a
witness's identity (checkpoint, method) never changes.

## 3. Proofs

`GET /api/v1/ledger/entries/{seq}/proof` (holders of the ledger-view permission) and
`GET /api/v1/documents/{id}/proof` (anyone entitled to open the document)
return the proof bundle of spec section 5: subject, canonical payload, entry,
RFC 6962 audit path, signed checkpoint and every confirmed witness. Until a
witness has confirmed the covering checkpoint they answer 404 `not_anchored`.
The public check shows only the checkpoint hash, key id, time and witness
references, never the entry, payload or Merkle data.

Anyone can verify a bundle without our systems:

```sh
go run ./cmd/ledgerctl verify-proof bundle.json --file deed.pdf \
  --keys ledger-keys.json --tsa-roots cca-root.pem --rpc https://mainnet.base.org
```

1. SHA-256(file) = payload content hash = subject file hash
2. SHA-256(JCS(payload)) = entry payload hash
3. entry hash recomputes (section 1.2)
4. audit path leads from the entry hash to the checkpoint's Merkle root
5. checkpoint hash and signature under the key published for `key_id`, valid at `issued_at`
6. the RFC 3161 token stamps the checkpoint hash and chains to the given root
7. `anchoredAt(checkpoint hash)` is non-zero on the named chain and contract, and the `Anchored` event came from the published submitter

Exit 0 means every step passed; 3 means none failed but some could not be
checked with the inputs given; 1 means a step failed.

## 4. Later: Hyperledger Fabric

ADR 0002 chose Fabric; ADR 0012 supersedes it. A single-organisation Fabric
network witnesses nothing, so it waits for a partner organisation. The
adapter and chaincode below stay in the repository, behind the same witness
interface, and would stamp the same checkpoints as a third witness.

### 4.1 Topology by phase

| Phase | Organisations | Orderers | What it proves |
|---|---|---|---|
| Dev / CI | `PlatformMSP`, `PartnerMSP` (both ours, Fabric test network) | 1 Raft | The code works |
| Pilot | `PlatformMSP` only, 2 peers | 3 Raft | Little on its own; RFC 3161 and Base remain the witnesses. |
| Government / consortium | `PlatformMSP`, plus a lender, advocates' body or department running a peer | 4 BFT (tolerates 1 faulty) | Nobody can rewrite history alone |

A single-organisation blockchain is a slow database; we are honest about that
and treat the second organisation as the real milestone.

### 4.2 Channel and policies

- Channel: `wb-records`. One channel per state later (`<state>-records`).
- State database: **LevelDB**. Chaincode only does key lookups, so CouchDB rich
  queries are not needed, and LevelDB avoids phantom-read surprises.
- Endorsement policy for `recordanchor`:
  - pilot: `OR('PlatformMSP.peer')`
  - consortium: `AND('PlatformMSP.peer', OutOf(1, 'PartnerA.peer', 'PartnerB.peer'))`
  Changing it is a chaincode definition update approved by the orgs.

### 4.3 Chaincode `recordanchor` (Go)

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

## 5. NIC Property Chain integration (phase 5)

NIC's Property Chain concept note describes the same pattern: document hashes on
chain, documents off chain, nodes run by revenue and urban bodies, APIs for
verification agencies. We position as a **feeder and consumer**, not a rival:

- Outbound: an adapter (`internal/propertychain`) that submits our snapshot
  hashes in whatever schema Property Chain asks onboarding stakeholders to
  define.
- Inbound: Property Chain becomes one more `source_system`
  (`nic_property_chain`), so its records are compared like any other source.
- The adapter sits behind the same witness interface as Base and RFC 3161, so the
  core does not change when the integration does.

The concept note does not publish an API or name its platform, so this stays a
stub until we have a contact there.

## 6. Open questions

1. Which CCA-licensed TSA for production, and at what price? FreeTSA serves
   preview only.
2. Who reviews `CheckpointAnchor` before the mainnet deploy?
