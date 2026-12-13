'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import { siteOrigin } from '@/lib/auth/origin';
import { fieldErrors, formToObject, invitationSchema, roles } from '@/lib/validation/schemas';

function paths(orgId: string) {
  revalidatePath('/settings/organisation');
  revalidatePath(`/organisations/${orgId}`);
}

export async function inviteMember(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const orgId = values.orgId ?? '';
  if (!UUID.test(orgId)) return { ok: false, message: 'Reload the page and try again.' };
  const parsed = invitationSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  try {
    const client = await api();
    const created = unwrap(
      await client.POST('/organisations/{orgId}/invitations', {
        params: { path: { orgId } },
        body: parsed.data,
      }),
    );
    paths(orgId);
    return {
      ok: true,
      message: `Invitation created for ${parsed.data.email}. Copy the link now: it is shown only once.`,
      data: { link: `${await siteOrigin()}${created.joinPath}`, email: parsed.data.email },
    };
  } catch (e) {
    return fromError(e, values);
  }
}

export async function revokeInvitation(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const orgId = String(fd.get('orgId') ?? '');
  const invitationId = String(fd.get('invitationId') ?? '');
  if (!UUID.test(orgId) || !UUID.test(invitationId))
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(
      await client.POST('/organisations/{orgId}/invitations/{invitationId}/revoke', {
        params: { path: { orgId, invitationId } },
      }),
    );
    paths(orgId);
    return { ok: true, message: 'Invitation withdrawn. The link no longer works.' };
  } catch (e) {
    return fromError(e);
  }
}

export async function changeRole(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const orgId = String(fd.get('orgId') ?? '');
  const actorId = String(fd.get('actorId') ?? '');
  const role = String(fd.get('role') ?? '');
  const r = roles.find((x) => x === role);
  if (!UUID.test(orgId) || !UUID.test(actorId) || !r)
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(
      await client.PATCH('/organisations/{orgId}/members/{actorId}', {
        params: { path: { orgId, actorId } },
        body: { role: r },
      }),
    );
    paths(orgId);
    return { ok: true, message: 'Role changed. It applies on their next request.' };
  } catch (e) {
    return fromError(e);
  }
}

export async function deactivateMember(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const orgId = String(fd.get('orgId') ?? '');
  const actorId = String(fd.get('actorId') ?? '');
  if (!UUID.test(orgId) || !UUID.test(actorId))
    return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    unwrap(
      await client.POST('/organisations/{orgId}/members/{actorId}/deactivate', {
        params: { path: { orgId, actorId } },
      }),
    );
    paths(orgId);
    return { ok: true, message: 'Access removed. It takes effect on their next request.' };
  } catch (e) {
    return fromError(e);
  }
}
