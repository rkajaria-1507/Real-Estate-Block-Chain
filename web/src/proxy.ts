import { createServerClient } from '@supabase/ssr';
import { NextResponse, type NextRequest } from 'next/server';
import { buildCsp } from '@/lib/csp';
import { publicEnv } from '@/lib/env';

/**
 * Runs before every page request:
 * 1. a fresh CSP nonce, on the request (Next reads it while rendering) and the response;
 * 2. Supabase session refresh, so Server Components see a valid access token.
 * Authorisation is not decided here: pages check the session server-side and
 * the API checks every call.
 */
export async function proxy(request: NextRequest) {
  const nonce = Buffer.from(crypto.randomUUID()).toString('base64');
  const csp = buildCsp(nonce, {
    dev: process.env.NODE_ENV === 'development',
    supabaseUrl: publicEnv.supabaseUrl,
  });

  const forwarded = () => {
    const h = new Headers(request.headers);
    h.set('x-nonce', nonce);
    h.set('Content-Security-Policy', csp);
    return h;
  };
  let response = NextResponse.next({ request: { headers: forwarded() } });

  const e2e = process.env.NODE_ENV !== 'production' && process.env.E2E_AUTH === '1';
  if (!e2e && publicEnv.supabaseUrl && publicEnv.supabasePublishableKey) {
    const supabase = createServerClient(publicEnv.supabaseUrl, publicEnv.supabasePublishableKey, {
      cookies: {
        getAll() {
          return request.cookies.getAll();
        },
        setAll(cookiesToSet, headers) {
          for (const { name, value } of cookiesToSet) request.cookies.set(name, value);
          response = NextResponse.next({ request: { headers: forwarded() } });
          for (const { name, value, options } of cookiesToSet) response.cookies.set(name, value, options);
          for (const [k, v] of Object.entries(headers ?? {})) response.headers.set(k, v);
        },
      },
    });
    // Refreshes an expiring session; do not put code between the client and this call.
    await supabase.auth.getClaims();
  }

  response.headers.set('Content-Security-Policy', csp);
  return response;
}

export const config = {
  matcher: [
    {
      source: '/((?!_next/static|_next/image|favicon.ico|icon.svg|robots.txt|sitemap.xml|api/).*)',
      missing: [
        { type: 'header', key: 'next-router-prefetch' },
        { type: 'header', key: 'purpose', value: 'prefetch' },
      ],
    },
  ],
};
