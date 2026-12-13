'use server';

import { revalidatePath } from 'next/cache';
import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';

export async function createSubmission(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const propertyId = String(fd.get('propertyId') ?? '');
  const note =
    String(fd.get('note') ?? '')
      .trim()
      .slice(0, 2000) || undefined;
  if (!UUID.test(propertyId))
    return { ok: false, fields: { propertyId: 'Choose the property these documents are about.' } };
  let id: string;
  try {
    const client = await api();
    id = unwrap(await client.POST('/submissions', { body: { propertyId, note } })).id;
  } catch (e) {
    return fromError(e);
  }
  redirect(`/uploads/${id}`);
}

/** Attaches a completed upload to a draft submission. Called by the uploader once per file. */
export async function attachFile(
  submissionId: string,
  uploadId: string,
): Promise<{ ok: boolean; message?: string }> {
  if (!UUID.test(submissionId) || !UUID.test(uploadId))
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(
      await client.POST('/submissions/{id}/files', {
        params: { path: { id: submissionId }, header: { 'Idempotency-Key': `attach-${uploadId}` } },
        body: { uploadId },
      }),
    );
    revalidatePath(`/uploads/${submissionId}`);
    return { ok: true };
  } catch (e) {
    const s = fromError(e);
    return { ok: false, message: s.message };
  }
}

export async function submitSubmission(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  const note =
    String(fd.get('note') ?? '')
      .trim()
      .slice(0, 2000) || undefined;
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(await client.POST('/submissions/{id}/submit', { params: { path: { id } }, body: { note } }));
  } catch (e) {
    return fromError(e);
  }
  revalidatePath(`/uploads/${id}`);
  return { ok: true, message: 'Sent for review. A reviewer usually picks it up within a week.' };
}

export async function withdrawSubmission(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(await client.POST('/submissions/{id}/withdraw', { params: { path: { id } } }));
  } catch (e) {
    return fromError(e);
  }
  revalidatePath(`/uploads/${id}`);
  return { ok: true, message: 'Withdrawn. The files will not be reviewed.' };
}
