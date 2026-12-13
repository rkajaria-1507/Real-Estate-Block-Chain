import type { NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { UUID, errorFromUpstream, jsonError, requireSession } from '@/lib/api/route';

/** The portable proof bundle, as a file named after the document id. */
export async function GET(_request: NextRequest, ctx: { params: Promise<{ id: string }> }) {
  const { id } = await ctx.params;
  if (!UUID.test(id)) return jsonError(404, 'Not found', 'not_found');
  const denied = await requireSession();
  if (denied) return denied;
  const upstream = await apiFetch(`/documents/${id}/proof`);
  if (!upstream.ok) return errorFromUpstream(upstream);
  return new Response(upstream.body, {
    headers: {
      'Content-Type': 'application/json',
      'Content-Disposition': `attachment; filename="dalil-proof-${id}.json"`,
      'Cache-Control': 'private, no-store',
    },
  });
}
