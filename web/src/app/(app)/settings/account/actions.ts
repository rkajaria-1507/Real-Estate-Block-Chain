'use server';

import { revalidatePath } from 'next/cache';
import type { ActionState } from '@/lib/action-state';
import { authMessage } from '@/lib/auth/messages';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { fieldErrors, formToObject, newPasswordSchema } from '@/lib/validation/schemas';

export async function changePassword(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const parsed = newPasswordSchema.safeParse(formToObject(fd));
  if (!parsed.success) return { ok: false, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { error } = await supabase.auth.updateUser({ password: parsed.data.password });
  if (error)
    return {
      ok: false,
      message: authMessage(error.code, 'We could not change your password. Sign in again and retry.'),
    };
  return {
    ok: true,
    message: 'Password changed. Other devices stay signed in until you sign out everywhere.',
  };
}

export async function removeFactor(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const factorId = String(fd.get('factorId') ?? '');
  if (!factorId) return { ok: false, message: 'Reload the page and try again.' };
  const supabase = await createSupabaseServerClient();
  const { error } = await supabase.auth.mfa.unenroll({ factorId });
  if (error) {
    return {
      ok: false,
      message: authMessage(
        error.code,
        'Could not remove it. You must have signed in with this authenticator in this session to remove it.',
      ),
    };
  }
  revalidatePath('/settings/account');
  return { ok: true, message: 'Authenticator removed.' };
}
