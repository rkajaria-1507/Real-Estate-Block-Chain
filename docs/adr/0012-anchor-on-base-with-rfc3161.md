# ADR 0012: Anchor on Base with RFC 3161; Fabric later

- Status: Accepted (13 Dec 2026)
- Supersedes: [ADR 0002](0002-hyperledger-fabric.md) (Hyperledger Fabric as the blockchain)
- Builds on: [ADR 0011](0011-checkpoint-witnesses.md) (signed checkpoints and witnesses)
- Spec: [docs/research/anchoring-spec.md](../research/anchoring-spec.md)

## Context

ADR 0002 chose a permissioned Fabric network. It also said, in its own
guardrails, that a single-organisation Fabric network is only a slow
database: it witnesses nothing until a second organisation runs a peer, and
no partner is lined up for launch. Running Fabric (CAs, MSPs, orderers) is
also work a Vercel + Supabase deployment cannot host. Meanwhile the RFC 3161
stamp that ADR 0002 added "so the product does not depend on the chain" was
doing all of the real witnessing.

The question for launch is therefore not "which chain" but "who, other than
us, can later show that our history was not rewritten".

## Decision

1. **One signed checkpoint per batch**, independent of any witness: RFC 8785
   canonical body with `from_seq`, `to_seq`, `head_hash`, RFC 6962
   `merkle_root`, `prev_checkpoint_hash`, `issued_at`; SHA-256 hashed and
   signed ES256 by an AWS KMS key (ap-south-1). Public keys are published at
   `/.well-known/ledger-keys.json` ([docs/ledger-keys.md](../ledger-keys.md)).
2. **Two witnesses stamp every checkpoint hash at launch:**
   - **RFC 3161** timestamp. Production: a CCA-licensed Indian TSA, its root
     pinned in `TSA_CA_CERTS`. Preview: FreeTSA. The DER response is stored
     and its `messageImprint`, nonce and signer are checked before the
     witness is marked confirmed.
   - **Base** (Ethereum L2). `anchor(bytes32)` on the non-upgradeable
     `CheckpointAnchor` contract ([contracts/](../../contracts)). Chain 84532
     (Base Sepolia) in development and preview, 8453 (Base mainnet) in
     production. Confirmed after receipt status 1 and 10 blocks on top.
3. **Hyperledger Fabric later.** The adapter and `chaincode/recordanchor`
   stay in the repo, behind the same witness interface, disabled and off the
   launch path. It becomes a third witness when a lender, advocates' body or
   department will run a peer.
4. **Simulated witness** for development and tests only; production refuses
   it at start-up.

## Why Base and RFC 3161

- Two independent witnesses of different kinds: a timestamp that Indian law
  already recognises (IT Act, BSA section 63 still needed) and a public chain
  that nobody, including us and the TSA, can rewrite.
- Only checkpoint hashes are published. Entry and leaf hashes never leave
  our systems, so a leaked deed cannot be correlated with the chain (the
  privacy objection to public chains in ADR 0002).
- No token exposure beyond a small hot-wallet balance for gas: under $30 a
  month worst case at a 10-minute cadence (spec s6).
- A stolen submitter key can only add hashes that match no signed
  checkpoint; it cannot block or rewrite ours, and the cold admin key rotates
  it. Continuity is proven off-chain by `prev_checkpoint_hash`.
- Anyone can check a proof bundle offline in seven steps
  (`go run ./cmd/ledgerctl verify-proof bundle.json --file doc.pdf --keys
  ledger-keys.json --tsa-roots roots.pem --rpc https://...`), without access
  to our systems.

## Options rejected

| Option | Why not now |
|---|---|
| Fabric only (ADR 0002) | Witnesses nothing until a second organisation runs a peer; cannot run on Vercel; project in maintenance mode |
| Ethereum mainnet | Same guarantees as Base for this use at 10-100x the fee |
| Polygon PoS | Weaker finality history; no advantage over Base for hash anchoring |
| OpenTimestamps (Bitcoin) | Hours to confirm and a calendar server in the path; no Go client we would trust in production |
| RFC 3161 only | One party (the TSA) to trust; no public, operator-independent record |

## Consequences

- Migration 00020 adds `ledger.signing_key`, `ledger.checkpoint` and
  `ledger.witness`; `ledger.anchor` becomes read-only history (its rows were
  simulated and prove nothing, so checkpoints start again at seq 1).
- Production needs, before launch: the KMS keys (ECC_NIST_P256 for
  checkpoints, ECC_SECG_P256K1 for the submitter) with an IAM role trusted by
  Vercel OIDC; a TSA contract and its root; the contract reviewed, deployed
  to Base mainnet with a hardware-wallet admin and verified on Basescan; the
  submitter funded (about $20 of ETH, alert below $5).
- A Supabase pg_cron job calls `/internal/cron/anchor` every 10 minutes
  ([deploy/supabase/cron.sql](../../deploy/supabase/cron.sql)); the daily
  Vercel crons stay as the fallback.
- Alerts (error-level logs with `alert=true`): entries unwitnessed for more
  than `ANCHOR_ALERT_AFTER` (60 min), a witness conflict (`ErrConflict`), a
  witness failing permanently, a ledger or checkpoint that does not verify.
