import type { Metadata } from 'next';
import Link from 'next/link';
import { Badge, type Tone } from '@/components/ui/badge';
import { buttonClass } from '@/components/ui/button';
import { cn } from '@/components/ui/cn';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import type { components } from '@/lib/api/schema';
import { formatDateTime } from '@/lib/format/date';
import { orgKindLabel } from '@/lib/format/text';
import { TriageForm } from './triage';

export const metadata: Metadata = { title: 'Access requests' };

type Status = components['schemas']['AccessRequestStatus'];
const STATUSES: Status[] = ['new', 'contacted', 'invited', 'declined', 'spam'];
const TONE: Record<Status, Tone> = {
  new: 'amber',
  contacted: 'brand',
  invited: 'success',
  declined: 'neutral',
  spam: 'neutral',
};

export default async function AccessRequestsPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string; cursor?: string }>;
}) {
  await requirePermission('access_requests.manage');
  const sp = await searchParams;
  const status = STATUSES.find((s) => s === sp.status);
  const client = await api();
  const page = await load(
    client.GET('/access-requests', { params: { query: { status, cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Staff"
        title="Access requests"
        description="People who asked for access on the public site. Reply within two working days."
      />
      <nav aria-label="Filter by status" className="flex flex-wrap gap-2">
        <Link
          href="/access-requests"
          aria-current={!status ? 'page' : undefined}
          className={cn(buttonClass(!status ? 'secondary' : 'ghost', 'sm'))}
        >
          All
        </Link>
        {STATUSES.map((s) => (
          <Link
            key={s}
            href={`/access-requests?status=${s}`}
            aria-current={status === s ? 'page' : undefined}
            className={cn(buttonClass(status === s ? 'secondary' : 'ghost', 'sm'), 'capitalize')}
          >
            {s}
          </Link>
        ))}
      </nav>
      {page.items.length === 0 ? (
        <EmptyState title="No requests here.">Requests from the “Request access” page land here.</EmptyState>
      ) : (
        <>
          <ul className="space-y-3">
            {page.items.map((r) => (
              <li key={r.id} className="border-rule bg-card space-y-3 rounded-lg border p-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div>
                    <p className="font-medium">
                      {r.name} <span className="text-ink-muted font-normal">· {r.organisation}</span>
                    </p>
                    <p className="text-ink-muted text-[0.8125rem]">
                      <a href={`mailto:${r.email}`} className="text-brand hover:underline">
                        {r.email}
                      </a>{' '}
                      · {orgKindLabel(r.segment)} · {formatDateTime(r.createdAt)}
                    </p>
                  </div>
                  <Badge tone={TONE[r.status]}>{r.status}</Badge>
                </div>
                {r.message ? <p className="max-w-3xl text-sm whitespace-pre-line">{r.message}</p> : null}
                {r.note ? (
                  <p className="text-ink-muted text-[0.8125rem]">
                    Note: {r.note}
                    {r.triagedBy ? ` (${r.triagedBy}, ${formatDateTime(r.triagedAt)})` : ''}
                  </p>
                ) : null}
                <TriageForm id={r.id} status={r.status} />
              </li>
            ))}
          </ul>
          <Pager
            basePath="/access-requests"
            params={{ status }}
            nextCursor={page.nextCursor}
            hasCursor={Boolean(sp.cursor)}
          />
        </>
      )}
    </div>
  );
}
