# 10 · Production platform plan (13 Dec 2026)

Replaces the server-rendered prototype portal (PR 2/3) with a product we can
put in front of law firms, lenders and government contacts. The domain model,
ledger, anchoring worker, review queue and document bank from docs 01–05 stay:
they were sound. What changes is everything a user touches (UI, identity,
onboarding, uploads), plus production hardening.

Working product name: **Dalil** (দলিল, the Bengali word for a deed). It lives
in one constant (`web/src/config/brand.ts`) so a rename is one line.

---

## 1. Requirements

### 1.1 Functional (launch scope)

| # | Capability | Who |
|---|---|---|
| F1 | Public site: what Dalil does, how the record trail works, who it is for, security page, request access | anyone |
| F2 | Public **document check**: drop a file (hashed in the browser, never uploaded) or paste a SHA-256 and see whether it matches a ledger entry, when, and its anchor proof | anyone |
| F3 | Sign in with email + password or a one-time email link; forgot/reset password; TOTP two-factor | users |
| F4 | Invite-only onboarding: platform staff create an organisation, invite its first admin; org admins invite members; invite accepted only by the invited, verified email | staff, org admins |
| F5 | Properties: list, search, add (Kolkata flat or rural plot with WB identifiers), property page with document timeline and freshness | customers |
| F6 | Owner/advocate uploads into a review queue; staff claim, inspect, accept or reject with reasons | customers, reviewers |
| F7 | Document bank: quote, unlock (pluggable billing, free today), download, integrity panel (hash, ledger position, Merkle proof, anchor status) | customers |
| F8 | Search requests for missing records; staff sourcing queue | customers, sourcers |
| F9 | Organisation settings: members, roles, invites, revoke access; account settings: profile, password, 2FA, sessions sign-out | everyone |
| F10 | Ledger explorer for staff: head, verify chain, anchors, per-entry proof | staff |
| F11 | Audit trail of every access and decision (exists: `portal.access_log`, ledger) | staff |

Out of launch scope (designed for, not built): mismatch reports, payments,
translation workflow, government integration API, Fabric network.

### 1.2 Non-functional

- **Scale target for year one:** ≤ 50 organisations, ≤ 500 users, ≤ 50k
  documents, ≤ 20 req/s peak. Design choices must not block 100× that.
- **Latency:** p95 < 300 ms for reads (Mumbai region, users in Kolkata).
- **Availability:** 99.5 % (single region; managed Postgres with PITR once on a
  paid plan).
- **Security:** OWASP ASVS L2 as the bar. No Aadhaar. PAN only as HMAC. PII
  erasable and never on chain. MFA required for platform staff and org
  admins. Every privileged action audited.
- **Legal wording:** never "verified" (ADR 0004). Reports say "matched source X
  on date Y".
- **Portability:** Vercel now; Cloudflare or AWS later without a rewrite.
- **Cost:** free tiers until first paying customer.

### 1.3 Constraints

One backend developer (Raghav), no designer, two non-dev co-founders. Vercel
Hobby, Supabase free tier (one project available), GitHub. Raghav prefers
zero manual steps; any unavoidable one is batched and asked once.

---

## 2. Architecture

```
 Browser ──HTTPS──► web (Next.js 16, Vercel, bom1)
   │                  │  Server Components / Server Actions (BFF)
   │                  │  Supabase SSR client: session in httpOnly cookies
   │                  │  forwards the user's access token (Bearer) ─────────┐
   │                  ▼                                                    ▼
   └──► Supabase Auth (GoTrue) ◄──JWKS── api (Go, Vercel Go runtime, bom1)
            issues ES256 JWTs                │ verifies JWT, resolves actor,
                                             │ RBAC + org scoping in services
                                             ▼
                                   Postgres (Supabase, ap-south-1)
                                   registry · pii · portal · ledger · blobstore
                                             │
                          Vercel Cron ──► anchor worker ──► anchor backend(s)
                                                            (see §6)
```

### 2.1 Decisions (ADRs)

