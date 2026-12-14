import type { Metadata } from 'next';
import Link from 'next/link';
import { Notice } from '@/components/ui/misc';
import { safeNext } from '@/lib/auth/redirect';
import { SignInForms } from './form';

export const metadata: Metadata = { title: 'Sign in' };

const notices: Record<string, string> = {
  'link-expired': 'That link has expired or was already used. Sign in, or ask for a new link.',
  'signed-out': 'You have been signed out.',
  'password-updated': 'Your password has been changed. Sign in with the new one.',
};

export default async function SignInPage({
  searchParams,
}: {
  searchParams: Promise<Record<string, string | undefined>>;
}) {
  const sp = await searchParams;
  const next = safeNext(sp.next);
  const notice = sp.notice ? notices[sp.notice] : undefined;
  return (
    <div className="space-y-8">
      <div className="space-y-2">
        <h1 className="font-display text-[2rem] leading-tight font-medium">Sign in to Dalil</h1>
        <p className="text-ink-muted text-sm">For members of organisations we have onboarded.</p>
      </div>
      {notice ? (
        <Notice tone={sp.notice === 'link-expired' ? 'amber' : 'brand'} role="status">
          {notice}
        </Notice>
      ) : null}
      <SignInForms next={next} email={sp.email} />
      <p className="border-rule text-ink-muted border-t pt-5 text-sm">
        No account? Dalil is invitation-only.{' '}
        <Link href="/request-access" className="text-brand underline underline-offset-4">
          Request access
        </Link>
        , or open the link in your invitation email.
      </p>
    </div>
  );
}
