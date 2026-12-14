import type { Metadata } from 'next';
import Link from 'next/link';
import { Seal } from '@/components/ui/seal';
import { ButtonLink } from '@/components/ui/button';
import { publicApi } from '@/lib/api/server';
import { isProblem } from '@/lib/api/problem';
import type { InvitationPreview } from '@/lib/api/types';
import { getSession } from '@/lib/auth/session';
import { formatDate } from '@/lib/format/date';
import { roleLabel } from '@/lib/format/text';
import { AcceptForm, CreateAccountForm } from './forms';

export const metadata: Metadata = { title: 'Join your organisation', robots: { index: false } };

const TOKEN = /^[A-Za-z0-9_-]{43}$/;

async function lookup(token: string): Promise<InvitationPreview | 'invalid' | 'error'> {
  if (!TOKEN.test(token)) return 'invalid';
  try {
    const client = await publicApi();
    const r = await client.GET('/public/invitations/lookup', { params: { query: { token } } });
    if (r.data) return r.data;
    return isProblem(r.error) && r.error.status === 404 ? 'invalid' : 'error';
  } catch {
    return 'error';
  }
}

export default async function JoinPage({ params }: { params: Promise<{ token: string }> }) {
  const { token } = await params;
  const invite = await lookup(token);
  if (invite === 'invalid' || invite === 'error') {
    return (
      <div className="space-y-5">
        <Seal size={40} muted />
        <h1 className="font-display text-[2rem] leading-tight font-medium">
          {invite === 'invalid' ? 'This invitation cannot be used.' : 'We could not open this invitation.'}
        </h1>
        <p className="text-ink-muted text-sm leading-relaxed">
          {invite === 'invalid'
            ? 'It may have expired (invitations last seven days), been used already, or been withdrawn. Ask the person who invited you to send a new one.'
            : 'Something went wrong on our side. Reload the page in a minute.'}
        </p>
        <ButtonLink href="/sign-in" variant="secondary">
          Go to sign in
        </ButtonLink>
      </div>
    );
  }
  const session = await getSession();
  const path = `/join/${token}`;
  return (
    <div className="space-y-8">
      <div className="space-y-3">
        <p className="eyebrow">Invitation</p>
        <h1 className="font-display text-[2rem] leading-tight font-medium">Join {invite.organisationName}</h1>
        <dl className="border-rule bg-card grid grid-cols-[7rem_1fr] gap-y-1.5 rounded-md border px-4 py-3 text-sm">
          <dt className="text-ink-muted">Role</dt>
          <dd>{roleLabel(invite.role)}</dd>
          <dt className="text-ink-muted">Sent to</dt>
          <dd className="font-mono">{invite.emailMasked}</dd>
          <dt className="text-ink-muted">Valid until</dt>
          <dd>{formatDate(invite.expiresAt)}</dd>
        </dl>
      </div>
      {session ? (
        <div className="space-y-4">
          <p className="text-ink-muted text-sm">
            You are signed in as{' '}
            <span className="text-ink font-medium">{session.user.email ?? 'this account'}</span>. The
            invitation only works for the address it was sent to.
          </p>
          <AcceptForm token={token} />
          <form action="/auth/sign-out" method="post">
            <button
              type="submit"
              className="text-ink-muted hover:text-ink text-sm underline underline-offset-4"
            >
              Not you? Sign out
            </button>
          </form>
        </div>
      ) : (
        <div className="space-y-6">
          <CreateAccountForm token={token} />
          <p className="border-rule text-ink-muted border-t pt-5 text-sm">
            Already have a Dalil account with this email?{' '}
            <Link
              href={`/sign-in?next=${encodeURIComponent(path)}`}
              className="text-brand underline underline-offset-4"
            >
              Sign in to accept
            </Link>
          </p>
        </div>
      )}
    </div>
  );
}
