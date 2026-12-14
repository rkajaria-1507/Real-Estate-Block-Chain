'use server';

import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import type { Locality } from '@/lib/api/types';
import { fieldErrors, formToObject, propertySchema } from '@/lib/validation/schemas';

export async function createProperty(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = propertySchema.safeParse(values);
  if (!parsed.success)
    return { ok: false, values, fields: fieldErrors(parsed.error), message: 'Check the highlighted fields.' };
  let id: string;
  let existed = false;
  try {
    const client = await api();
    const created = unwrap(await client.POST('/properties', { body: parsed.data }));
    id = created.id;
    existed = created.existed;
  } catch (e) {
    return fromError(e, values);
  }
  redirect(`/properties/${id}${existed ? '?linked=1' : '?added=1'}`);
}

export async function findLocalities(q: string): Promise<Locality[]> {
  try {
    const client = await api();
    const page = unwrap(
      await client.GET('/localities', {
        params: { query: { q: q.trim().slice(0, 100) || undefined, limit: 50 } },
      }),
    );
    return page.items;
  } catch {
    return [];
  }
}
