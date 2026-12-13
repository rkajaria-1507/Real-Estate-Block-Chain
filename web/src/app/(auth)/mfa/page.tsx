import type { Metadata } from 'next';
import { redirect } from 'next/navigation';
import { getSession } from '@/lib/auth/session';
import { safeNext } from '@/lib/auth/redirect';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { ChallengeForm, EnrolForm } from './forms';

export const metadata: Metadata = { title: 'Two-factor sign-in' };

export default async function MfaPage({ searchParams }: { searchParams: Promise<{ next?: string }> }) {
  const session = await getSession();
  if (!session) redirect('/sign-in?next=/mfa');
  const next = safeNext((await searchParams).next);
  const supabase = await createSupabaseServerClient();
  const { data: aal } = await supabase.auth.mfa.getAuthenticatorAssuranceLevel();
  if (aal?.currentLevel === 'aal2') redirect(next);
  const needsChallenge = aal?.nextLevel === 'aal2';
  return (
    <div className="space-y-8">
      <div className="space-y-2">
        <p className="eyebrow">Two-factor sign-in</p>
        <h1 className="font-display text-[2rem] leading-tight font-medium">
          {needsChallenge ? 'Enter your code' : 'Set up an authenticator'}
        </h1>
        <p className="text-ink-muted text-sm leading-relaxed">
          {needsChallenge
            ? 'Open your authenticator app and enter the current code for Dalil.'
            : 'Admins and Dalil staff sign in with a second factor, so a stolen password alone cannot open your organisation’s records.'}
        </p>
      </div>
      {needsChallenge ? <ChallengeForm next={next} /> : <EnrolForm next={next} />}
      <form action="/auth/sign-out" method="post" className="border-rule border-t pt-5">
        <button type="submit" className="text-ink-muted hover:text-ink text-sm underline underline-offset-4">
          Sign out instead
        </button>
      </form>
    </div>
  );
}
