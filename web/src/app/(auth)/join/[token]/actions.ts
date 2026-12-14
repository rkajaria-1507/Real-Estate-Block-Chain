'use server';

import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { fromError } from '@/lib/actions';
import { api, unwrap } from '@/lib/api/server';
import { authMessage } from '@/lib/auth/messages';
import { siteOrigin } from '@/lib/auth/origin';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { createAccountSchema, fieldErrors, formToObject, joinSchema } from '@/lib/validation/schemas';

export async function createAccount(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const token = values.token ?? '';
  const keep = { email: values.email ?? '' };
  const parsed = createAccountSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values: keep, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { data, error } = await supabase.auth.signUp({
    email: parsed.data.email,
    password: parsed.data.password,
    options: {
      emailRedirectTo: `${await siteOrigin()}/auth/confirm?next=${encodeURIComponent(`/join/${token}`)}`,
    },
  });
  if (error)
    return {
      ok: false,
      values: keep,
      message: authMessage(error.code, 'We could not create the account. Try again.'),
    };
  if (data.session) redirect(`/join/${token}`);
  return {
    ok: true,
    values: keep,
    message: `Almost there. We have emailed ${parsed.data.email} a link to confirm the address. Open it on this device to finish joining.`,
  };
}

export async function acceptInvitation(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = joinSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  try {
    const client = await api();
    unwrap(await client.POST('/invitations/accept', { body: parsed.data }));
  } catch (e) {
    return fromError(e, values);
  }
  redirect('/desk?welcome=1');
}
