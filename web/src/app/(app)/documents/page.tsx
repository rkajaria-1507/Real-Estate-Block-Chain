import type { Metadata } from 'next';
import Link from 'next/link';
import { Freshness } from '@/components/app/freshness';
import { Badge } from '@/components/ui/badge';
import { ButtonLink, buttonClass } from '@/components/ui/button';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { cn } from '@/components/ui/cn';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';

export const metadata: Metadata = { title: 'Documents' };

export default async function DocumentsPage({ searchParams }: { searchParams: Promise<{ updates?: string; cursor?: string }> }) {
  const sp = await searchParams;
  const updates = sp.updates === '1';
  const client = await api();
  const page = await load(
    client.GET('/documents', { params: { query: { updatesWaiting: updates ? true : undefined, cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Document bank"
        title="Documents"
        description="Every document your organisation holds or can unlock, newest first. Each one is as of the date its source showed it."
      />
      <nav aria-label="Filter documents" className="flex gap-2">
        <Link href="/documents" aria-current={!updates ? 'page' : undefined} className={cn(buttonClass(!updates ? 'secondary' : 'ghost', 'sm'))}>
          All
        </Link>
        <Link href="/documents?updates=1" aria-current={updates ? 'page' : undefined} className={cn(buttonClass(updates ? 'secondary' : 'ghost', 'sm'))}>
          Updates waiting
        </Link>
      </nav>
      {page.items.length === 0 ? (
        updates ? (
          <EmptyState title="Every document you hold is the newest copy we have.">
            When a source shows a newer version of a record you hold, it appears here.
          </EmptyState>
        ) : (
          <EmptyState title="No documents yet." action={<ButtonLink href="/properties">Open your properties</ButtonLink>}>
            Documents arrive when a reviewer accepts your upload, or when our records team fulfils a search request.
          </EmptyState>
        )
      ) : (
        <>
          <div className="hidden overflow-hidden rounded-lg border border-rule bg-card md:block">
            <table className="w-full text-sm">
              <caption className="sr-only">Documents</caption>
              <thead className="sticky top-14 z-10 bg-card-2 text-left">
                <tr className="border-b border-rule text-[0.75rem] text-ink-muted">
                  <th scope="col" className="px-5 py-2.5 font-medium">Document</th>
                  <th scope="col" className="px-3 py-2.5 font-medium">Property</th>
                  <th scope="col" className="px-3 py-2.5 font-medium whitespace-nowrap">As of</th>
                  <th scope="col" className="px-5 py-2.5 font-medium">Access</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-rule">
                {page.items.map((d) => (
                  <tr key={d.id} className="hover:bg-card-2">
                    <td className="px-5 py-3.5 align-top">
                      <Link href={`/documents/${d.id}`} className="font-medium hover:text-brand hover:underline">
                        {d.title}
                      </Link>
                      <div className="mt-1 flex flex-wrap items-center gap-1.5 text-[0.8125rem] text-ink-muted">
                        <span>{d.sourceLabel}</span>
                        <Freshness updatesWaiting={d.updatesWaiting} latestAsOf={d.latestAsOf} recordAsOf={d.recordAsOf} />
                      </div>
                    </td>
                    <td className="px-3 py-3.5 align-top text-ink-muted">
                      {d.propertyId ? (
                        <Link href={`/properties/${d.propertyId}`} className="hover:text-ink hover:underline">
                          {d.propertyLabel}
                        </Link>
                      ) : (
                        '—'
                      )}
                    </td>
                    <td className="px-3 py-3.5 align-top font-mono text-[0.8125rem] whitespace-nowrap tabular">{formatDate(d.recordAsOf)}</td>
                    <td className="px-5 py-3.5 align-top">
                      {d.owned ? <Badge tone="brand">Held</Badge> : d.unlocked ? <Badge tone="success">Unlocked</Badge> : <Badge>Locked</Badge>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <ul className="space-y-3 md:hidden">
            {page.items.map((d) => (
              <li key={d.id} className="rounded-lg border border-rule bg-card p-4">
                <Link href={`/documents/${d.id}`} className="block space-y-1.5">
                  <span className="block font-medium">{d.title}</span>
                  <span className="block text-[0.8125rem] text-ink-muted">
                    {d.sourceLabel} · as of {formatDate(d.recordAsOf)}
                  </span>
                  <Freshness updatesWaiting={d.updatesWaiting} latestAsOf={d.latestAsOf} recordAsOf={d.recordAsOf} />
                </Link>
              </li>
            ))}
          </ul>
          <Pager basePath="/documents" params={{ updates: updates ? '1' : undefined }} nextCursor={page.nextCursor} hasCursor={Boolean(sp.cursor)} />
        </>
      )}
    </div>
  );
}
