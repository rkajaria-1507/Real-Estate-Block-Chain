# 02 · Domain model

This is the model phase 1 implements. Every invariant listed in section 5 must
be enforced in the database where Postgres can express it, and covered by a test
either way.

## 1. Core idea in one paragraph

A **property unit** (a flat) stands on one or more **land parcels** (dags in a
mouza). Both are known to the outside world only through **identifiers** that
change over time (RS dag becomes LR dag; a KMC premises number gets
reassigned). What any authority says about them arrives as a **source
snapshot** (one document, as retrieved, on a date), from which we extract
**observations** (atomic facts). A lender opens a **diligence case** on a unit;
we compare observations across sources, record **mismatches**, and issue a
versioned **report** whose **findings** each cite a source and a date. Snapshots
and reports are appended to the **ledger**, which is anchored on Fabric.
Personal data lives only in **party**, which can be erased.

## 2. West Bengal glossary

| Term | Meaning | Where it lives in the model |
|---|---|---|
| Mouza | Revenue village, the unit of land survey | `admin_area` (level `mouza`) |
| JL no | Jurisdiction list number of a mouza, unique only inside a police station / block | `admin_area.jl_no` |
| Dag (plot) no | Survey plot number within a mouza | `identifier` (scheme `wb_rs_dag` or `wb_lr_dag`) |
| RS / LR | Revisional Survey / Land Reforms survey. LR renumbered many RS dags ("sabek" = old, "hal" = new) | Two identifier schemes with validity ranges on the same parcel |
| Khatian | Record of rights entry for a holder; one khatian lists many dags | `observation` (attribute `khatian_no`), **not** an identifier, because it names a holding, not a parcel |
| Shreni | Land classification (bastu, sali, danga, ...) | `observation` (attribute `land_classification`) |
| Premises no / assessee no | KMC's address and tax identifiers | `identifier` (schemes `kmc_premises_no`, `kmc_assessee_no`) on the property unit |
| Mutation | Municipal or revenue update of the owner after a transfer | `observation` from a `mutation` source |
| Deed no | Registered document number at a registry office (e.g. I-1234 of 2019, ARA-II) | `observation` (attribute `deed_no`) from the `wb_enathikaran_deed` source |
| e-Nathikaran | WB Directorate of Registration and Stamp Revenue's deed registration system | `source_system` `wb_enathikaran_deed` |
| Record of Title | NKDA's (New Town) municipal mutation record. Despite the name, not a title | `source_system` `nkda_record_of_title` |
| Katha, chatak, bigha, decimal | Local area units; Bengal values differ from other states | `area_unit` with a per-state conversion factor |
| CERSAI | Central registry of security interests (mortgages) | `source_system` `cersai` |

## 3. ERD