| ADR | Decision | Why, in one line |
|---|---|---|
| [0007](adr/0007-nextjs-web-go-api.md) | Next.js web app as BFF in `web/`; Go stays a JSON-only API at repo root | A polished, accessible product UI needs a component model and client interactivity; domain logic stays in Go where it is tested |
| [0008](adr/0008-supabase-auth.md) | Supabase Auth is the identity provider; Go verifies JWTs via JWKS and owns authorisation | Do not hand-roll password reset, MFA, refresh rotation; keep authz where the data is |
| [0009](adr/0009-chunked-uploads.md) | Uploads go through the API in ≤ 4 MB chunks, hashed and encrypted server-side, behind `blob.Store` | Vercel caps bodies at 4.5 MB; avoids a new vendor and keeps encryption keys ours |
| [0011](adr/0011-checkpoint-witnesses.md) | Signed checkpoints witnessed by RFC 3161 + Base L2 anchor | Two independent witnesses, public verifiability, ~$10-30/month |
| [0010](adr/0010-environments-and-delivery.md) | `main` deploys production; every PR gets a preview; migrations run from CI, not on cold start | Raghav's branching rule; least privilege at runtime |

### 2.2 Why not a single Next.js app (drop Go)?

Rejected. ~9 k lines of tested Go (ledger, hash chain, Merkle proofs,
envelope encryption, review state machine, chaincode) would be rewritten for
no product gain, and Raghav is a Go/backend developer. The BFF keeps the
browser away from the API surface and lets us change either side alone.

### 2.3 Why not Vercel "Services" (one project, two runtimes)?

It is documented as experimental. Two projects (web, api) behind one domain
later (`app.` and `api.`, or a rewrite) is boring and portable: each is one
container on Cloud Run/Fargate/Fly or one Worker + container on Cloudflare.

### 2.4 Request path and trust boundaries

1. Browser talks only to `web`. Cookies: `HttpOnly; Secure; SameSite=Lax`.
   Supabase session refresh happens in Next.js `proxy.ts`.
2. `web` server code calls `api` with `Authorization: Bearer <access token>`
   and `X-Request-ID`. No service secret lives in `web`: it holds only public
   config (Supabase URL, publishable key, API base URL).
3. `api` verifies: signature against cached JWKS (ES256/RS256, kid rotation),
   `iss`, `aud=authenticated`, `exp`/`nbf` with 30 s leeway, `email_verified`
   for invite acceptance, `aal=aal2` for MFA-required roles.
4. `api` maps `sub` → `registry.actor.external_subject` → role + organisation.
   Deactivated actor ⇒ 403 even with a valid token (revocation is immediate,
   not token-lifetime bound).
5. Public endpoints (`/public/*`) are unauthenticated, rate-limited per IP in
   Postgres (serverless instances share no memory), and return no PII.

---

## 3. Identity and onboarding

- **Sign-up is closed.** The public site has "Request access" (stored in
  `portal.access_request`, staff triage). Accounts come from invitations.
- **Invitation:** `iam.invitation(id, org_id, email_normalised, role,
  token_hash, invited_by, expires_at, accepted_at, revoked_at)`. The raw token
  appears only in the link `/join/<token>`; we store SHA-256. 7-day expiry,
  single use, revocable.
- **Accept:** the invitee signs up or signs in with Supabase using the invited
  email, confirms it, then `POST /invitations/accept {token}`. The API checks
  token hash, expiry, the JWT's `email` equals the invite email and
  `email_verified`, then creates the actor (role from the invite) in one
  transaction.
- **MFA:** platform roles and `customer_admin` must reach AAL2. The API
  returns `403 mfa_required`; the web app routes to enrolment or challenge.
- **Bootstrap:** `go run ./cmd/ctl grant-platform-admin --email ...` links the
  first Supabase user to the platform organisation. Run once by an operator.
- **Erasure (DPDP):** erase `pii.party`, deactivate actor, delete the Supabase
  user via the admin API. Ledger keeps only hashes and ids.
- Removed: `pii.login_credential`, `iam.session`, bcrypt login (prototype
  only; migration drops them).

## 4. Uploads and storage (ADR 0009)

