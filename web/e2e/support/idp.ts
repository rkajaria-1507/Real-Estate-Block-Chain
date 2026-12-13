/**
 * Test identity provider for end-to-end runs. It stands in for Supabase Auth:
 * serves a JWKS at http://127.0.0.1:<port>/auth/v1/.well-known/jwks.json and
 * mints ES256 access tokens with Supabase's claims. The Go API is started
 * with AUTH_ISSUER/AUTH_JWKS_URL pointing here (allowed over http only when
 * APP_ENV is development or test). Never used outside tests.
 */
import { createServer, type Server } from 'node:http';
import { existsSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs';
import path from 'node:path';
import { exportJWK, generateKeyPair, importJWK, SignJWT, type JWK } from 'jose';

export const IDP_PORT = Number(process.env.E2E_IDP_PORT ?? 54329);
export const IDP_ISSUER = `http://127.0.0.1:${IDP_PORT}/auth/v1`;
export const IDP_JWKS_URL = `${IDP_ISSUER}/.well-known/jwks.json`;
const KID = 'e2e-key-1';
const STATE = path.resolve(import.meta.dirname, '..', '.state');
const KEY_FILE = path.join(STATE, 'idp-key.json');

type KeyFile = { privateJwk: JWK; publicJwk: JWK };

async function loadKey(): Promise<KeyFile> {
  if (existsSync(KEY_FILE)) return JSON.parse(readFileSync(KEY_FILE, 'utf8')) as KeyFile;
  const { privateKey, publicKey } = await generateKeyPair('ES256', { extractable: true });
  const k: KeyFile = {
    privateJwk: { ...(await exportJWK(privateKey)), kid: KID, alg: 'ES256' },
    publicJwk: { ...(await exportJWK(publicKey)), kid: KID, alg: 'ES256', use: 'sig' },
  };
  mkdirSync(STATE, { recursive: true });
  writeFileSync(KEY_FILE, JSON.stringify(k));
  return k;
}

export async function mintToken(
  sub: string,
  opts: { email?: string; aal?: 'aal1' | 'aal2'; ttlSeconds?: number; emailVerified?: boolean } = {},
): Promise<string> {
  const k = await loadKey();
  const key = await importJWK(k.privateJwk, 'ES256');
  return new SignJWT({
    role: 'authenticated',
    aal: opts.aal ?? 'aal2',
    session_id: `sess-${sub}`,
    email: opts.email ?? `${sub}@demo.invalid`,
    email_verified: opts.emailVerified ?? true,
    is_anonymous: false,
  })
    .setProtectedHeader({ alg: 'ES256', kid: KID, typ: 'JWT' })
    .setIssuer(IDP_ISSUER)
    .setAudience('authenticated')
    .setSubject(sub)
    .setIssuedAt()
    .setExpirationTime(`${opts.ttlSeconds ?? 3600}s`)
    .sign(key);
}

export async function startIdp(): Promise<Server> {
  const k = await loadKey();
  const body = JSON.stringify({ keys: [k.publicJwk] });
  const server = createServer((req, res) => {
    if (req.url?.endsWith('/.well-known/jwks.json')) {
      res.writeHead(200, { 'Content-Type': 'application/json' });
      res.end(body);
      return;
    }
    res.writeHead(404).end();
  });
  await new Promise<void>((resolve, reject) => {
    server.once('error', reject);
    server.listen(IDP_PORT, '127.0.0.1', () => resolve());
  });
  return server;
}
