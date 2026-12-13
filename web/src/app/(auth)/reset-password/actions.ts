'use server';

import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { authMessage } from '@/lib/auth/messages';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { fieldErrors, formToObject, newPasswordSchema } from '@/lib/validation/schemas';

export async function setNewPassword(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const parsed = newPasswordSchema.safeParse(formToObject(fd));
  if (!parsed.success) return { ok: false, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { data } = await supabase.auth.getClaims();
  if (!data?.claims) return { ok: false, message: 'Your reset link has expired. Ask for a new one.' };
  const { error } = await supabase.auth.updateUser({ password: parsed.data.password });
  if (error)
    return { ok: false, message: authMessage(error.code, 'We could not change your password. Try again.') };
  redirect('/desk');
}
