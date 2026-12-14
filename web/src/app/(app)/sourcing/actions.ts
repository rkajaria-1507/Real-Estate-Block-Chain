'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import {
  fieldErrors,
  formToObject,
  sourcedDocumentSchema,
  sourcingCloseSchema,
  sourcingStartSchema,
} from '@/lib/validation/schemas';

export async function startSourcing(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const id = values.id ?? '';
  const parsed = sourcingStartSchema.safeParse(values);
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  try {
    const client = await api();
    unwrap(await client.POST('/sourcing/{id}/start', { params: { path: { id } }, body: parsed.data }));
  } catch (e) {
    return fromError(e, values);
  }
  revalidatePath(`/sourcing/${id}`);
  return { ok: true, message: 'Started. Attach records as you obtain them.' };
}

export async function addSourcedDocument(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const propertyId = values.propertyId ?? '';
  const parsed = sourcedDocumentSchema.safeParse(values);
  if (!UUID.test(propertyId)) return { ok: false, message: 'Start sourcing with a property first.' };
  if (!parsed.success)
    return { ok: false, values, fields: fieldErrors(parsed.error), message: 'Check the highlighted fields.' };
  try {
    const client = await api();
    unwrap(
      await client.POST('/properties/{id}/sourced-documents', {
        params: {
          path: { id: propertyId },
          header: { 'Idempotency-Key': `sourced-${parsed.data.uploadId}` },
        },
        body: parsed.data,
      }),
    );
  } catch (e) {
    return fromError(e, values);
  }
  if (parsed.data.searchRequestId) revalidatePath(`/sourcing/${parsed.data.searchRequestId}`);
  return { ok: true, message: 'Recorded. The document is in the ledger and on the property.' };
}

export async function closeSourcing(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const id = values.id ?? '';
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  const parsed = sourcingCloseSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  const { sourcingCostRupees, ...rest } = parsed.data;
  try {
    const client = await api();
    unwrap(
      await client.POST('/sourcing/{id}/close', {
        params: { path: { id } },
        body: {
          ...rest,
          sourcingCostPaise:
            sourcingCostRupees !== undefined ? Math.round(sourcingCostRupees * 100) : undefined,
        },
      }),
    );
  } catch (e) {
    return fromError(e, values);
  }
  revalidatePath(`/sourcing/${id}`);
  return { ok: true, message: 'Closed. The customer can see the outcome.' };
}
