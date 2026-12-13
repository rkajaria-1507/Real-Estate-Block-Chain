'use server';

import type { ActionState } from '@/lib/action-state';
import { authMessage } from '@/lib/auth/messages';
import { siteOrigin } from '@/lib/auth/origin';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { fieldErrors, formToObject, magicLinkSchema } from '@/lib/validation/schemas';

export async function requestReset(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = magicLinkSchema.safeParse(values);
  if (!parsed.success) return { ok: false, values, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { error } = await supabase.auth.resetPasswordForEmail(parsed.data.email, {
    redirectTo: `${await siteOrigin()}/auth/confirm?next=/reset-password`,
  });
  if (error && error.status === 429)
    return { ok: false, values, message: authMessage('over_email_send_rate_limit') };
  return {
    ok: true,
    values,
    message: `If ${parsed.data.email} has a Dalil account, a reset link is on its way. It expires in an hour.`,
  };
}
