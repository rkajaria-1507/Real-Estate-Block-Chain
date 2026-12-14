import type { Metadata } from 'next';
import Link from 'next/link';
import { SearchStatusBadge } from '@/components/app/status';
import { DataList, Notice, PageHeader } from '@/components/ui/misc';
import { getMe } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatDateTime } from '@/lib/format/date';
import { CancelRequest } from './cancel';

export const metadata: Metadata = { title: 'Search request' };

const ROUTES: Record<string, string> = {
  rti: 'RTI application',
  certified_copy: 'Certified copy from the office',
  customer_obtained: 'Obtained by you',
  public_portal_by_customer: 'Public portal',
};

export default async function RequestPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ created?: string }>;
}) {
  const [{ id }, sp, me, client] = await Promise.all([params, searchParams, getMe(), api()]);
  const r = await load(client.GET('/search-requests/{id}', { params: { path: { id } } }));
  const back = me.isStaff ? '/sourcing' : '/requests';
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow={
          <Link href={back} className="hover:underline">
            {me.isStaff ? 'Sourcing' : 'Requests'}
          </Link>
        }
        title={r.propertyLabel ?? r.addressText ?? 'Search request'}
        description={<SearchStatusBadge status={r.status} />}
        actions={r.status === 'open' && !me.isStaff ? <CancelRequest id={id} /> : null}
      />
      {sp.created ? (
        <Notice tone="success" role="status">
          Request sent. Our records team will start on it before {formatDate(r.dueAt)}.
        </Notice>
      ) : null}
      {r.status === 'not_found' ? (
        <Notice tone="amber" title="Not found at source">
          {r.outcomeNote ?? 'The records team could not find this record at the source.'}
        </Notice>
      ) : null}
      <div className="max-w-3xl">
        <DataList
          items={[
            {
              label: 'Property',
              value: r.propertyId ? (
                <Link className="text-brand hover:underline" href={`/properties/${r.propertyId}`}>
                  {r.propertyLabel}
                </Link>
              ) : (
                'Not on Dalil yet'
              ),
            },
            { label: 'Address', value: r.addressText ?? '—' },
            {
              label: 'Land details',
              value: r.landDetails ? <span className="whitespace-pre-line">{r.landDetails}</span> : '—',
            },
            { label: 'Priority', value: r.priority === 'express' ? 'Express' : 'Standard' },
            { label: 'Route', value: r.route ? (ROUTES[r.route] ?? r.route) : 'Not chosen yet' },
            { label: 'Requested', value: formatDateTime(r.createdAt) },
            {
              label: 'Due',
              value: (
                <span className={r.overdue ? 'text-amber' : ''}>
                  {formatDate(r.dueAt)}
                  {r.overdue ? ' (overdue)' : ''}
                </span>
              ),
            },
            { label: 'Closed', value: r.closedAt ? formatDateTime(r.closedAt) : '—' },
            { label: 'Documents added', value: r.documentCount },
            ...(me.isStaff ? [{ label: 'Organisation', value: r.organisation }] : []),
          ]}
        />
      </div>
    </div>
  );
}
