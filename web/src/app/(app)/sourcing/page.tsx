import type { Metadata } from 'next';
import Link from 'next/link';
import { SearchStatusBadge } from '@/components/app/status';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';

export const metadata: Metadata = { title: 'Sourcing queue' };

export default async function SourcingQueue({
  searchParams,
}: {
  searchParams: Promise<{ cursor?: string }>;
}) {
  await requirePermission('search.work');
  const sp = await searchParams;
  const client = await api();
  const page = await load(
    client.GET('/sourcing/queue', { params: { query: { cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Staff"
        title="Sourcing queue"
        description="Customer requests for missing records, earliest due first. Lawful routes only."
      />
      {page.items.length === 0 ? (
        <EmptyState title="No open requests.">
          Requests appear here when a customer asks us to find a record.
        </EmptyState>
      ) : (
        <>
          <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
            {page.items.map((r) => (
              <li key={r.id}>
                <Link
                  href={`/sourcing/${r.id}`}
                  className="hover:bg-card-2 grid gap-2 px-5 py-4 md:grid-cols-[1fr_12rem_8rem_8rem] md:items-center"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">
                      {r.propertyLabel ?? r.addressText ?? 'Property not on Dalil'}
                    </span>
                    <span className="text-ink-muted block truncate text-[0.8125rem]">
                      {r.landDetails ?? r.addressText ?? ''}
                    </span>
                  </span>
                  <span className="text-ink-muted text-[0.8125rem]">{r.organisation}</span>
                  <span
                    className={`text-[0.8125rem] ${r.overdue ? 'text-seal font-medium' : 'text-ink-muted'}`}
                  >
                    {r.priority === 'express' ? 'Express · ' : ''}due {formatDate(r.dueAt)}
                  </span>
                  <span className="md:text-right">
                    <SearchStatusBadge status={r.status} />
                  </span>
                </Link>
              </li>
            ))}
          </ul>
          <Pager basePath="/sourcing" nextCursor={page.nextCursor} hasCursor={Boolean(sp.cursor)} />
        </>
      )}
    </div>
  );
}
