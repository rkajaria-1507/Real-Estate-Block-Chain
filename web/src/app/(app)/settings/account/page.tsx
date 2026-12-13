import type { Metadata } from 'next';
import { NewPasswordForm } from '@/components/app/new-password-form';
import { Badge } from '@/components/ui/badge';
import { ButtonLink } from '@/components/ui/button';
import { DataList, PageHeader, Section } from '@/components/ui/misc';
import { getMe } from '@/lib/api/me';
import { getSession } from '@/lib/auth/session';
import { formatDate } from '@/lib/format/date';
import { orgKindLabel, roleLabel } from '@/lib/format/text';
import { e2eAuthEnabled } from '@/lib/server-env';
import { createSupabaseServerClient } from '@/lib/supabase/server';
import { changePassword } from './actions';
import { RemoveFactor } from './forms';

export const metadata: Metadata = { title: 'Account and security' };

type Factor = { id: string; friendly_name?: string; status: string; created_at: string };

async function factors(): Promise<Factor[]> {
  if (e2eAuthEnabled()) return [];
  const supabase = await createSupabaseServerClient();
  const { data } = await supabase.auth.mfa.listFactors();
  return (data?.totp ?? []).filter((f) => f.status === 'verified');
}

export default async function AccountPage() {
  const [me, session, totp] = await Promise.all([getMe(), getSession(), factors()]);
  return (
    <div className="space-y-12">
      <PageHeader eyebrow="Settings" title="Account and security" />
      <Section id="profile" title="Profile">
        <DataList
          className="max-w-2xl"
          items={[
            { label: 'Name', value: me.actor.displayName },
            { label: 'Email', value: session?.user.email ?? me.actor.email ?? '—' },
            {
              label: 'Organisation',
              value: `${me.organisation.name} (${orgKindLabel(me.organisation.kind)})`,
            },
            { label: 'Role', value: roleLabel(me.role) },
            {
              label: 'Sign-in strength',
              value:
                me.aal === 'aal2' ? (
                  <Badge tone="success">Two-factor</Badge>
                ) : (
                  <Badge>Password or link only</Badge>
                ),
            },
          ]}
        />
      </Section>

      <Section
        id="mfa"
        title="Two-factor sign-in"
        description={
          me.mfaRequired
            ? 'Required for your role.'
            : 'Recommended. It stops someone with only your password.'
        }
      >
        {totp.length ? (
          <ul className="divide-rule border-rule bg-card max-w-2xl divide-y rounded-lg border">
            {totp.map((f) => (
              <li key={f.id} className="flex items-center justify-between gap-3 px-5 py-3.5">
                <div>
                  <p className="text-sm font-medium">{f.friendly_name ?? 'Authenticator app'}</p>
                  <p className="text-ink-muted text-[0.8125rem]">Added {formatDate(f.created_at)}</p>
                </div>
                <RemoveFactor factorId={f.id} name={f.friendly_name ?? 'Authenticator app'} />
              </li>
            ))}
          </ul>
        ) : (
          <div className="border-rule bg-card flex max-w-2xl flex-wrap items-center justify-between gap-4 rounded-lg border px-5 py-4">
            <p className="text-ink-muted text-sm">No authenticator is set up.</p>
            <ButtonLink href="/mfa?next=/settings/account" variant="secondary" size="sm">
              Set up an authenticator
            </ButtonLink>
          </div>
        )}
      </Section>

      <Section id="password" title="Change password">
        <div className="max-w-md">
          <NewPasswordForm
            action={changePassword}
            email={session?.user.email}
            submitLabel="Change password"
          />
        </div>
      </Section>

      <Section
        id="sessions"
        title="Sessions"
        description="Signs you out on every device and browser, including this one."
      >
        <form action="/auth/sign-out" method="post">
          <input type="hidden" name="scope" value="global" />
          <button
            type="submit"
            className="border-danger/40 bg-card text-danger hover:bg-danger-tint inline-flex h-10 items-center rounded-md border px-4 text-sm font-medium"
          >
            Sign out everywhere
          </button>
        </form>
      </Section>
    </div>
  );
}
