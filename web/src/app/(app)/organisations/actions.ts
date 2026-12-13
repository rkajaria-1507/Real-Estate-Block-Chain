'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { UUID } from '@/lib/api/route';
import { siteOrigin } from '@/lib/auth/origin';
import { fieldErrors, formToObject, organisationSchema } from '@/lib/validation/schemas';

/** Creates an organisation and, if an email is given, invites its first admin. */
export async function createOrganisation(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = organisationSchema.safeParse(values);
  if (!parsed.success)
    return { ok: false, values, fields: fieldErrors(parsed.error), message: 'Check the highlighted fields.' };
  const { adminEmail, ...org } = parsed.data;
  try {
    const client = await api();
    const created = unwrap(await client.POST('/organisations', { body: org }));
    revalidatePath('/organisations');
    if (!adminEmail) {
      return { ok: true, message: `${created.legalName} created.`, data: { orgId: created.id } };
    }
    const inv = unwrap(
      await client.POST('/organisations/{orgId}/invitations', {
        params: { path: { orgId: created.id } },
        body: { email: adminEmail, role: 'customer_admin' },
      }),
    );
    return {
      ok: true,
      message: `${created.legalName} created and ${adminEmail} invited as its admin. Copy the link now: it is shown only once.`,
      data: { orgId: created.id, link: `${await siteOrigin()}${inv.joinPath}` },
    };
  } catch (e) {
    return fromError(e, values);
  }
}

export async function setOrganisationActive(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const orgId = String(fd.get('orgId') ?? '');
  const active = fd.get('active') === '1';
  if (!UUID.test(orgId)) return { ok: false, message: 'Reload the page and try again.' };
  try {
    const client = await api();
    if (active)
      unwrap(await client.POST('/organisations/{orgId}/reactivate', { params: { path: { orgId } } }));
    else unwrap(await client.POST('/organisations/{orgId}/deactivate', { params: { path: { orgId } } }));
    revalidatePath(`/organisations/${orgId}`);
    return {
      ok: true,
      message: active
        ? 'Organisation reactivated.'
        : 'Organisation deactivated. Its members lose access on their next request.',
    };
  } catch (e) {
    return fromError(e);
  }
}
