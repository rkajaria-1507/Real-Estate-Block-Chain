'use server';

import { publicApi, unwrap } from '@/lib/api/server';
import { fromError, type ActionState } from '@/lib/actions';
import { accessRequestSchema, fieldErrors, formToObject } from '@/lib/validation/schemas';

export async function requestAccess(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = accessRequestSchema.safeParse(values);
  if (!parsed.success) {
    return { ok: false, values, fields: fieldErrors(parsed.error), message: 'Check the highlighted fields.' };
  }
  try {
    const client = await publicApi();
    unwrap(await client.POST('/public/access-requests', { body: parsed.data }));
    return {
      ok: true,
      message: 'Thank you. We have your request and will write to you within two working days.',
    };
  } catch (e) {
    return fromError(e, values);
  }
}
