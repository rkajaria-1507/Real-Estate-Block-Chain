'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';

export async function unlockDocument(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  const key = String(fd.get('idempotencyKey') ?? '');
  if (!/^[0-9a-f-]{36}$/i.test(id) || key.length < 8)
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    const ent = unwrap(
      await client.POST('/documents/{id}/unlock', {
        params: { path: { id }, header: { 'Idempotency-Key': key } },
      }),
    );
    revalidatePath(`/documents/${id}`);
    return {
      ok: true,
      message: ent.alreadyHeld
        ? 'Your organisation already had this document.'
        : 'Unlocked for your organisation.',
    };
  } catch (e) {
    return fromError(e);
  }
}
