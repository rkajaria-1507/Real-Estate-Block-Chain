import type { Metadata } from 'next';
import { OrgPeople } from '@/components/app/org/org-people';
import { DataList, PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { orgKindLabel } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Organisation settings' };

export default async function OrgSettings() {
  const me = await requirePermission('org.members.manage');
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow="Settings"
        title={me.organisation.name}
        description="Who can see your organisation’s records, and what they can do."
      />
      <DataList
        items={[
          { label: 'Kind', value: orgKindLabel(me.organisation.kind) },
          {
            label: 'Organisation id',
            value: <span className="font-mono text-[0.8125rem]">{me.organisation.id}</span>,
          },
        ]}
      />
      <OrgPeople orgId={me.organisation.id} isPlatformOrg={me.organisation.kind === 'platform'} canManage />
    </div>
  );
}