`POST /uploads {filename, size, sha256, content_type}` → upload id and part
size (4 MiB) · `PUT /uploads/{id}/parts/{n}` raw bytes · `POST
/uploads/{id}/complete` → server reassembles, recomputes SHA-256 (client
value is a hint only), sniffs magic bytes (PDF, JPEG, PNG, TIFF), enforces 25
MB, envelope-encrypts (AES-256-GCM, per-object DEK wrapped by
`BLOB_MASTER_KEY`), stores via `blob.Store`, deletes parts. Abandoned uploads
are swept after 24 h. The resulting blob id is attached to a submission or a
sourced document. `blob.Store` has a Postgres backend today; S3/R2 backend is
the scaling step (§9).

## 5. Web application

- **Stack:** Next.js 16 App Router, React 19, TypeScript strict, Tailwind CSS
  4 with our own tokens, Radix primitives for accessible behaviour (dialog,
  menu, tabs, tooltip), `openapi-typescript` + `openapi-fetch` client
  generated from `api/openapi.yaml`, Zod for form validation, Vitest +
  Testing Library, Playwright for end-to-end and accessibility (axe).
- **Design direction:** a records office, not a SaaS dashboard. Paper-white
  canvas, ink-black type, one deep green (stamp-paper ink) as the brand
  colour, vermilion reserved for the seal/proof motif and destructive
  actions. Serif display face for headings (editorial, document feel), a
  neutral grotesk for UI, monospaced for hashes and identifiers. Dense,
  calm tables; generous whitespace on the marketing site. No gradients, no
  glassmorphism, no emoji, no stock illustrations. Light theme first; dark
  theme from the same tokens.
- **Information architecture (signed in):** left rail with Properties,
  Documents, Uploads, Requests; staff section (Review, Sourcing, Ledger,
  Organisations, Access requests) shown only to staff; org settings and
  account under the avatar menu. Every list has empty, loading (skeleton),
  error and permission-denied states.
- **Accessibility:** WCAG 2.2 AA: keyboard reachable, visible focus, labelled
  controls, 4.5:1 contrast, reduced-motion respected. Axe runs in CI.
- **Security headers (web):** strict CSP with nonces, HSTS,
  `frame-ancestors 'none'`, `Referrer-Policy: strict-origin-when-cross-origin`,
  `Permissions-Policy` minimal, `X-Content-Type-Options: nosniff`.

## 6. Blockchain

The Postgres hash chain is the system of record; batches of entries are
committed as Merkle roots and anchored externally so tampering by anyone,
including us, is detectable. The anchor backend is pluggable
(`chain.Anchorer`). Production refuses `simulated`.

Adopted from the research thread ([spec](research/anchoring-spec.md), ADR
0011): one method-independent **signed checkpoint** per batch (RFC 8785 JCS
body, RFC 6962 Merkle root, ECDSA P-256 signature, chained by
`prev_checkpoint_hash`), stamped by every witness: an **RFC 3161 timestamp**
and an **anchor on Base** (Sepolia for preview, mainnet 8453 for production)
through a tiny non-upgradeable `CheckpointAnchor` contract. Fabric leaves the
launch path but keeps its adapter. Anchoring runs every 10 minutes (Supabase
`pg_cron` + `pg_net` calling the cron endpoint) and loops until caught up.
Keys: AWS KMS via Vercel OIDC in production; env keys only on testnet.

The product surfaces the proof everywhere it matters: document integrity
panel, public check page, ledger explorer, and a downloadable proof bundle a
third party can verify without us (seven steps in the spec).

## 7. API changes (Go)

- Delete `internal/web` (templates portal) and cookie-session auth.
- Add `internal/auth/jwt.go` (JWKS verifier with caching and kid rotation),
  `internal/iam` (invitations, members, organisations, access requests),
  `internal/upload` (chunked uploads), `internal/publicapi` (document check,
  access request), `internal/ratelimit` (Postgres fixed-window).
- Errors: RFC 9457 `application/problem+json` with stable `code`.
- Every list endpoint: cursor pagination (`?cursor=&limit=`), max 100.
- `X-Request-ID` echoed and logged; structured JSON logs; no PII in logs.
- OpenAPI 3.1 spec is complete (request and response schemas) and checked
  against handlers by a contract test.

## 8. Delivery (ADR 0010)

- **Branches:** `main` = production. Feature branches → PR → review + green
  checks → squash merge. Rulesets and workflows are owned by the CI/CD thread.
