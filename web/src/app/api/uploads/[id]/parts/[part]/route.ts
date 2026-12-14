import { NextResponse, type NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { UUID, errorFromUpstream, jsonError, requireSession } from '@/lib/api/route';
import { isSameOrigin } from '@/lib/auth/same-origin';

const MAX_PART = 4 * 1024 * 1024;

/** One part of at most 4 MiB, passed through as raw bytes. */
export async function PUT(request: NextRequest, ctx: { params: Promise<{ id: string; part: string }> }) {
  const { id, part } = await ctx.params;
  if (!isSameOrigin(request)) return jsonError(403, 'Cross-site request refused.', 'forbidden');
  const n = Number(part);
  if (!UUID.test(id) || !Number.isInteger(n) || n < 1 || n > 10000)
    return jsonError(404, 'Not found', 'not_found');
  const denied = await requireSession();
  if (denied) return denied;
  const declared = Number(request.headers.get('content-length') ?? '0');
  if (declared > MAX_PART) return jsonError(413, 'Each part must be at most 4 MB.', 'payload_too_large');
  const bytes = await request.arrayBuffer();
  if (bytes.byteLength > MAX_PART)
    return jsonError(413, 'Each part must be at most 4 MB.', 'payload_too_large');
  const upstream = await apiFetch(`/uploads/${id}/parts/${n}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/octet-stream' },
    body: bytes,
  });
  if (!upstream.ok) return errorFromUpstream(upstream);
  return NextResponse.json(await upstream.json());
}
