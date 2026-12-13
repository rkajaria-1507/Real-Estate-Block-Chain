# ADR 0010: `main` is production; previews per PR; migrations from CI

- Status: Accepted (13 Dec 2026, Raghav: "main is the one we deploy every single time")

## Decision

- `main` is protected (rulesets: PR required, review, green required checks,
  linear history, no force-push). Every merge deploys production on Vercel.
- Every PR gets Vercel preview deployments for `web` and `api`.
- Production migrations run in a GitHub Actions job on merge to `main` with
  the owner database URL stored as an Actions secret. The serving role has no
  DDL rights. The cold-start migrator remains for preview only
  (`APP_ENV=preview`).
- Hosting-specific files are isolated: `vercel.json`, `web/vercel.json`,
  `deploy/`. The Go binary and the Next.js app do not import Vercel SDKs, so a
  move to Cloudflare or AWS touches only deployment config.

## Consequences

- One Supabase project is shared by preview and production until a second
  project exists; acceptable only while all data is fictional (launch gate).
