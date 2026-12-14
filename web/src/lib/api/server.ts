import 'server-only';
import createClient, { type Middleware } from 'openapi-fetch';
import { headers } from 'next/headers';
import { forbidden, notFound, redirect } from 'next/navigation';
import type { paths } from './schema';
import { ApiError, isProblem, problemAction, syntheticProblem } from './problem';
import { apiBaseUrl } from '@/lib/server-env';
import { getSession } from '@/lib/auth/session';

export type ApiClient = ReturnType<typeof createClient<paths>>;

function requestId(): string {
  return crypto.randomUUID();
}

/**
 * The browser's address as our host saw it, forwarded so the API's per-IP
 * rate limits apply to the person, not to this server. The API trusts it only
 * as far as TRUSTED_PROXY_HOPS allows.
 */
async function clientIp(): Promise<string | null> {
  const h = await headers();
  const real = h.get('x-real-ip');
  if (real) return real.trim();
  const xff = h.get('x-forwarded-for');
  return xff ? (xff.split(',')[0]?.trim() ?? null) : null;
}

function baseClient(token: string | null, ip: string | null = null): ApiClient {
  const client = createClient<paths>({ baseUrl: `${apiBaseUrl()}/api/v1`, cache: 'no-store' });
  const mw: Middleware = {
    onRequest({ request }) {
      request.headers.set('X-Request-ID', requestId());
      if (token) request.headers.set('Authorization', `Bearer ${token}`);
      if (ip) request.headers.set('X-Forwarded-For', ip);
      return request;
    },
  };
  client.use(mw);
  return client;
}

/** Unauthenticated client for /public/* endpoints. */
export async function publicApi(): Promise<ApiClient> {
  return baseClient(null, await clientIp());
}

/** Client acting as the signed-in user. Redirects to sign-in when there is no session. */
export async function api(): Promise<ApiClient> {
  const session = await getSession();
  if (!session) redirect('/sign-in');
  return baseClient(session.accessToken, await clientIp());
}

/** Raw authenticated fetch for binary routes (downloads, upload parts). */
export async function apiFetch(path: string, init: RequestInit = {}): Promise<Response> {
  const session = await getSession();
  const headers = new Headers(init.headers);
  headers.set('X-Request-ID', requestId());
  if (session) headers.set('Authorization', `Bearer ${session.accessToken}`);
  return fetch(`${apiBaseUrl()}/api/v1${path}`, { ...init, headers, cache: 'no-store' });
}

type Result<T> = { data?: T; error?: unknown; response: Response };

/** Returns data or throws ApiError. */
export function unwrap<T>(r: Result<T>): T {
  if (r.error !== undefined || !r.response.ok) {
    const p = isProblem(r.error) ? r.error : syntheticProblem(r.response.status);
    throw new ApiError(p, r.response.headers.get('Retry-After'));
  }
  return r.data as T;
}

/**
 * For Server Components: return data, or turn the problem into navigation
 * (sign in, MFA, invitation page, 404, 403). Other errors reach error.tsx.
 */
export async function load<T>(p: Promise<Result<T>>): Promise<T> {
  const r = await p;
  try {
    return unwrap(r);
  } catch (e) {
    if (e instanceof ApiError) navigateFor(e);
    throw e;
  }
}

export function navigateFor(e: ApiError): void {
  const action = problemAction(e.problem, e.retryAfter);
  switch (action.kind) {
    case 'sign-in':
      redirect('/sign-in');
    case 'mfa':
      redirect('/mfa');
    case 'no-membership':
      redirect('/no-access');
    case 'inactive':
      redirect('/no-access?reason=inactive');
    case 'not-found':
      notFound();
    case 'forbidden':
      forbidden();
  }
}
