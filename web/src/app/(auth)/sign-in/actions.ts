'use server';

import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { authMessage } from '@/lib/auth/messages';
import { siteOrigin } from '@/lib/auth/origin';
import { safeNext } from '@/lib/auth/redirect';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { fieldErrors, formToObject, magicLinkSchema, signInSchema } from '@/lib/validation/schemas';

export async function signInWithPassword(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = signInSchema.safeParse(values);
  const keep = { email: values.email ?? '', next: values.next ?? '' };
  if (!parsed.success) return { ok: false, values: keep, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { error } = await supabase.auth.signInWithPassword(parsed.data);
  if (error)
    return {
      ok: false,
      values: keep,
      message: authMessage(error.code, 'We could not sign you in. Check your details and try again.'),
    };
  redirect(safeNext(values.next));
}

export async function sendSignInLink(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = magicLinkSchema.safeParse(values);
  const keep = { email: values.email ?? '', next: values.next ?? '' };
  if (!parsed.success) return { ok: false, values: keep, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const next = safeNext(values.next);
  const { error } = await supabase.auth.signInWithOtp({
    email: parsed.data.email,
    options: {
      shouldCreateUser: false,
      emailRedirectTo: `${await siteOrigin()}/auth/confirm?next=${encodeURIComponent(next)}`,
    },
  });
  // Same answer whether or not the account exists, so the form cannot be used to find members.
  if (error && error.code !== 'otp_disabled' && error.code !== 'user_not_found' && error.status !== 422) {
    return {
      ok: false,
      values: keep,
      message: authMessage(error.code, 'We could not send the link. Try again in a minute.'),
    };
  }
  return {
    ok: true,
    values: keep,
    message: `If ${parsed.data.email} has a Dalil account, a sign-in link is on its way. It works once and expires in an hour.`,
  };
}
