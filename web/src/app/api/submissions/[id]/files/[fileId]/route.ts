import type { NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { UUID, errorFromUpstream, fileHeaders, jsonError, requireSession } from '@/lib/api/route';

/** A submitted file, for the uploader and for reviewers. ?inline=1 lets images render in the review screen. */
export async function GET(request: NextRequest, ctx: { params: Promise<{ id: string; fileId: string }> }) {
  const { id, fileId } = await ctx.params;
  if (!UUID.test(id) || !UUID.test(fileId)) return jsonError(404, 'Not found', 'not_found');
  const denied = await requireSession();
  if (denied) return denied;
  const upstream = await apiFetch(`/submissions/${id}/files/${fileId}/content`);
  if (!upstream.ok || !upstream.body) return errorFromUpstream(upstream);
  const headers = fileHeaders(upstream);
  const type = headers.get('content-type') ?? '';
  if (new URL(request.url).searchParams.get('inline') === '1' && /^image\/(png|jpeg)$/.test(type)) {
    headers.set('content-disposition', 'inline');
  }
  return new Response(upstream.body, { status: 200, headers });
}