```mermaid
erDiagram
    ORGANISATION ||--o{ ACTOR : employs
    PARTY |o--o| ACTOR : "is (optional)"

    ADMIN_AREA ||--o{ ADMIN_AREA : contains
    ADMIN_AREA ||--o{ LAND_PARCEL : "mouza of"
    LAND_PARCEL ||--o{ PARCEL_LINEAGE : parent
    LAND_PARCEL ||--o{ PARCEL_LINEAGE : child
    PROPERTY_UNIT ||--o{ PROPERTY_UNIT : "building contains"
    PROPERTY_UNIT ||--o{ UNIT_PARCEL : "stands on"
    LAND_PARCEL ||--o{ UNIT_PARCEL : "under"
    IDENTIFIER_SCHEME ||--o{ IDENTIFIER : defines
    LAND_PARCEL ||--o{ IDENTIFIER : "known as"
    PROPERTY_UNIT ||--o{ IDENTIFIER : "known as"
    ADMIN_AREA ||--o{ IDENTIFIER : "unique within"

    SOURCE_SYSTEM ||--o{ SOURCE_SNAPSHOT : "retrieved from"
    ORGANISATION ||--o{ SOURCE_SNAPSHOT : owns
    SOURCE_SNAPSHOT ||--o{ OBSERVATION : yields
    ATTRIBUTE_DEFINITION ||--o{ OBSERVATION : types
    OBSERVATION |o--o| OBSERVATION : corrects
    LAND_PARCEL ||--o{ OBSERVATION : about
    PROPERTY_UNIT ||--o{ OBSERVATION : about
    PARTY ||--o{ OBSERVATION : "names (owner, chargeholder)"

    ORGANISATION ||--o{ DILIGENCE_CASE : orders
    PROPERTY_UNIT ||--o{ DILIGENCE_CASE : "subject of"
    DILIGENCE_CASE ||--o{ CASE_SNAPSHOT : uses
    SOURCE_SNAPSHOT ||--o{ CASE_SNAPSHOT : "used in"
    DILIGENCE_CASE ||--o{ MISMATCH : finds
    OBSERVATION ||--o{ MISMATCH : "left / right"
    DILIGENCE_CASE ||--o{ REPORT : issues
    REPORT ||--o{ REPORT_FINDING : contains
    SOURCE_SNAPSHOT ||--o{ REPORT_FINDING : cites

    LEDGER_ENTRY ||--o| LEDGER_ENTRY : "prev_hash"
    LEDGER_ANCHOR }o--|| LEDGER_ENTRY : "covers up to"
```

## 4. Entities

Conventions for every table: `uuid` primary keys (UUIDv7 generated in Go, so
they sort by time and index well), `created_at`, and for mutable tables
`updated_at` plus `row_version` for optimistic locking. Lookup data uses tables,
not Postgres enums, so adding a source or attribute is an `INSERT`.

### 4.1 Platform

| Entity | Key fields | Notes |
|---|---|---|
| `organisation` | kind (platform, lender, law_firm, broker, government, developer, individual), legal_name, short_code | The tenant boundary. Every case and snapshot belongs to one. |
| `actor` | organisation_id, kind (user, service), role, external_subject, party_id | Who wrote a row. Name and contact sit in `party`, so erasing a person keeps the audit trail. |

### 4.2 Property

| Entity | Key fields | Notes |
|---|---|---|
| `admin_area` | parent_id, level, name, lgd_code, jl_no | State > district > subdivision > block / municipality > mouza / ward. `jl_no` unique per parent. |
| `land_parcel` | mouza_id, status | No public number as a column: numbers are identifiers. |
| `parcel_lineage` | parent, child, event (split, merge), effective_on, evidence snapshot | Re-survey renumbering is **not** lineage. |
| `property_unit` | kind (flat, building, independent_house, commercial_unit, plot), parent_unit_id, label, floor_no, carpet/built-up area (sq m) | Flats nest in buildings, nothing else nests. |
| `unit_parcel` | unit, parcel, undivided_share | A flat's undivided share of the land under the building. |
| `identifier_scheme` | code, subject_kind, scope_level, value_pattern | e.g. `wb_lr_dag` is a land_parcel identifier unique within a mouza. |
| `identifier` | scheme, subject (parcel xor unit), scope_area_id, value_raw, value_normalised, valid_during, source_snapshot_id | Versioned with a date range. |

### 4.3 Evidence

| Entity | Key fields | Notes |
|---|---|---|
| `source_system` | code, custodian, record_kind | `wb_enathikaran_deed`, `wb_banglarbhumi_ror`, `kmc_assessment`, `kmc_mutation`, `nkda_record_of_title`, `cersai`, `ecourts`, `nic_property_chain`, `customer_document`. Kolkata district has no RoR on DILRMP, so a KMC flat's file is usually deed + KMC + CERSAI + litigation, and the khatian only appears for the underlying land where one exists. |
| `source_snapshot` | source_system, organisation_id, retrieved_by, retrieved_at, retrieval_method, source_record_ref, record_as_of, object_key, content_sha256, encryption_key_id, legal_basis, consent_id, visibility (private, catalog), series_key | Immutable. One per document as retrieved. The retrieval fields are exactly what an advocate needs to sign a BSA section 63 certificate for it. |
| `attribute_definition` | code, value_type, compare_rule, numeric_tolerance | Declares what a fact is and how to compare it. |
| `observation` | snapshot_id, attribute, subject (parcel xor unit), one typed value, party_id, party_share, extraction_method, confidence, corrects_observation_id | Immutable. A correction is a new row pointing at the one it corrects. |