- **Checks:** Go (gofmt, vet, golangci-lint, unit + integration tests with
  Postgres, migrations from scratch + ledger verify), chaincode tests, web
  (lint, typecheck, unit, build, generated-client freshness), Playwright e2e
  against a local stack, CodeQL, dependency review, secret scanning.
- **Environments:** Vercel Preview per PR, Production from `main`. Supabase:
  one project today (shared by preview and production, which is acceptable
  only while there is no customer data). A separate production project is a
  launch gate (§10).
- **Migrations:** goose, run by a CI job on merge to `main` with the owner
  URL; the serving role never has DDL rights. The cold-start migrator stays
  available only for preview.

## 9. Scale path (revisit when)

| Trigger | Change |
|---|---|
| Blobs > 2 GB or DB > 70 % of plan | `blob.Store` S3/R2 backend, direct-to-bucket presigned uploads into a quarantine bucket, server-side copy + encrypt |
| Anchoring needs < 1 h latency | long-lived worker (container) instead of daily cron |
| > 100 req/s or heavy reports | read replica; move report generation to a queue |
| Second organisation runs a node | Fabric network as an additional anchor backend |
| Move off Vercel | `api` → container (Dockerfile exists); `web` → OpenNext on Cloudflare or a Node container |

## 10. Launch gates (before real customer data)

1. Separate Supabase production project; preview stays on the current one.
2. Custom SMTP for Supabase Auth on our own domain (default SMTP only mails
   project team members).
3. Rotate every secret that was posted during the prototype.
4. Production witnesses live: Base mainnet contract deployed and reviewed, KMS keys via OIDC, Indian CA TSA contract (ADR 0011).
5. Privacy notice and terms reviewed by counsel; DPDP consent text in invites.
6. Backups: PITR or nightly logical dump to separate storage.

## 11. Execution plan

| Step | Work | Owner |
|---|---|---|
| 1 | This plan + ADRs, self-review (§12) | lead |
| 2 | Go: JWT auth, IAM/invitations, uploads, public check, problem+json, rate limit, complete OpenAPI, tests | backend workstream |
| 3 | Web: design system, marketing site, auth flows, app shell, all screens against the generated client, unit + e2e tests | web workstream |
| 4 | Integrate, security review, accessibility pass, e2e on preview | lead |
| 5 | Vercel web project, preview deploy, PR into `main` | lead |
| 6 | Fold in ADR 0011 (anchoring) from the research thread | lead |

## 12. Self-review

Reviewed against the system-design, architecture, security, testing and
deploy checklists. Findings and what changed in this plan because of them:

1. **Token revocation gap.** A JWT stays valid until expiry (default 1 h)
   after a member is removed. → API resolves the actor on every request and
   rejects inactive actors; JWT expiry lowered to 15 min is recommended in
   the Supabase dashboard (launch gate list).
2. **Invite takeover.** Anyone holding the link could accept it. → acceptance
   requires the JWT email to equal the invite email and be verified.
3. **Preview deployments against the only database.** A PR could run a
   destructive migration. → migrations never run from previews against the
   shared project once it holds real data; separate production project is a
   launch gate. Until then the data is fictional.
4. **Rate limiting in memory does not work on serverless.** The prototype's
   limiter was per instance. → Postgres-backed fixed window, keyed by IP +
   route, with a cleanup job.
5. **Client-supplied hashes.** Trusting the browser's SHA-256 would let a
   client claim any hash. → server recomputes; the browser hash is only used
   for the public check, which reads, never writes.
6. **Upload body limit.** 4.5 MB on Vercel would silently break scanned
   deeds. → chunked uploads (ADR 0009).
7. **PII in auth provider.** Email lives in `auth.users`, outside our `pii`
   schema. → erasure procedure deletes the Supabase user; documented.
8. **Supabase lock-in.** → the API depends only on standard JWT/JWKS; swapping
   to Cognito, Auth0 or self-hosted GoTrue is config plus the web auth
   adapter (`web/src/lib/auth`).
9. **No e2e tests in the prototype.** → Playwright flows for sign-in, invite
   accept, add property, upload → review → unlock, public check; axe checks
   on every page.
10. **Cold-start migrations hold owner credentials at runtime.** → CI-run
    migrations for production (ADR 0010).
