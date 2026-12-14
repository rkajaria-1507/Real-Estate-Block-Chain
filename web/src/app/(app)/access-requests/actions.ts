'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import { fieldErrors, formToObject, triageSchema } from '@/lib/validation/schemas';

export async function triage(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const id = values.id ?? '';
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  const parsed = triageSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  try {
    const client = await api();
    unwrap(
      await client.POST('/access-requests/{id}/triage', { params: { path: { id } }, body: parsed.data }),
    );
  } catch (e) {
    return fromError(e, values);
  }
  revalidatePath('/access-requests');
  return { ok: true, message: 'Saved.' };
}
