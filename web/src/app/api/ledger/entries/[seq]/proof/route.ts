import type { NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { errorFromUpstream, jsonError, requireSession } from '@/lib/api/route';

export async function GET(_request: NextRequest, ctx: { params: Promise<{ seq: string }> }) {
  const { seq } = await ctx.params;
  if (!/^\d{1,18}$/.test(seq)) return jsonError(404, 'Not found', 'not_found');
  const denied = await requireSession();
  if (denied) return denied;
  const upstream = await apiFetch(`/ledger/entries/${seq}/proof`);
  if (!upstream.ok) return errorFromUpstream(upstream);
  const body = (await upstream.json()) as { bundle?: unknown };
  return new Response(JSON.stringify(body.bundle ?? body, null, 2), {
    headers: {
      'Content-Type': 'application/json',
      'Content-Disposition': `attachment; filename="dalil-proof-entry-${seq}.json"`,
      'Cache-Control': 'private, no-store',
    },
  });
}
