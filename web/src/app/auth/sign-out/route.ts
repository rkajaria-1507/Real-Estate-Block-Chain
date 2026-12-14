import { NextResponse, type NextRequest } from 'next/server';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { E2E_TOKEN_COOKIE } from '@/lib/server-env';
import { isSameOrigin } from '@/lib/auth/same-origin';

/** POST only, so a link or image cannot sign someone out. scope=global ends every session. */
export async function POST(request: NextRequest) {
  const url = new URL(request.url);
  if (!isSameOrigin(request)) return new NextResponse('Forbidden', { status: 403 });
  const fd = await request.formData().catch(() => null);
  const scope = fd?.get('scope') === 'global' ? 'global' : 'local';
  const supabase = await createSupabaseServerClient();
  await supabase.auth.signOut({ scope });
  const res = NextResponse.redirect(new URL('/sign-in?notice=signed-out', url.origin), { status: 303 });
  res.cookies.delete(E2E_TOKEN_COOKIE);
  return res;
}
