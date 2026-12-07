# Real Estate Block Chain

Tamper-evident property records for West Bengal, starting with Kolkata flats.

The system collects the public records a lender's legal team already pulls for a
property (registered deed, record of rights, municipal assessment and mutation,
charge registry, litigation), compares them, and issues a **mismatch report**
that states what each source said and when. Every piece of evidence and every
issued report is fingerprinted into an append-only hash chain and anchored on a
permissioned blockchain (Hyperledger Fabric), so anyone can later prove a report
was not altered.

It is **not** a land registry and never claims a title is "verified". A report
says "matched source X on date Y", nothing more.

> Status: design phase. Start with [`docs/`](docs/README.md). Code follows the
> design once it is reviewed.

## Documents

| Doc | What it answers |
|---|---|
| [Plan](docs/00-plan.md) | What we are building, in what order, and how we know it worked |
| [Architecture](docs/01-architecture.md) | Components, data flow, deployment, scaling path |
| [Domain model](docs/02-domain-model.md) | Entities, ERD, invariants, West Bengal identifiers |
| [Ledger and blockchain](docs/03-ledger-and-blockchain.md) | Hash chain, Fabric network, chaincode data model |
| [Data protection](docs/04-data-protection.md) | DPDP Act, no Aadhaar, erasure, report wording |
| [ADRs](docs/adr/) | Decisions and the alternatives we rejected |