Typed value columns: `value_text`, `value_numeric`, `value_date`, `value_bool`,
`party_id`, and for areas `area_raw` + `area_unit_code` + `area_sqm` (the last
computed in the database from `area_unit`, so conversions are never done
differently in two places).

### 4.4 Diligence

| Entity | Key fields | Notes |
|---|---|---|
| `diligence_case` | organisation_id, external_ref (lender's loan id), property_unit_id, status, due_at | Mutable workflow row. |
| `case_snapshot` | case_id, snapshot_id | Which evidence a case relies on. A lender sees only snapshots linked to its cases. |
| `mismatch` | case_id, rule_code, attribute, left/right observation, severity, status, resolution | `right_observation_id` null means "present in one source, absent in the other". Detection is idempotent on (case, rule, left, right). |
| `report` | case_id, version, status (draft, issued, withdrawn), content_sha256, object_key, issued_at/by | Issued reports are frozen. Withdrawal is a status change with a reason, never a delete. |
| `report_finding` | report_id, ordinal, kind (match, mismatch, not_found), source_system, snapshot_id, retrieved_on, statement | `statement` is checked against the wording guard (ADR 0004). |

### 4.5 Ledger (detail in doc 03)

| Entity | Key fields |
|---|---|
| `ledger.entry` | seq (gap-free), entity_type, entity_id, event, payload_sha256, prev_hash, entry_hash, actor_id, recorded_at |
| `ledger.head` | single row: last seq, last hash |
| `ledger.anchor` | from_seq, to_seq, head_hash, method (fabric, rfc3161, nic_property_chain), external_ref (tx id), proof, status |

### 4.6 Portal (detail in doc 05)

| Entity | Key fields | Notes |
|---|---|---|
| `account_property` | organisation_id, subject (unit xor parcel), relation (submitted, watching, client_file) | A profile list entry. Never evidence of ownership. |
| `submission` | organisation_id, submitted_by, subject, status, submitted_at, due_at, reviewer_id, decision_reason | Review queue. Files become snapshots only on acceptance. |
| `search_request` | organisation_id, address_text, land_details, subject (once matched), priority, due_at, status, route, sourcing_cost_paise | Route has no value for paid agents. |
| `snapshot_check` | series_key, checked_at, checked_by, outcome (unchanged, changed, not_found), snapshot_id | A re-check that found the same bytes still leaves a row. |
| `derived_document` | parent_snapshot_id, kind (transcription, translation), language, translator_party_id, certified, object_key, content_sha256 | Immutable. Certified requires a translator. |
| `credit_account` | organisation_id, balance, row_version | ADR 0005 |
| `credit_entry` | account_id, amount, kind, reference, idempotency_key | Append-only |
| `entitlement` | organisation_id, snapshot_id, unlocked_by, unlocked_at, price_credits, record_as_of | Unique per organisation and snapshot |
| `access_log` | actor_id, snapshot_id, action (view, download), purpose, at | Append-only, partitioned by month |

### 4.7 PII (detail in doc 04)

| Entity | Key fields |
|---|---|
| `pii.party` | kind, display_name, name_normalised, name_vernacular, father_or_spouse, pan_hmac, contact fields, erased_at |

## 5. Invariants

Each line is a test. **DB** means a constraint or trigger enforces it; **App**
means only Go code can, and the test lives there.

| # | Invariant | Where |
|---|---|---|
| I1 | A land parcel's area is a mouza (composite FK on `(id, level)`) | DB |
| I2 | No two subjects hold the same identifier value in the same scheme and scope on overlapping dates (exclusion constraint on a `daterange`) | DB |
| I3 | An identifier names a parcel or a unit, never both, and matches its scheme's subject kind (composite FK + CHECK) | DB |
| I4 | Identifiers are append-only; the only update allowed is closing an open validity range | DB |
| I5 | Snapshots and observations are never updated or deleted | DB |
| I6 | The same organisation cannot store the same document twice (unique `organisation_id, content_sha256`) | DB |
| I7 | An observation fills exactly the value column its attribute's type requires | DB |
| I8 | No free-text observation holds a person's name; names are party references | DB (type) + App (extraction) |
| I9 | An issued report is immutable except withdrawal with a reason | DB |
| I10 | No report finding contains "verified", "genuine", "clear title", "guarantee" or similar | DB (CHECK) + App (template) |
| I11 | Ledger entries are gap-free and each `prev_hash` equals the previous `entry_hash` | DB |
| I12 | An erased party has every personal field null and cannot be un-erased | DB |
| I13 | A case can only cite snapshots of its own organisation, unless the snapshot is shared | App (RLS in phase 4) |
| I14 | Flats and commercial units are the only units with a parent; only they have a floor | DB |
| I15 | Undivided shares of all units on one parcel do not exceed 1 | App (cross-row) |
| I16 | Parcel lineage has no cycles | App (recursive check on insert) |
| I17 | A credit balance is never negative and always equals the sum of its entries | DB (CHECK + row lock) + nightly job |
| I18 | One entitlement per organisation and snapshot; a repeated unlock charges nothing | DB (unique) |
| I19 | Only platform-obtained snapshots of public registers can be `catalog`; customer documents are always `private` | DB (CHECK on source system + owner) |
| I20 | A download is allowed only with an entitlement or by the snapshot's own organisation | App + RLS |
| I21 | A submission's files are not snapshots until it is accepted | App |
| I22 | A certified derived document names a translator | DB (CHECK) |
| I23 | No portal text, badge or certificate uses ADR 0004's banned words | App (templates) + review |

## 6. Example: one Kolkata flat

Flat 4B, Tower 2, on premises no. 12A Ballygunge Place (illustrative values only).

```
property_unit  building "Tower 2"        identifier kmc_premises_no = "12A BALLYGUNGE PLACE"
property_unit  flat "4B" parent=Tower 2  identifier kmc_assessee_no = "1100xxxxxxx"
unit_parcel    Tower 2 -> parcel P1 (share 1), flat 4B -> P1 (share 0.0412)
land_parcel P1 in mouza M (JL 12)        identifier wb_rs_dag = "345" [1990-01-01, 2012-06-30)
                                          identifier wb_lr_dag = "1021" [2012-07-01, )

source_snapshot S1 wb_enathikaran_deed       (deed I-1234/2019)  -> owner = party A, area = 1,150 sq ft
source_snapshot S2 kmc_mutation      (as of 2024-03)     -> owner = party B          <- mismatch: owner
source_snapshot S3 wb_banglarbhumi_ror (khatian 789)     -> land_classification = "bastu"
source_snapshot S4 cersai                                -> charge_registered = true <- mismatch vs seller declaration
```

The report then says, per finding: "Owner name in the registered deed (retrieved
2026-12-01) does not match the KMC mutation record (retrieved 2026-12-02)."
It never says which one is right.

## 7. Open questions

1. Which attributes does your real-estate partner check first? The v0.1 rule
   list (doc 00, section 4) comes from the evidence memo's file test.
2. Do we model builder–landowner development agreements in v0.1? They matter
   for new Kolkata projects but add a second chain of title.
3. Should a lender be able to share a snapshot with another lender (consent
   flow), or are snapshots strictly per organisation? Now sharper: the
   document bank needs a reuse rule (doc 05, section 5).
