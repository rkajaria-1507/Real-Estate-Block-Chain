import 'server-only';
import { cookies } from 'next/headers';
import { cache } from 'react';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { E2E_TOKEN_COOKIE, e2eAuthEnabled } from '@/lib/server-env';

export type SessionUser = {
  id: string;
  email: string | null;
  aal: 'aal1' | 'aal2' | null;
};

export type Session = { user: SessionUser; accessToken: string };

function decodeClaims(token: string): Record<string, unknown> | null {
  const part = token.split('.')[1];
  if (!part) return null;
  try {
    return JSON.parse(Buffer.from(part, 'base64url').toString('utf8')) as Record<string, unknown>;
  } catch {
    return null;
  }
}

function toUser(claims: Record<string, unknown>): SessionUser | null {
  const sub = claims.sub;
  if (typeof sub !== 'string' || !sub) return null;
  const aal = claims.aal === 'aal2' ? 'aal2' : claims.aal === 'aal1' ? 'aal1' : null;
  return { id: sub, email: typeof claims.email === 'string' ? claims.email : null, aal };
}

/**
 * The signed-in user and the access token to forward to the API, or null.
 *
 * getClaims() checks the JWT signature (against the project's JWKS for
 * asymmetric keys, or with the Auth server otherwise), so a forged cookie is
 * never trusted. The API verifies the token again on every call.
 */
export const getSession = cache(async (): Promise<Session | null> => {
  if (e2eAuthEnabled()) {
    const token = (await cookies()).get(E2E_TOKEN_COOKIE)?.value;
    if (!token) return null;
    const claims = decodeClaims(token);
    const user = claims ? toUser(claims) : null;
    return user ? { user, accessToken: token } : null;
  }
  const supabase = await createSupabaseServerClient();
  const { data, error } = await supabase.auth.getClaims();
  if (error || !data?.claims) return null;
  const user = toUser(data.claims as Record<string, unknown>);
  if (!user) return null;
  // The token itself comes from the cookie session, which getClaims has just validated.
  const { data: s } = await supabase.auth.getSession();
  const accessToken = s.session?.access_token;
  if (!accessToken) return null;
  return { user, accessToken };
});
