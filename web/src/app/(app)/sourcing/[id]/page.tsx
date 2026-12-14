import type { Metadata } from 'next';
import Link from 'next/link';
import { SearchStatusBadge } from '@/components/app/status';
import { DataList, PageHeader, Section } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatDateTime, todayIso } from '@/lib/format/date';
import { CloseForm, SourcedDocumentForm, StartForm } from './client';

export const metadata: Metadata = { title: 'Sourcing' };

export default async function SourcingItem({ params }: { params: Promise<{ id: string }> }) {
  await requirePermission('search.work');
  const { id } = await params;
  const client = await api();
  const r = await load(client.GET('/search-requests/{id}', { params: { path: { id } } }));
  const [props, sources] = await Promise.all([
    r.status === 'open' ? load(client.GET('/properties', { params: { query: { limit: 100 } } })) : null,
    r.status === 'sourcing'
      ? load(client.GET('/source-systems', { params: { query: { limit: 100 } } }))
      : null,
  ]);
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          <Link href="/sourcing" className="hover:underline">
            Sourcing queue
          </Link>
        }
        title={r.propertyLabel ?? r.addressText ?? 'Search request'}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <SearchStatusBadge status={r.status} /> <span>for {r.organisation}</span>
            <span className={r.overdue ? 'text-seal font-medium' : ''}>· due {formatDate(r.dueAt)}</span>
          </span>
        }
      />
      <div className="grid gap-10 lg:grid-cols-[1fr_1.1fr]">
        <DataList
          items={[
            { label: 'Address', value: r.addressText ?? '—' },
            {
              label: 'Land details',
              value: r.landDetails ? <span className="whitespace-pre-line">{r.landDetails}</span> : '—',
            },
            { label: 'Priority', value: r.priority === 'express' ? 'Express' : 'Standard' },
            { label: 'Requested', value: formatDateTime(r.createdAt) },
            { label: 'Documents attached', value: r.documentCount },
            { label: 'Outcome note', value: r.outcomeNote ?? '—' },
          ]}
        />
        <div className="space-y-10">
          {r.status === 'open' && props ? (
            <Section id="start" title="Start sourcing">
              <StartForm
                id={id}
                properties={props.items.map((p) => ({ id: p.id, label: p.label }))}
                propertyId={r.propertyId}
              />
            </Section>
          ) : null}
          {r.status === 'sourcing' && r.propertyId && sources ? (
            <>
              <Section
                id="attach"
                title="Attach an obtained record"
                description="Each file is fingerprinted, encrypted and recorded in the ledger with its source and date."
              >
                <SourcedDocumentForm
                  requestId={id}
                  propertyId={r.propertyId}
                  sources={sources.items.map((s) => ({ code: s.code, label: s.label }))}
                  today={todayIso()}
                />
              </Section>
              <Section id="close" title="Close the request">
                <CloseForm id={id} />
              </Section>
            </>
          ) : null}
        </div>
      </div>
    </div>
  );
}
