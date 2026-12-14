import type { Metadata } from 'next';
import Link from 'next/link';
import { SubmissionStatusBadge } from '@/components/app/status';
import { EmptyState, Notice, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatRelative } from '@/lib/format/date';
import { formatCount } from '@/lib/format/text';
import { ClaimNext } from './claim-next';

export const metadata: Metadata = { title: 'Review queue' };

const DECIDED: Record<string, string> = {
  accept: 'Accepted. The files are now documents on the property, and each is in the ledger.',
  reject: 'Rejected. The customer sees your reason.',
  needs_info: 'Returned to the customer with your question.',
};

export default async function ReviewQueue({
  searchParams,
}: {
  searchParams: Promise<{ cursor?: string; decided?: string }>;
}) {
  await requirePermission('review.work');
  const sp = await searchParams;
  const client = await api();
  const page = await load(
    client.GET('/review/queue', { params: { query: { cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Staff"
        title="Review queue"
        description="Customer uploads waiting for a decision. Overdue first, then oldest. Claiming locks an item to you."
        actions={<ClaimNext />}
      />
      {sp.decided && DECIDED[sp.decided] ? (
        <Notice tone="success" role="status">
          {DECIDED[sp.decided]}
        </Notice>
      ) : null}
      {page.items.length === 0 ? (
        <EmptyState title="The queue is empty.">
          New uploads appear here the moment a customer sends them for review.
        </EmptyState>
      ) : (
        <>
          <div className="border-rule bg-card overflow-hidden rounded-lg border">
            <table className="w-full text-sm">
              <caption className="sr-only">Review queue</caption>
              <thead className="bg-card-2 sticky top-14 z-10 text-left">
                <tr className="border-rule text-ink-muted border-b text-[0.75rem]">
                  <th scope="col" className="px-5 py-2.5 font-medium">
                    Property
                  </th>
                  <th scope="col" className="hidden px-3 py-2.5 font-medium md:table-cell">
                    Organisation
                  </th>
                  <th scope="col" className="px-3 py-2.5 font-medium">
                    Waiting
                  </th>
                  <th scope="col" className="px-5 py-2.5 text-right font-medium">
                    Status
                  </th>
                </tr>
              </thead>
              <tbody className="divide-rule divide-y">
                {page.items.map((q) => (
                  <tr key={q.id} className="hover:bg-card-2">
                    <td className="px-5 py-3.5">
                      <Link href={`/review/${q.id}`} className="hover:text-brand font-medium hover:underline">
                        {q.propertyLabel}
                      </Link>
                      <div className="text-ink-muted text-[0.8125rem]">
                        {formatCount(q.fileCount, 'file', 'files')}
                      </div>
                    </td>
                    <td className="text-ink-muted hidden px-3 py-3.5 md:table-cell">{q.organisation}</td>
                    <td className="px-3 py-3.5">
                      <span className={q.overdue ? 'text-seal font-medium' : ''}>
                        {formatRelative(q.submittedAt ?? q.createdAt)}
                      </span>
                      <div className="text-ink-muted text-[0.75rem]">due {formatDate(q.dueAt)}</div>
                    </td>
                    <td className="px-5 py-3.5 text-right">
                      <SubmissionStatusBadge status={q.status} />
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <Pager basePath="/review" nextCursor={page.nextCursor} hasCursor={Boolean(sp.cursor)} />
        </>
      )}
    </div>
  );
}
