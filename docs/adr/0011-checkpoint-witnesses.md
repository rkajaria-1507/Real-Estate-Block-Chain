# ADR 0011: Signed ledger checkpoints, witnessed by RFC 3161 and a Base L2 anchor

- Status: Accepted (13 Dec 2026), from the blockchain research thread
- Spec: [docs/research/anchoring-spec.md](../research/anchoring-spec.md)
- Amends: ADR 0002 (Fabric is no longer on the launch path)
- Implemented and decided in full by [ADR 0012](0012-anchor-on-base-with-rfc3161.md), which supersedes ADR 0002

## Decision

- Each batch of ledger entries becomes one checkpoint: canonical JSON (RFC
  8785) with `from_seq`, `to_seq`, `head_hash`, RFC 6962 `merkle_root`,
  `prev_checkpoint_hash`, `issued_at`; hashed and signed (ECDSA P-256).
- Every witness stamps the same checkpoint hash: RFC 3161 TSA token and an
  `anchor(bytes32)` call on a non-upgradeable `CheckpointAnchor` contract on
  Base (Sepolia in preview, mainnet in production).
- A proof bundle (file hash → payload → entry → inclusion path → signed
  checkpoint → witnesses) is verifiable offline by anyone, in seven steps.
- Anchoring cadence: every 10 minutes, looping until caught up.
- Keys: AWS KMS (ap-south-1) via Vercel OIDC for production; environment
  keys allowed only on testnet.

## Why

Two independent witnesses (a legally recognised timestamp in India and a
public chain) make tampering by anyone, including us, detectable without
trusting us. Base costs under $30/month worst case. Fabric needs a second
organisation running a node to add anything over a public chain.

## Consequences

- New tables `ledger.checkpoint`, `ledger.witness`; `ledger.anchor` is
  kept read-only and retired (migration 00020).
- Mainnet deployment needs a funded hot wallet, a hardware-wallet admin and a
  contract review (launch gate).
