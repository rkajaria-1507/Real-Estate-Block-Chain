# Design documents

Read in order. Each document ends with its open questions; decisions that are
settled live in [`adr/`](adr/).

1. [00-plan.md](00-plan.md): scope, phases, milestones, success criteria
2. [01-architecture.md](01-architecture.md): system components and data flow
3. [02-domain-model.md](02-domain-model.md): the data model the code will implement
4. [03-ledger-and-blockchain.md](03-ledger-and-blockchain.md): hash chain, signed checkpoints and witnesses
5. [04-data-protection.md](04-data-protection.md): personal data and legal wording rules
6. [05-portal-and-document-bank.md](05-portal-and-document-bank.md): portal, review queue, document bank, credits

ADRs:

- [0001 Go for the backend and chaincode](adr/0001-go-backend.md)
- [0002 Hyperledger Fabric as the blockchain](adr/0002-hyperledger-fabric.md) (superseded by 0012)
- [0003 Postgres is the system of record; the chain holds hashes only](adr/0003-postgres-system-of-record.md)
- [0004 Reports never say "verified"](adr/0004-no-verified-wording.md)
- [0005 Credits are an append-only ledger; unlocks are entitlements](adr/0005-credits-and-entitlements.md) (proposed)
- [0011 Signed ledger checkpoints, witnessed by RFC 3161 and a Base L2 anchor](adr/0011-checkpoint-witnesses.md)
- [0012 Anchor on Base with RFC 3161; Fabric later](adr/0012-anchor-on-base-with-rfc3161.md)
- [0013 Credits as the first pricing policy](adr/0013-credits-billing-module.md)
