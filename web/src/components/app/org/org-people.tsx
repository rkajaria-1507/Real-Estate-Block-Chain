import { Badge } from '@/components/ui/badge';
import { EmptyState, Section } from '@/components/ui/misc';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { roleLabel } from '@/lib/format/text';
import { InviteForm } from './invite-form';
import { DeactivateForm, RevokeForm, RoleForm } from './rows';

const CUSTOMER_ROLES = ['customer_admin', 'customer_member'];
const PLATFORM_ROLES = ['platform_admin', 'platform_reviewer', 'platform_sourcer'];

/** Members and invitations of one organisation, with admin actions. */
export async function OrgPeople({
  orgId,
  isPlatformOrg,
  canManage,
}: {
  orgId: string;
  isPlatformOrg: boolean;
  canManage: boolean;
}) {
  const client = await api();
  const [members, invites] = await Promise.all([
    load(
      client.GET('/organisations/{orgId}/members', { params: { path: { orgId }, query: { limit: 100 } } }),
    ),
    load(
      client.GET('/organisations/{orgId}/invitations', {
        params: { path: { orgId }, query: { status: 'pending', limit: 100 } },
      }),
    ),
  ]);
  const roles = isPlatformOrg ? PLATFORM_ROLES : CUSTOMER_ROLES;
  return (
    <div className="space-y-12">
      <Section
        id="members"
        title="Members"
        description="Removing someone takes effect on their next request, even if their session is still open."
      >
        <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
          {members.items.map((m) => (
            <li key={m.actorId} className="grid gap-3 px-5 py-4 md:grid-cols-[1fr_auto] md:items-center">
              <div className="min-w-0">
                <p className="flex flex-wrap items-center gap-2 font-medium">
                  {m.displayName}
                  {m.isSelf ? <Badge tone="brand">You</Badge> : null}
                  {!m.isActive ? <Badge tone="danger">No access</Badge> : null}
                </p>
                <p className="text-ink-muted truncate text-[0.8125rem]">
                  {m.email ?? 'email removed'} · {roleLabel(m.role)} · since {formatDate(m.createdAt)}
                </p>
              </div>
              {canManage && m.isActive && !m.isSelf ? (
                <div className="flex flex-wrap items-start gap-2">
                  <RoleForm orgId={orgId} actorId={m.actorId} role={m.role} roles={roles} />
                  <DeactivateForm orgId={orgId} actorId={m.actorId} name={m.displayName} />
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      </Section>
      {canManage ? (
        <Section
          id="invite"
          title="Invite someone"
          description="They create an account with this exact email address. MFA is required for admins."
        >
          <InviteForm
            orgId={orgId}
            roles={roles}
            defaultRole={roles[roles.length - 1] ?? 'customer_member'}
          />
        </Section>
      ) : null}
      <Section id="pending" title="Pending invitations">
        {invites.items.length ? (
          <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
            {invites.items.map((i) => (
              <li key={i.id} className="flex flex-wrap items-center justify-between gap-3 px-5 py-3.5">
                <div>
                  <p className="text-sm font-medium">{i.email ?? 'Address removed'}</p>
                  <p className="text-ink-muted text-[0.8125rem]">
                    {roleLabel(i.role)} · invited {formatDate(i.createdAt)}
                    {i.invitedBy ? ` by ${i.invitedBy}` : ''} · expires {formatDate(i.expiresAt)}
                  </p>
                </div>
                {canManage ? <RevokeForm orgId={orgId} invitationId={i.id} /> : null}
              </li>
            ))}
          </ul>
        ) : (
          <EmptyState title="No pending invitations." className="py-6" />
        )}
      </Section>
    </div>
  );
}
