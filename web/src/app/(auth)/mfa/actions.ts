'use server';

import { redirect } from 'next/navigation';
import type { ActionState } from '@/lib/action-state';
import { authMessage } from '@/lib/auth/messages';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { fieldErrors, formToObject, mfaCodeSchema } from '@/lib/validation/schemas';

export type Enrolment =
  { ok: true; factorId: string; qr: string; secret: string } | { ok: false; message: string };

/** Starts TOTP enrolment, clearing any half-finished factor first. */
export async function startEnrolment(): Promise<Enrolment> {
  const supabase = await createSupabaseServerClient();
  const { data: factors } = await supabase.auth.mfa.listFactors();
  for (const f of factors?.all ?? []) {
    if (f.factor_type === 'totp' && f.status === 'unverified')
      await supabase.auth.mfa.unenroll({ factorId: f.id });
  }
  const { data, error } = await supabase.auth.mfa.enroll({
    factorType: 'totp',
    friendlyName: `Authenticator ${Date.now()}`,
  });
  if (error || !data)
    return {
      ok: false,
      message: authMessage(error?.code, 'We could not start two-factor setup. Try again.'),
    };
  return { ok: true, factorId: data.id, qr: data.totp.qr_code, secret: data.totp.secret };
}

async function checkCode(factorId: string, code: string): Promise<string | null> {
  const supabase = await createSupabaseServerClient();
  const { error } = await supabase.auth.mfa.challengeAndVerify({ factorId, code });
  return error ? authMessage(error.code, 'That code did not work. Try the newest code from your app.') : null;
}

export async function confirmEnrolment(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = mfaCodeSchema.safeParse(values);
  if (!parsed.success) return { ok: false, fields: fieldErrors(parsed.error) };
  const factorId = values.factorId;
  if (!factorId) return { ok: false, message: 'Start the setup again.' };
  const err = await checkCode(factorId, parsed.data.code);
  if (err) return { ok: false, fields: { code: err } };
  redirect(
    values.next && values.next.startsWith('/') && !values.next.startsWith('//') ? values.next : '/desk',
  );
}

export async function answerChallenge(_prev: ActionState, fd: FormData): Promise<ActionState> {
  const values = formToObject(fd);
  const parsed = mfaCodeSchema.safeParse(values);
  if (!parsed.success) return { ok: false, fields: fieldErrors(parsed.error) };
  const supabase = await createSupabaseServerClient();
  const { data } = await supabase.auth.mfa.listFactors();
  const factor = data?.totp.find((f) => f.status === 'verified');
  if (!factor) return { ok: false, message: 'No authenticator is set up for this account.' };
  const err = await checkCode(factor.id, parsed.data.code);
  if (err) return { ok: false, fields: { code: err } };
  redirect(
    values.next && values.next.startsWith('/') && !values.next.startsWith('//') ? values.next : '/desk',
  );
}
