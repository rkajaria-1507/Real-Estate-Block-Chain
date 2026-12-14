# ADR 0002: Hyperledger Fabric as the blockchain, used as an anchor

- Status: Superseded by [ADR 0012](0012-anchor-on-base-with-rfc3161.md) (13 Dec 2026); accepted 6 Dec 2026, Raghav
- Deciders: Raghav

## Context

Raghav asked which blockchain is best for this product. The constraints:

- Records concern identifiable people's property; nothing personal may become
  public or permanent (DPDP, doc 04).
- The government track means integrating with NIC's Property Chain and
  state departments, who run permissioned chains on NIC infrastructure.
- No tokens, no gas fees, no crypto custody, no exposure to token regulation.
- The evidence memo (30 Nov 2026) argues no chain is needed at all, and that
  an RFC 3161 timestamp gives the same tamper evidence more cheaply.

## Decision

Use **Hyperledger Fabric 3.x**, permissioned, with a thin Go chaincode
(`recordanchor`) that stores only hash-chain batch heads, Merkle roots and
report hashes. Postgres stays the system of record (ADR 0003). Every batch is
also stamped with an RFC 3161 timestamp, so the product does not depend on the
chain to be tamper-evident.

## Options compared

| Option | Fit | Main problem |
|---|---|---|
| **Hyperledger Fabric** | Permissioned, known orgs, Go chaincode, private data, BFT ordering in 3.x. Reported as the platform under Andhra Pradesh's Mee Bhoomi pilot with NIC's PropertyChain framework, and among MeitY Vishvasya stack platforms | Project is "largely in maintenance mode" per LF Decentralized Trust's 2025 Q4 report, with maintainers concentrated at IBM |
| Hyperledger Besu (private EVM, QBFT) | Active, EVM tooling, permissioning | Solidity rather than Go; less aligned with what Indian govt chains use; EVM model brings token-shaped thinking |
| Public chain anchor (Ethereum, Polygon, Bitcoin via OpenTimestamps) | Cheap, operator-independent witness | Public permanence; a hash of a leaked deed can be correlated (memo, section 6); token and gas exposure; NKDA–Airchains' Polygon NFT plan was never confirmed live |
| R3 Corda | Strong for bilateral finance | Commercial licensing, JVM, not used for Indian land records |
| No chain: signed log + RFC 3161 | Cheapest, simplest, legally equal (still needs a section 63 certificate) | Not a multi-party witness; does not speak the government track's language |

## Why Fabric wins for us

1. It matches the government ecosystem we want to plug into, which is the only
   reason a chain adds value over a timestamp.
2. Permissioned membership lets a lender, an advocates' body or a department
   run a peer, which is what turns it into a real witness.
3. No token, no fees, no public data.

## Consequences and guardrails

- **A single-organisation Fabric network is only a slow database.** Until a
  second organisation runs a peer, the RFC 3161 stamp is the real external
  witness and we say so to customers.
- Chaincode stays tiny and behind a `ChainAnchor` Go interface. If Fabric's
  maintenance risk materialises or NIC offers an anchoring API, we swap the
  implementation (Besu, NIC Property Chain, or timestamp only) without touching
  the domain.
- Fabric operations (CAs, MSPs, orderers, channel updates) are real work for
  one developer. Dev uses the Fabric test network in Docker Compose; production
  topology waits for a partner org.

## Sources

- LF Decentralized Trust, Hyperledger Fabric 2025 Q4 update:
  https://lf-decentralized-trust.github.io/governance/project-updates/2025/2025-Q4-Hyperledger-Fabric
- NIC Property Chain concept note v1.1:
  https://www.blockchain.gov.in/Documents/Concept_Note_on_Property_Chain_Ver%201.1.pdf
- West Bengal property file evidence memo, 30 Nov 2026 (project files), sections 2 and 6
