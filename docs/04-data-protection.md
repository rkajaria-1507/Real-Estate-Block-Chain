# 04 · Data protection and legal wording

A property file holds personal data about owners, heirs, witnesses and
sometimes minors. We are a **data fiduciary** under the Digital Personal Data
Protection Act, 2023. The DPDP Rules, 2025 (G.S.R. 846(E), gazette dated
13 Nov 2025) phase in, with most operational rules in force from
**13 May 2027**. We build to the full rules now so nothing has to be
retrofitted. No land-records exemption has been found that would let a private
company hold khatians outside these duties.

## 1. Hard rules

| Rule | How the design enforces it |
|---|---|
| **No Aadhaar.** No number, no eKYC XML, no biometrics, no masked Aadhaar. | No column exists for it. Upload pipeline scans extracted text for 12-digit Verhoeff-valid numbers and redacts before storage. We are not an AUA/KUA and do not ask to be one. Lenders already run KYC. |
| No personal data on any blockchain, including hashes of individual fields | Chaincode accepts only ledger hashes, Merkle roots and report hashes (doc 03). Field-level hashes of names or PAN are brute-forceable and never leave Postgres. |
| Personal data only in the `pii` schema | `observation` stores owners as `party_id`; DB types make a name in a text observation a type error (invariant I8). |
| PAN never stored in clear | `pan_hmac = HMAC-SHA256(pepper, normalised PAN)`; the pepper lives in the KMS, not in the database or its backups. |
| Documents encrypted at rest with per-document keys | Envelope encryption: each object has its own data key, wrapped by a KMS key. `source_snapshot.encryption_key_id` points at it. |
| Purpose-limited access | A lender sees only snapshots linked to its own cases (I13; Postgres RLS in phase 4). |

## 2. Lawful basis and consent

- Each `source_snapshot` records `legal_basis` (for example "borrower consent
  for loan application X", "advocate engagement by lender Y") and a
  `consent_id` where consent is the basis.
- Consent is specific to a case and a purpose, time-limited, and revocable. A
  consent record lists the data principal, the purpose, the case, the expiry, and
  the notice version shown.
- Revocation stops new processing for that case immediately and starts the
  retention clock for erasure.
- Co-owners and heirs can deadlock consent (memo, section 2). Where a lender's
  legitimate use applies instead, the basis is recorded as such; we do not
  invent consent.

## 3. Erasure without breaking the ledger

The ledger is append-only and the right to erasure is not. They meet like this:

1. **Ledger entries never contain personal data.** They hold
   `payload_sha256` of a canonical JSON that excludes personal fields, so
   nothing on the chain or in `ledger.entry` needs erasing.
2. **Parties are scrubbed in place.** `pii.erase_party(id, reason)` nulls every
   personal column and sets `erased_at`. The row and its id stay so foreign keys
   and audit links remain valid; a DB constraint guarantees an erased row is
   empty and cannot be un-erased (invariant I12). The erasure itself is a
   ledger event (`party`, `erased`) with no personal data in the payload.
3. **Documents are crypto-shredded.** Deleting a document's data key in the KMS
   makes every copy, including backups, unreadable. The snapshot row keeps
   `content_sha256`, so the ledger still proves *a* document with that hash
   existed, without being able to show it.
4. **Retention**: default retention for snapshots is the lender's contractual
   period (to be agreed, typically loan tenure plus limitation), after which
   step 3 runs automatically.

## 4. Breach readiness

- Personal data stores are three: `pii` schema, the object store, the KMS.
  Breach scope analysis starts there.
- Access to `pii` is via a separate DB role used only by the `pii` module;
  every read is logged with actor and purpose.
- The DPDP Rules require notifying the Board and affected people; a runbook
  for that is a phase 4 deliverable.

## 5. Report wording (ADR 0004)

Reports are the product and the main source of liability. A panel advocate has
a narrow shield for a wrong opinion (*CBI v. K. Narayana Rao*, 2012); we have
none, so we never give an opinion.

**Always**

- "Assembled from the following sources on these dates."
- "Matched `<source>` (retrieved `<date>`)."
- "Does not match: `<source A>` shows X, `<source B>` shows Y."
- "Not found in `<source>` as of `<date>`."
- Closing line on every report: "This is not a title opinion. No conclusion
  about ownership is expressed."

**Never**: verified, verification passed, genuine, authentic, clear title,
clean title, marketable title, guaranteed, certified, safe to lend, approved,
green tick or any pass/fail badge.

Enforced twice: the report template only has the allowed sentence shapes, and
`report_finding.statement` carries a CHECK constraint rejecting the banned
words, so a template bug or a hand-written note cannot ship them.

### 5.1 Portal and pitch copy

The same rule covers every portal screen, badge, written statement and pitch
deck. The meeting of 6 Dec used "government verified", "authentic copies" and
"verified certificate"; the allowed versions are "matched the
Banglarbhumi record retrieved on DATE", "certified copy obtained from
SOURCE on DATE" and "statement of records checked". A freshness badge says
"updated", never "verified as of".

Downloading a document does not move liability to the customer. Liability is
set by the terms of use and the wording above.

## 6. Court use

Every report bundle includes the evidence needed for a Bharatiya Sakshya
Adhiniyam section 63 certificate: for each snapshot, who retrieved it, from
which system, by what method, when, and its SHA-256; plus the ledger entry,
anchor and timestamp token. The certificate itself is signed by a person in
responsible control (the customer's advocate or our designated officer; this is
an open question for counsel).

## 7. Open questions for counsel

1. Who signs the section 63 certificate: us, the advocate, or both?
2. Retention period per lender contract.
3. Do we need a DPDP consent manager integration for borrower consent, or is
   the lender's own consent flow enough?
4. May the platform resell access to its certified copies of public register
   entries (doc 05, section 5) to other customers?
5. Do credits sold for money count as a prepaid payment instrument, and how is
   GST charged on them?
6. Is any licence or registration needed to run the document bank? The
   meeting assumed none; this has not been checked.
