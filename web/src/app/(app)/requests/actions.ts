'use server';

import { revalidatePath } from 'next/cache';
import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import { fieldErrors, formToObject, searchRequestSchema } from '@/lib/validation/schemas';

export async function createSearchRequest(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = searchRequestSchema.safeParse(values);
  if (!parsed.success)
    return { ok: false, values, fields: fieldErrors(parsed.error), message: 'Check the highlighted fields.' };
  let id: string;
  try {
    const client = await api();
    id = unwrap(await client.POST('/search-requests', { body: parsed.data })).id;
  } catch (e) {
    return fromError(e, values);
  }
  redirect(`/requests/${id}?created=1`);
}

export async function cancelSearchRequest(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(await client.POST('/search-requests/{id}/cancel', { params: { path: { id } } }));
  } catch (e) {
    return fromError(e);
  }
  revalidatePath(`/requests/${id}`);
  return { ok: true, message: 'Request cancelled.' };
}
