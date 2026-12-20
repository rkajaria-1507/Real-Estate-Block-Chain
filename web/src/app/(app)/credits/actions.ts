'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';

/** Opens a payable order. Credits arrive later, from the provider's signed webhook. */
export async function startPurchase(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const orgId = String(fd.get('orgId') ?? '');
  const packCode = String(fd.get('packCode') ?? '');
  const key = String(fd.get('idempotencyKey') ?? '');
  if (!/^[0-9a-f-]{36}$/i.test(orgId) || !/^[a-z][a-z0-9_]{1,39}$/.test(packCode) || key.length < 8)
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    const p = unwrap(
      await client.POST('/organisations/{orgId}/credits/purchases', {
        params: { path: { orgId }, header: { 'Idempotency-Key': key } },
        body: { packCode },
      }),
    );
    revalidatePath('/credits');
    return {
      ok: true,
      message:
        p.status === 'paid'
          ? 'Payment received. The credits are in your balance.'
          : 'Order opened. Credits are added as soon as the payment is confirmed.',
    };
  } catch (e) {
    return fromError(e);
  }
}
