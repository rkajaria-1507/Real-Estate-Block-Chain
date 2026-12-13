import type { Metadata } from 'next';
import { ButtonLink } from '@/components/ui/button';
import { getSession } from '@/lib/auth/session';

export const metadata: Metadata = { title: 'You need an invitation' };

export default async function NoAccess({ searchParams }: { searchParams: Promise<{ reason?: string }> }) {
  const { reason } = await searchParams;
  const session = await getSession();
  const inactive = reason === 'inactive';
  return (
    <div className="space-y-6">
      <p className="eyebrow">{inactive ? 'Access ended' : 'No organisation yet'}</p>
      <h1 className="font-display text-[2rem] leading-tight font-medium">
        {inactive ? 'Your access has been turned off.' : 'You need an invitation to use Dalil.'}
      </h1>
      <p className="text-ink-muted text-sm leading-relaxed">
        {inactive
          ? 'An admin of your organisation, or Dalil, has deactivated this account or organisation. If you think this is a mistake, contact your organisation’s admin.'
          : `You are signed in${session?.user.email ? ` as ${session.user.email}` : ''}, but this account is not a member of any organisation. Open the invitation link your organisation sent you, or ask its admin to invite this email address.`}
      </p>
      <div className="flex flex-wrap gap-2">
        {!inactive ? <ButtonLink href="/request-access">Request access</ButtonLink> : null}
        <form action="/auth/sign-out" method="post">
          <button
            type="submit"
            className="border-rule-strong bg-card hover:bg-card-2 inline-flex h-10 items-center rounded-md border px-4 text-sm font-medium"
          >
            Sign out
          </button>
        </form>
      </div>
    </div>
  );
}
