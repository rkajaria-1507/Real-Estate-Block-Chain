# End-to-end tests

Browser tests against the real Go API and a local Postgres, with axe checks
(WCAG 2.2 AA; zero serious or critical violations) on every page visited.

```sh
pnpm test:e2e
```

## What starts

`e2e/support/global-setup.ts` brings up, in order:

1. **A test identity provider** (`support/idp.ts`) on `127.0.0.1:54330`. It
   serves a JWKS and mints ES256 tokens shaped like Supabase access tokens.
   The signing key is kept in `e2e/.state/` (gitignored) so the key id is stable.
2. **A fresh database** `dalil_e2e` (dropped and recreated), migrated and
   seeded with `go run ./cmd/seed` (fictional demo data).
3. **The Go API** on `127.0.0.1:8090` with `APP_ENV=development`,
   `AUTH_ISSUER`/`AUTH_JWKS_URL` pointing at the test IdP, simulated witnesses,
   the embedded worker and Postgres blob storage with a throwaway key.

Playwright's `webServer` then runs `next dev` on port 3100 with
`E2E_AUTH=1` and `API_BASE_URL=http://127.0.0.1:8090`.

Overrides: `E2E_PG_ADMIN_URL` (a superuser URL; default is the local dev
`registry` role), `E2E_DB_NAME`, `E2E_IDP_PORT`, `E2E_API_PORT`,
`E2E_WEB_PORT`, `CHROME_PATH`.

## The test-only auth adapter

Real sign-in goes through Supabase. Tests cannot, so the web app has one
narrow switch:

- `src/lib/server-env.ts` → `e2eAuthEnabled()` is true only when
  `NODE_ENV !== 'production'` **and** `E2E_AUTH === '1'`. `next build`/`next start`
  always run with `NODE_ENV=production`, so a deployed build cannot turn it on.
- When on, `getSession()` reads the access token from the `dalil_e2e_token`
  cookie instead of the Supabase session, and `proxy.ts` skips the Supabase
  refresh. Nothing else changes: the token is still sent as a Bearer token to
  the Go API, which verifies its signature against the configured JWKS. A
  token the API does not trust is rejected there exactly as in production.
- Tests sign in with `signInAs(page, 'advocate' | 'reviewer' | 'admin' | …)`
  from `support/fixtures.ts`, which mints a token for a seeded subject and
  sets the cookie.

For manual work against a local API: `node scripts/dev-idp.ts seed-advocate`
starts the IdP on 54329 and prints a cookie to paste into the browser.
