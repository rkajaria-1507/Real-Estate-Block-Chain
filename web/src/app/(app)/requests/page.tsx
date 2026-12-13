import type { Metadata } from 'next';
import Link from 'next/link';
import { SearchStatusBadge } from '@/components/app/status';
import { ButtonLink } from '@/components/ui/button';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { formatCount } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Requests' };

export default async function RequestsPage({ searchParams }: { searchParams: Promise<{ cursor?: string }> }) {
  await requirePermission('search.create');
  const sp = await searchParams;
  const client = await api();
  const page = await load(
    client.GET('/search-requests', { params: { query: { cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Missing records"
        title="Search requests"
        description="Records you asked us to obtain. Each one ends either with documents in the register or a dated “not found at source”."
        actions={<ButtonLink href="/requests/new">New request</ButtonLink>}
      />
      {page.items.length === 0 ? (
        <EmptyState
          title="No search requests yet."
          action={<ButtonLink href="/requests/new">Ask us to find a record</ButtonLink>}
        >
          Missing a certified copy of a deed, a porcha, or a KMC mutation record? Tell us the property or the
          address and we will obtain it.
        </EmptyState>
      ) : (
        <>
          <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
            {page.items.map((r) => (
              <li key={r.id}>
                <Link
                  href={`/requests/${r.id}`}
                  className="hover:bg-card-2 grid gap-2 px-5 py-4 md:grid-cols-[1fr_9rem_9rem] md:items-center"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">
                      {r.propertyLabel ?? r.addressText ?? 'Property not on Dalil yet'}
                    </span>
                    <span className="text-ink-muted block truncate text-[0.8125rem]">
                      {r.priority === 'express' ? 'Express · ' : ''}
                      {r.landDetails ?? r.addressText ?? ''}
                      {r.documentCount ? ` · ${formatCount(r.documentCount, 'document', 'documents')}` : ''}
                    </span>
                  </span>
                  <span className={`text-[0.8125rem] ${r.overdue ? 'text-amber' : 'text-ink-muted'}`}>
                    {r.closedAt ? `Closed ${formatDate(r.closedAt)}` : `Due ${formatDate(r.dueAt)}`}
                  </span>
                  <span className="md:text-right">
                    <SearchStatusBadge status={r.status} />
                  </span>
                </Link>
              </li>
            ))}
          </ul>
          <Pager basePath="/requests" nextCursor={page.nextCursor} hasCursor={Boolean(sp.cursor)} />
        </>
      )}
    </div>
  );
}
