/**
 * CSRF guard for Route Handlers that change state. Browsers send Origin on
 * POST/PUT/DELETE; a request from another site is refused. (Server Actions
 * have the same check built in.)
 */
export function isSameOrigin(request: Request): boolean {
  const origin = request.headers.get('origin');
  if (!origin) return request.headers.get('sec-fetch-site') !== 'cross-site';
  const host = request.headers.get('x-forwarded-host') ?? request.headers.get('host');
  try {
    return new URL(origin).host === host;
  } catch {
    return false;
  }
}
