import { NextResponse, type NextRequest } from 'next/server';
import { apiFetch } from '@/lib/api/server';
import { errorFromUpstream, jsonError, requireSession } from '@/lib/api/route';
import { isSameOrigin } from '@/lib/auth/same-origin';

/** Starts a chunked upload (ADR 0009). The browser's SHA-256 is a hint; the API recomputes it. */
export async function POST(request: NextRequest) {
  if (!isSameOrigin(request)) return jsonError(403, 'Cross-site request refused.', 'forbidden');
  const denied = await requireSession();
  if (denied) return denied;
  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return jsonError(400, 'The upload request was not valid JSON.');
  }
  const b = body as Record<string, unknown>;
  const payload = {
    filename: typeof b.filename === 'string' ? b.filename.slice(0, 255) : '',
    size: typeof b.size === 'number' ? b.size : 0,
    sha256: typeof b.sha256 === 'string' && /^[0-9a-f]{64}$/.test(b.sha256) ? b.sha256 : undefined,
    contentType: typeof b.contentType === 'string' ? b.contentType.slice(0, 100) : undefined,
  };
  const upstream = await apiFetch('/uploads', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  });
  if (!upstream.ok) return errorFromUpstream(upstream);
  return NextResponse.json(await upstream.json(), { status: 201 });
}
