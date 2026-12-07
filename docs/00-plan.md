# 00 · Plan

## 1. Problem

Buying or lending against a Kolkata flat means checking the same property in
five or six disconnected public records. Each record is kept by a different
authority, uses different identifiers, and is updated on a different schedule.
Lenders' legal teams (or panel advocates) do this by hand, and the mistakes that
matter are the **disagreements between records**: the deed says one owner, the
record of rights says another; the municipal area is 20 % larger than the deed;
a charge is registered that the seller did not disclose.

Nobody in the chain can later prove what a record said on the day the loan was
sanctioned. Records get corrected, PDFs get re-downloaded, and the diligence
file is a folder of screenshots.

## 2. What we are building

A backend that:

1. **Ingests evidence**: a document or API response that a customer or advocate
   lawfully obtained from a source (we never scrape). Each one becomes an
   immutable *source snapshot* with a SHA-256 fingerprint.
2. **Extracts observations**: atomic facts from a snapshot ("owner = party P",
   "area = 3 katha", "charge registered = true").
3. **Detects mismatches**: compares observations about the same property across
   sources using declared rules.
4. **Issues reports**: a versioned report that lists, per source, what matched
   and what did not, with the retrieval date. Wording is fixed: "matched
   source X on date Y". Never "verified", never "clear title".
5. **Proves integrity**: every snapshot and issued report is appended to a
   hash-chained ledger in Postgres, and batches of that ledger are anchored on a
   Hyperledger Fabric channel. Anyone holding a report can check it against the
   chain.

6. **Serves a portal** (added 7 Dec 2026, doc 05): customers log in, keep a
   list of properties, submit documents that the team reviews before they show,
   unlock documents from a document bank grouped by property, and ask the team
   to search for records that are missing. Delivery is portal-only, never email.

Two go-to-market tracks share this one codebase:

| Track | Customer | What they get |
|---|---|---|
| Lender diligence | Kolkata lenders' legal teams, panel advocates | Paid mismatch reports per property |
| Government integration | WB departments, NIC Property Chain | Our snapshots and reports anchored in a form Property Chain can consume, not a rival registry |

The co-founder meeting of 6 Dec 2026 makes **lawyers** the first channel for
the lender track: they use the document bank for client files and do the legal
interpretation themselves. Brokers come next; direct buyers and banks later.
Revenue models (credits, lawyer prepaid tiers, one-time buyer fee, express fee)
are shown in the pitch only; the prototype charges nothing.

### Evidence base

This plan takes its product shape from the *West Bengal property file evidence
memo* (third-party research, as of 30 Nov 2026; not independently re-checked
here). What we adopt from it:

- Indian title is presumptive. A registered deed records a document; a record
  of rights does not confer title (*Suraj Bhan*, 2007). So we compare records,
  we never certify them.
- West Bengal has at least four separate "property files" that do not update
  each other: the registered deed (e-Nathikaran), the khatian on Banglarbhumi,
  the KMC or NKDA municipal record (NKDA calls its one a Record of Title), and
  CERSAI. **Kolkata district shows 0 RoR entries on DILRMP**, so a
  khatian-first product misses the city's flat market.
- No public API exists for Banglarbhumi, e-Nathikaran or NKDA. Records come in
  only when a customer or their advocate obtains them lawfully.
- A hash does not detect a forgery that was hashed at the start.
- A blockchain printout needs a Bharatiya Sakshya Adhiniyam section 63
  certificate to be used in court, like any electronic record.

Where we differ: the memo concludes a blockchain is not required. Raghav chose
to keep one (6 Dec 2026), for the government track and as an external witness.
The design therefore makes the chain **additive**: the product works with the
Postgres hash chain plus an RFC 3161 timestamp alone, and the Fabric anchor
adds a multi-party witness on top. If the chain is ever dropped, nothing else
changes. See ADR 0002.

## 3. Non-goals

- Not a title registry. We do not decide who owns anything.
- No Aadhaar, in any form, anywhere.
- No scraping of government portals.
- No tokens, NFTs or public-chain transactions in the product path.
- No personal data on the blockchain, not even hashed field by field.
- No AI legal analysis, and no machine translation presented as certified.
- No email delivery of documents.
- No sourcing through paid agents; RTI, certified copies or customer-obtained
  records only.

## 4. Scope of v0.1 (first PR series)

**Kolkata flats first.** Region: Kolkata (KMC), Bidhannagar, New Town (NKDA)
and one adjoining registration district (South 24 Parganas or Howrah). A flat
in a KMC- or NKDA-assessed building, standing on one or more RS/LR dags. Rural
plots use the same model (land parcel + identifiers + observations) but get
fewer extraction rules in v0.1.

In scope:

