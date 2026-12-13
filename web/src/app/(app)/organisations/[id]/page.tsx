import type { Metadata } from 'next';
import Link from 'next/link';
import { OrgPeople } from '@/components/app/org/org-people';
import { Badge } from '@/components/ui/badge';
import { DataList, PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { orgKindLabel } from '@/lib/format/text';
import { ActiveToggle } from './active';

export const metadata: Metadata = { title: 'Organisation' };

export default async function OrganisationPage({ params }: { params: Promise<{ id: string }> }) {
  await requirePermission('org.manage');
  const { id } = await params;
  const client = await api();
  const org = await load(client.GET('/organisations/{orgId}', { params: { path: { orgId: id } } }));
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          <Link href="/organisations" className="hover:underline">
            Organisations
          </Link>
        }
        title={org.legalName}
        description={
          <span className="flex items-center gap-2">
            {orgKindLabel(org.kind)} · <span className="font-mono">{org.shortCode}</span>
            {!org.isActive ? <Badge tone="danger">Inactive</Badge> : null}
          </span>
        }
        actions={org.kind !== 'platform' ? <ActiveToggle orgId={org.id} isActive={org.isActive} /> : null}
      />
      <DataList
        items={[
          { label: 'Created', value: formatDate(org.createdAt) },
          { label: 'Active members', value: org.memberCount },
        ]}
      />
      <OrgPeople orgId={org.id} isPlatformOrg={org.kind === 'platform'} canManage />
    </div>
  );
}
