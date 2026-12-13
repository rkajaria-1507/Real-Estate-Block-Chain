/**
 * Brings up what the browser tests need, in this order:
 * 1. the test identity provider (JWKS) — see idp.ts;
 * 2. a fresh Postgres database, migrated and seeded with the fictional demo data;
 * 3. the Go API, configured to trust the test identity provider.
 * The web app itself is started by Playwright's webServer with E2E_AUTH=1.
 */
import { execFileSync, spawn, type ChildProcess } from 'node:child_process';
import { randomBytes } from 'node:crypto';
import { mkdirSync } from 'node:fs';
import path from 'node:path';
import { IDP_ISSUER, IDP_JWKS_URL, startIdp } from './idp';

const REPO = path.resolve(import.meta.dirname, '..', '..', '..');
const ADMIN_URL =
  process.env.E2E_PG_ADMIN_URL ??
  'postgres://registry:registry-dev-only@localhost:5432/registry?sslmode=disable';
const DB = process.env.E2E_DB_NAME ?? 'dalil_e2e';

function dbUrl(): string {
  const u = new URL(ADMIN_URL);
  u.pathname = `/${DB}`;
  return u.toString();
}

async function waitFor(url: string, ms: number): Promise<void> {
  const until = Date.now() + ms;
  while (Date.now() < until) {
    try {
      if ((await fetch(url)).ok) return;
    } catch {
      // not up yet
    }
    await new Promise((r) => setTimeout(r, 500));
  }
  throw new Error(`timed out waiting for ${url}`);
}

export default async function globalSetup(): Promise<() => Promise<void>> {
  const idp = await startIdp();

  execFileSync(
    'psql',
    [
      ADMIN_URL,
      '-v',
      'ON_ERROR_STOP=1',
      '-c',
      `DROP DATABASE IF EXISTS ${DB} WITH (FORCE)`,
      '-c',
      `CREATE DATABASE ${DB}`,
    ],
    {
      stdio: 'pipe',
    },
  );

  const apiUrl = process.env.E2E_API_URL ?? 'http://127.0.0.1:8090';
  const env = {
    ...process.env,
    APP_ENV: 'development',
    DATABASE_URL: dbUrl(),
    AUTH_ISSUER: IDP_ISSUER,
    AUTH_JWKS_URL: IDP_JWKS_URL,
    MFA_REQUIRED: 'false',
    ANCHOR_WITNESSES: 'simulated',
    EMBEDDED_WORKER: 'true',
    ANCHOR_INTERVAL: '1s',
    ANCHOR_MAX_WAIT: '1s',
    BLOB_BACKEND: 'postgres',
    BLOB_MASTER_KEY: randomBytes(32).toString('base64'),
    HTTP_ADDR: new URL(apiUrl).host,
  };
  const bin = path.join(REPO, 'web', 'e2e', '.state', 'dalil-api');
  mkdirSync(path.dirname(bin), { recursive: true });
  execFileSync('go', ['build', '-o', bin, './cmd/api'], { cwd: REPO, stdio: 'inherit' });
  execFileSync('go', ['run', './cmd/seed'], { cwd: REPO, env, stdio: 'pipe' });

  const api: ChildProcess = spawn(bin, [], { cwd: REPO, env, stdio: ['ignore', 'ignore', 'inherit'] });
  await waitFor(`${apiUrl}/readyz`, 60_000);

  return async () => {
    api.kill('SIGTERM');
    await new Promise<void>((r) => idp.close(() => r()));
  };
}
