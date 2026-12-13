# ADR 0008: Supabase Auth as identity provider; Go verifies JWTs and owns authorisation

- Status: Accepted (13 Dec 2026)
- Supersedes: bcrypt password login and `iam.session` cookies from PR 2

## Context

Production needs email verification, password reset, one-time email links,
TOTP MFA, refresh-token rotation, brute-force protection and session
revocation. Building these in-house is a large, security-critical surface for
a one-developer team. Supabase is already our Postgres host.

## Decision

- Supabase Auth (GoTrue) issues sessions. The web app uses `@supabase/ssr` with
  httpOnly cookies and refreshes sessions in `proxy.ts`.
- The Go API accepts `Authorization: Bearer <JWT>` only. It verifies the
  signature against the project's JWKS (cached, refreshed on unknown `kid`),
  `iss`, `aud`, `exp`/`nbf`, and reads `sub`, `email`, `email_verified` (from
  `user_metadata`/claims) and `aal`.
- Authorisation stays in Go: `sub` maps to `registry.actor.external_subject`;
  role and organisation come from our tables, checked on every request.
- Sign-up is invite-only (see doc 10 §3). MFA (AAL2) is required for platform
  roles and `customer_admin`.

## Alternatives

- **Own auth in Go.** Full control, but password reset, MFA and rate limits
  are ours to get right forever. Rejected for now.
- **Clerk/Auth0.** Polished, but another vendor, cost per MAU, and data
  residency questions. Kept as a swap target: the API only needs JWKS.

## Consequences

- Email (personal data) lives in `auth.users`. Erasure must delete the
  Supabase user (admin API), documented in doc 04.
- Default Supabase SMTP only mails project members: custom SMTP is a launch
  gate.
- Moving providers = new issuer/JWKS config + replacing `web/src/lib/auth`.
