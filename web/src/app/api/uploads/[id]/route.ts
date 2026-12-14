import { NextResponse, type NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { UUID, errorFromUpstream, jsonError, requireSession } from '@/lib/api/route';
import { isSameOrigin } from '@/lib/auth/same-origin';

export async function DELETE(request: NextRequest, ctx: { params: Promise<{ id: string }> }) {
  const { id } = await ctx.params;
  if (!isSameOrigin(request)) return jsonError(403, 'Cross-site request refused.', 'forbidden');
  if (!UUID.test(id)) return jsonError(404, 'Not found', 'not_found');
  const denied = await requireSession();
  if (denied) return denied;
  const upstream = await apiFetch(`/uploads/${id}`, { method: 'DELETE' });
  if (!upstream.ok && upstream.status !== 404) return errorFromUpstream(upstream);
  return new NextResponse(null, { status: 204 });
}
