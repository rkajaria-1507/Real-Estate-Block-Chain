'use server';

import { publicApi, unwrap } from '@/lib/api/server';
import { ApiError, problemAction, problemMessage } from '@/lib/api/problem';
import type { DocumentCheckResult } from '@/lib/api/types';
import { parseSha256 } from '@/lib/format/hash';

export type CheckOutcome = { ok: true; result: DocumentCheckResult } | { ok: false; message: string };

export async function checkFingerprint(input: string): Promise<CheckOutcome> {
  const sha256 = parseSha256(input);
  if (!sha256)
    return {
      ok: false,
      message: 'That is not a SHA-256 fingerprint: it should be 64 characters, 0–9 and a–f.',
    };
  try {
    const client = await publicApi();
    const result = unwrap(await client.POST('/public/check', { body: { sha256 } }));
    return { ok: true, result };
  } catch (e) {
    if (e instanceof ApiError) {
      const a = problemAction(e.problem, e.retryAfter);
      if (a.kind === 'rate-limited') {
        return {
          ok: false,
          message: a.retryAfterSeconds
            ? `Too many checks from your network. Try again in ${a.retryAfterSeconds} seconds.`
            : 'Too many checks from your network. Wait a minute and try again.',
        };
      }
      return { ok: false, message: problemMessage(e.problem) };
    }
    return { ok: false, message: 'We could not reach the ledger just now. Try again in a minute.' };
  }
}
