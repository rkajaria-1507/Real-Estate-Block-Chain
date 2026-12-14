import 'server-only';
import { NextResponse } from 'next/server';
import { isProblem, problemMessage, syntheticProblem } from './problem';
import { getSession } from '@/lib/auth/session';

export const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** JSON error for route handlers: a safe message plus the problem code. */
export async function errorFromUpstream(res: Response): Promise<NextResponse> {
  let problem = syntheticProblem(res.status);
  try {
    const body: unknown = await res.json();
    if (isProblem(body)) problem = body;
  } catch {
    // not JSON
  }
  return NextResponse.json(
    { message: problemMessage(problem), code: problem.code },
    { status: res.status, headers: { 'Cache-Control': 'no-store' } },
  );
}

export function jsonError(status: number, message: string, code = 'bad_request'): NextResponse {
  return NextResponse.json({ message, code }, { status, headers: { 'Cache-Control': 'no-store' } });
}

export async function requireSession(): Promise<NextResponse | null> {
  return (await getSession())
    ? null
    : jsonError(401, 'Your session has ended. Sign in again.', 'unauthenticated');
}

/** Copies the headers that matter for a file download. */
export function fileHeaders(upstream: Response): Headers {
  const h = new Headers({ 'Cache-Control': 'private, no-store', 'X-Content-Type-Options': 'nosniff' });
  for (const k of ['content-type', 'content-length', 'content-disposition', 'x-content-sha256']) {
    const v = upstream.headers.get(k);
    if (v) h.set(k, v);
  }
  if (!h.has('content-disposition')) h.set('content-disposition', 'attachment');
  return h;
}
