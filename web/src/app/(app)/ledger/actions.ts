'use server';

import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import type { components } from '@/lib/api/schema';

export type VerifyOutcome =
  | { ok: true; result: components['schemas']['LedgerVerifyResult']; at: string }
  | { ok: false; message: string };

/** Re-checks every entry, stored document and checkpoint (the API's ledger check endpoint). */
export async function checkChain(): Promise<VerifyOutcome> {
  try {
    const client = await api();
    const result = unwrap(await client.GET('/ledger/verify'));
    return { ok: true, result, at: new Date().toISOString() };
  } catch (e) {
    return { ok: false, message: fromError(e).message ?? 'The check could not run.' };
  }
}
