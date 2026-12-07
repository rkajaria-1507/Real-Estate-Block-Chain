# 05 · Portal and document bank

Source: co-founder meeting of 6 Dec 2026 (meeting summary and handwritten
notes). This doc turns the meeting's portal flow into design. It adds one
module, `portal`, on top of the evidence model in doc 02. The ledger and Fabric
design (doc 03) does not change; the portal's writes are simply more ledger
events.

## 1. What the meeting decided

| Area | Decision |
|---|---|
| Delivery | Upload and delivery only inside the portal, never by email |
| Owner uploads | Separate upload page; the team reviews (about 1 week); only accepted material shows on the profile |
| Pages | Login, About Us, profile with property list and "Add New", buttons "Add your land data here" and "All lands documents" |
| Document bank | Grouped by property, "More documents" per property, unlocked documents in their own section, downloadable |
| Freshness | Each document is as of its retrieval date; flag "updated on X, N updates waiting as of today" |
| Missing documents | Customer gives land details or an address; the team searches |
| Charging | Prototype charges nothing; revenue models are pitch-only |
| First channel | Lawyers, then brokers; direct buyers and banks later |
| Language | Certified human transcription and translation; no AI legal analysis |
| Support | Rule-based help or chatbot page |
| Prototype | 1 to 2 real properties, shown to lawyers, then government |

Wording: the meeting used "verified", "government verified" and "authentic".
ADR 0004 still applies to every screen, badge, certificate and pitch line. The
"written statement of documents checked" from the notes is a report in the
ADR 0004 sense: what was checked, where, when, and what matched.

## 2. Users and tenancy

Every account belongs to an `organisation` (doc 02, 4.1). Individuals (an owner
or a buyer) get a one-person organisation of kind `individual`, so tenancy,
RLS and credit accounts work the same for a law firm and for one person.

| Role | Can |
|---|---|
| `customer_member` | Add properties, submit documents, raise search requests, unlock and download |
| `customer_admin` | Above, plus manage members and see the organisation's credit balance |
| `platform_reviewer` | Review submissions, extract observations, accept or reject |
| `platform_sourcer` | Work search requests, ingest sourced records |
| `platform_admin` | Grant credits, set prices, withdraw documents |

## 3. Flows

### 3.1 Owner submission (review queue)

```mermaid
stateDiagram-v2
    [*] --> draft
    draft --> submitted: owner submits files + property details
    submitted --> in_review: reviewer claims (FOR UPDATE SKIP LOCKED)
    in_review --> needs_info: reviewer asks a question
    needs_info --> submitted: owner answers
    in_review --> accepted: files become snapshots, observations extracted
    in_review --> rejected: reason recorded
    accepted --> [*]
    rejected --> [*]
```

- `due_at = submitted_at + review_sla` (7 days by default, configurable per
  organisation). Overdue items surface on the reviewer queue first.
- Files are stored on upload under the pending prefix (doc 01, failure modes)
  and become `source_snapshot` rows (`source_system = customer_document`,
  `visibility = private`) only on acceptance. A rejected submission's objects
  are deleted by the sweeper after 30 days.
- Accepting a submission does **not** make the uploader the owner. The profile
  says "submitted by you", and ownership is only ever an observation from a
  source, compared like any other.
- A progress bar is out of the prototype; the status column is enough to
  render one later.

### 3.2 Search request ("we will get it searched")

```mermaid
stateDiagram-v2
    [*] --> open: address or land details
    open --> matched: sourcer links it to a property unit / parcel
    open --> cancelled
    matched --> sourcing: route chosen
    sourcing --> fulfilled: snapshots ingested
    sourcing --> not_found: "not found in source X as of date"
    fulfilled --> [*]
    not_found --> [*]
    cancelled --> [*]
```

- `priority` is `standard` or `express`; each has its own `due_at`. Express is
  the meeting's rush fee; in the prototype it changes only the due date.
- `route` is one of `rti`, `certified_copy`, `customer_obtained`,
  `public_portal_by_customer`. There is no route for a paid agent; we ingest
  only records obtained lawfully (doc 00, non-goals).
- `sourcing_cost_paise` is recorded per request so the unit economics in the
  pitch come from real numbers after the first few requests.
- "Not found" is a result, not a failure: it produces a report finding of
  kind `not_found` with the date.

### 3.3 Unlock and download

```mermaid
sequenceDiagram
    autonumber
    participant U as Customer
    participant API
    participant PO as portal
    participant PG as Postgres
    U->>API: POST /documents/{id}/unlock (Idempotency-Key)
    API->>PO: Unlock(account, snapshot, key)
    PO->>PG: BEGIN
    PO->>PG: SELECT entitlement WHERE org, snapshot
    alt already unlocked
        PO-->>API: existing entitlement, no charge
    else new
        PO->>PG: SELECT credit_account FOR UPDATE
        PO->>PG: price = current document price
        PO->>PG: INSERT credit_entry (-price), UPDATE balance (CHECK >= 0)
        PO->>PG: INSERT entitlement (price, snapshot, record_as_of)
        PO->>PG: ledger append ("entitlement","granted")
        PO->>PG: COMMIT
    end
    U->>API: GET /documents/{id}/download
    API->>PO: check entitlement, log access
    PO-->>U: 302 to signed URL (5 min), watermarked copy
```

- Entitlements belong to the **organisation**, not the user, so a law firm
  pays once per document, not once per associate.
- `UNIQUE (organisation_id, snapshot_id)` plus the idempotency key make a double
  click or a client retry free. Without both, a retry after a timeout charges
  twice.
