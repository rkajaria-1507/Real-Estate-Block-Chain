import { NextResponse, type NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { UUID, fileHeaders } from '@/lib/api/route';
import { getSession } from '@/lib/auth/session';

/** Streams the document from the API; the access is logged there before any byte is sent. */
export async function GET(request: NextRequest, ctx: { params: Promise<{ id: string }> }) {
  const { id } = await ctx.params;
  const origin = new URL(request.url).origin;
  if (!UUID.test(id)) return NextResponse.redirect(new URL('/documents', origin));
  if (!(await getSession())) return NextResponse.redirect(new URL(`/sign-in?next=/documents/${id}`, origin));
  const purpose = new URL(request.url).searchParams.get('purpose')?.slice(0, 200) ?? 'Opened in Dalil';
  const upstream = await apiFetch(`/documents/${id}/download?purpose=${encodeURIComponent(purpose)}`);
  if (!upstream.ok || !upstream.body) {
    return NextResponse.redirect(new URL(`/documents/${id}?download=failed`, origin), { status: 303 });
  }
  return new Response(upstream.body, { status: 200, headers: fileHeaders(upstream) });
}