- Postgres schema for the full domain model (doc 02), with migrations.
- Go domain packages: property, evidence, diligence, ledger, pii.
- Hash-chained ledger with a verification query.
- Fabric chaincode `recordanchor` (Go) and a local two-org test network.
- Outbox worker that submits ledger batches to Fabric.
- Mismatch rules, taken from the memo's file test:
  1. buyer in the latest deed differs from the holder on the khatian
  2. deed registered but municipal (KMC/NKDA) mutation missing or in another name
  3. CERSAI shows a charge the deed search did not
  4. sabek/hal dag (RS vs LR) mapping inconsistent between deed and khatian
  5. NKDA Record of Title disagrees with the registered deed
  6. area differs beyond tolerance between deed, municipal record and khatian
  7. land classification on the khatian is not compatible with a flat (e.g. not bastu)
- Report issuance with the wording guard.
- REST API (OpenAPI 3.1 spec first) for cases, snapshots, observations, reports.

- Portal (doc 05): server-rendered pages, submissions and review queue,
  document bank, unlock with granted credits, search requests.

Out of scope for v0.1: OCR, payments and billing, multi-state support, NIC
Property Chain live integration (we build the adapter interface and a stub).

## 5. Phases

| Phase | Outcome | Exit criteria |
|---|---|---|
| **0. Design** (this PR) | Plan, architecture, model, ledger, data-protection docs, ADRs | Raghav approves the docs |
| **1. Core model** | Migrations, Go domain types, repositories, unit + integration tests (Testcontainers) | `make test` green; all invariants in doc 02 have a test |
| **2. Ledger + chain** | Postgres hash chain, outbox, Fabric chaincode, local network via Docker Compose | Tampering with any snapshot row is detected by `ledger verify`; batch hashes visible on Fabric |
| **3. Diligence flow** | Cases, mismatch rules, report rendering and issuance | End-to-end test: 1 flat, 5 sources, 3 seeded mismatches all reported |
| **3b. Portal prototype** | Doc 05 prototype cut on 1 to 2 real properties | Demo to 3 lawyers: login, document bank, unlock, freshness flag, ledger proof on each document |
| **4. Pilot** | API hardening, auth (OIDC), RLS per organisation, deploy to one VM | 10 real reports run for one friendly lender or advocate |
| **5. Government track** | Property Chain adapter against their published API, second Fabric org | One department or NIC team reviews a demo |

Phases 1 to 3b are sequential. Phase 5 can start any time after phase 2.

## 6. How we know it works

- **Correctness**: a mismatch seeded in test data is always reported; an
  agreement is never reported as a mismatch (property-based tests on the rules).
- **Integrity**: editing any evidence row, report row, or ledger row directly in
  the database is detected by `ledger verify` and by comparing with Fabric.
- **Business** (the memo's stop/go test, run in parallel with phases 1 to 3):
  12 interviews, a manual rebuild of 20 completed files, then a paid concierge
  memo at about ₹1,000 a file. Go only if at least 4 of 8 paying users would pay
  ₹500 to 1,500 per file and at least 30 % of historical files had a mismatch
  that changed the opinion. Stop if users insist we certify title, or records
  cannot be obtained lawfully. The software should not get ahead of this test.

## 7. Team and constraints

- One backend developer (Raghav). Design must be operable by one person:
  a modular monolith, one Postgres, one object store, a small Fabric network.
- One real-estate domain expert and one economics researcher review rules and
  report wording.
- Hosting is undecided. Everything runs in Docker; nothing assumes a cloud.

## 8. Risks

| Risk | Mitigation |
|---|---|
| Source records are wrong (garbage in) | We report disagreement, not truth. Every finding cites source and date. |
| Fabric project slowing down (maintenance mode, IBM-heavy maintainers per the 2025 Q4 LF report) | Chaincode stays thin behind a `ChainAnchor` interface; ADR 0002 names the fallback |
| Single-org Fabric is just a slow database | Until a second org runs a peer, also anchor batch heads with an RFC 3161 timestamp; say so to customers |
| Ledger append becomes a bottleneck | Batch anchoring; single hot row only in Postgres; numbers in doc 03 |
| Legal exposure from report wording | DB-level wording guard + reviewed templates (ADR 0004) |
| Evidence not usable in court | Every snapshot keeps the provenance a BSA section 63 certificate needs (who, how, when, hash); reports ship with a certificate template the advocate signs |
| Forged documents hashed in good faith | Out of scope by design; reports say what each source showed, and cross-source mismatch is the only fraud signal we claim |
| DPDP Rules 2025 obligations (most in force from 13 May 2027) | Treated as the build target now, doc 04 |
| Personal data leaks into immutable storage | PII schema isolation, no PII on chain, crypto-shredding of documents (doc 04) |

## 9. Open questions for Raghav

1. Which lender or advocate do we design the first report for? Their current
   checklist decides the v0.1 rule set.
2. Is there a target date for the first pilot report?
3. Do we want OpenAPI-first (spec, then generated server stubs) or code-first?
   This plan assumes spec-first.
4. Which 1 to 2 real properties does the prototype use? The meeting's examples
   were rural plots; v0.1 is designed flats-first.
5. Doc 05 open questions: document reuse across customers, front end, credits
   per organisation.