- The credit account row lock serialises unlocks per organisation; the
  `balance >= 0` CHECK is the backstop. Checking the balance and then
  inserting without the lock lets two concurrent unlocks overspend.
- The price is copied onto the entitlement. A later price change never
  rewrites what someone paid.
- Downloads are a watermarked copy (account, time, "as of retrieval date
  YYYY-MM-DD"). Its hash differs from the original, so the document page shows
  the original's SHA-256 and ledger entry for checking.
- "Unlocked forever" means: for as long as the document is held. If it is
  withdrawn or crypto-shredded after an erasure request (doc 04), the
  entitlement stays and the page says "no longer available since DATE".
- Every download writes an access-log row (who, what, when, purpose). DPDP
  needs this; so will any dispute.

## 4. Freshness: "N updates waiting"

A document is a snapshot of one record on one date. Snapshots of the **same
record** form a series:

```
series_key = sha256(source_system_code || subject_id || normalised source_record_ref)
```

computed at ingest and stored on `source_snapshot`. Then, for an entitlement on
snapshot S:

- **updated on X** = the newest `record_as_of` in S's series
- **N updates waiting** = snapshots in the series with `record_as_of` later
  than S's that this organisation has not unlocked
- **last checked** = the latest `snapshot_check.checked_at` in the series

All three are computed by a query (or a materialised view refreshed on
ingest), never stored as a flag on the entitlement. A stored flag goes stale the
moment a new snapshot lands, and goes wrong if the newer one is withdrawn.

Bug avoided: re-retrieving a record that has not changed yields the same
bytes, and invariant I6 forbids storing the same document twice. Without a
separate `snapshot_check` row we could not say "checked again on 7 Jan 2027,
unchanged", which is exactly what the yearly re-search sells.

## 5. Reuse: who can see a document

This is the decision the unit economics hang on. At the meeting's lawyer tier
(₹1 lakh for 10 documents, so ₹10,000 each) against a sourcing cost of
₹10,000 to ₹20,000, a document sold once loses money. Margin needs reuse.

`source_snapshot.visibility`:

| Value | Who sees it | Which documents |
|---|---|---|
| `private` | The owning organisation only (I13) | Everything a customer uploads or obtains |
| `catalog` | Any customer account may unlock it | Only records the **platform** obtained itself as certified copies or RTI replies of public registers |

Proposed rule: customer-supplied documents are never `catalog`. A platform
copy of a public register entry may be. Even public records name owners and
heirs, so catalog access stays limited to professional accounts (lawyers,
banks) in the prototype, every access is logged, and counsel confirms the
basis before launch (doc 04, open questions). Whether certified copies of
registered deeds may be redistributed is a question for counsel, not a design
assumption.

## 6. Translation and transcription

`derived_document` holds a certified transcription or translation of a
snapshot: parent snapshot, kind, language, translator (a `pii.party`),
certified flag, object, SHA-256. It is immutable and appended to the ledger
like a snapshot. Machine output is never stored with `certified = true`;
a CHECK requires a translator when it is.

## 7. Credits

See ADR 0005. In short: an append-only `credit_entry` table per organisation,
a cached balance with `CHECK (balance >= 0)`, entry kinds `grant`, `purchase`,
`unlock`, `refund`, `expiry`, `adjustment`. The prototype uses only `grant`
and `unlock`, so the flow is real and nobody pays.

## 8. API (additions to the OpenAPI spec)

| Method and path | Purpose |
|---|---|
| `GET /me`, `GET /me/properties` | Profile and property list |
| `POST /properties` | Add New (creates unit or parcel stub + `account_property`) |
| `POST /submissions`, `POST /submissions/{id}/files`, `POST /submissions/{id}/submit` | Owner upload flow |
| `GET /review/queue`, `POST /review/{id}/claim`, `POST /review/{id}/decision` | Reviewer |
| `POST /search-requests`, `GET /search-requests/{id}` | Missing documents |
| `GET /properties/{id}/documents` | Document bank for one property, with lock state and freshness |
| `POST /documents/{id}/unlock` | Requires `Idempotency-Key` |
| `GET /documents/{id}/download` | 302 to a signed URL |
| `GET /credits`, `POST /admin/credits/grants` | Balance; grants |

Every document endpoint authorises on the entitlement or the snapshot's
organisation, never on the id alone. An id in a URL is not a permission.

## 9. Front end

Raghav is the only developer and works backend-first. Proposal: Go
`html/template` pages with htmx, served by the same binary, no SPA and no
second deployable. The JSON API stays the contract so a richer UI can replace
the pages later. Open question 2 below.

## 10. Prototype cut

| In | Out |
|---|---|
| 1 to 2 real properties, fully modelled | Payments, invoices, GST |
| Login, profile, property list, Add New | Progress bar |
| Submission + reviewer queue | AI chatbot (static help page instead) |
| Document bank, unlock with granted credits, download | Marketplace, listings, renting |
| Search request form + sourcer queue | Tax reminders, subscriptions |
| Freshness flag | Bank-facing API |
| Ledger + Fabric anchoring on, visible on each document page | |

## 11. Open questions for Raghav

1. Reuse model (section 5): catalog for platform-obtained public records only,
   or strictly per organisation?
2. Front end: server-rendered Go + htmx (proposed), or does someone else build
   a separate UI?
3. Which 1 to 2 properties for the prototype: a Kolkata flat, a rural plot,
   or one of each? The meeting's examples were rural.
4. Credits per organisation (proposed) or per user?
5. Review SLA: is 7 days a promise to show customers, or an internal target?
