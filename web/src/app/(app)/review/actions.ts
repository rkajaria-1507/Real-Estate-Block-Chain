'use server';

import { revalidatePath } from 'next/cache';
import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import { ApiError } from '@/lib/api/problem';
import { fieldErrors, reviewDecisionSchema } from '@/lib/validation/schemas';

export async function claimNext(_prev: ActionState): Promise<ActionState> {
  let id: string;
  try {
    const client = await api();
    id = unwrap(await client.POST('/review/claim-next')).id;
  } catch (e) {
    if (e instanceof ApiError && e.problem.status === 404)
      return { ok: false, message: 'Nothing is waiting. The queue is empty.' };
    return fromError(e);
  }
  redirect(`/review/${id}`);
}

export async function claim(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(await client.POST('/review/{id}/claim', { params: { path: { id } } }));
  } catch (e) {
    return fromError(e);
  }
  revalidatePath(`/review/${id}`);
  return { ok: true, message: 'Claimed. Nobody else will pick this up while you review it.' };
}

export async function release(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(await client.POST('/review/{id}/release', { params: { path: { id } } }));
  } catch (e) {
    return fromError(e);
  }
  redirect('/review');
}

export async function decide(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const id = String(fd.get('id') ?? '');
  if (!UUID.test(id)) return { ok: false, message: 'Reload the page and try again.' };
  const outcome = String(fd.get('outcome') ?? '');
  const fileIds = fd.getAll('fileId').map(String);
  const raw =
    outcome === 'accept'
      ? {
          outcome,
          reason: String(fd.get('reason') ?? ''),
          files: fileIds.map((fileId) => ({
            fileId,
            title: String(fd.get(`title-${fileId}`) ?? ''),
            sourceRecordRef: String(fd.get(`ref-${fileId}`) ?? ''),
            recordAsOf: String(fd.get(`asof-${fileId}`) ?? ''),
          })),
        }
      : { outcome, reason: String(fd.get('reason') ?? '') };
  const parsed = reviewDecisionSchema.safeParse(raw);
  if (!parsed.success) {
    const fields = fieldErrors(parsed.error);
    // Map nested file errors (files.0.title) to the per-file input names.
    for (const issue of parsed.error.issues) {
      const [k, idx, field] = issue.path;
      if (k === 'files' && typeof idx === 'number') {
        const fid = fileIds[idx];
        const name =
          field === 'title' ? `title-${fid}` : field === 'recordAsOf' ? `asof-${fid}` : `ref-${fid}`;
        fields[name] = issue.message;
      }
    }
    return { ok: false, fields, message: 'Check the highlighted fields.' };
  }
  try {
    const client = await api();
    unwrap(await client.POST('/review/{id}/decision', { params: { path: { id } }, body: parsed.data }));
  } catch (e) {
    return fromError(e);
  }
  redirect(`/review?decided=${parsed.data.outcome}`);
}
