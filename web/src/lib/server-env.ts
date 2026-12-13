import 'server-only';

/** Where the Go API lives. Read at request time so one build serves every environment. */
export function apiBaseUrl(): string {
  const raw =
    process.env.API_BASE_URL ?? (process.env.NODE_ENV === 'production' ? '' : 'http://localhost:8080');
  if (!raw) throw new Error('API_BASE_URL is not set');
  return raw.replace(/\/+$/, '');
}

/**
 * Test-only authentication for end-to-end runs (see e2e/README.md). It can
 * never be on in a production build: NODE_ENV is inlined as "production" by
 * `next build`, so this whole branch is removed from the bundle.
 */
export function e2eAuthEnabled(): boolean {
  if (process.env.NODE_ENV === 'production') return false;
  return process.env.E2E_AUTH === '1';
}

export const E2E_TOKEN_COOKIE = 'dalil_e2e_token';
