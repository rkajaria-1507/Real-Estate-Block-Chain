import type { Metadata } from 'next';
import Link from 'next/link';
import { SubmissionStatusBadge } from '@/components/app/status';
import { ButtonLink, buttonClass } from '@/components/ui/button';
import { cn } from '@/components/ui/cn';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import type { SubmissionStatus } from '@/lib/api/types';
import { formatDate } from '@/lib/format/date';
import { formatCount } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Uploads' };

const FILTERS: { value?: SubmissionStatus; label: string }[] = [
  { label: 'All' },
  { value: 'draft', label: 'Drafts' },
  { value: 'submitted', label: 'Waiting' },
  { value: 'needs_info', label: 'Returned' },
  { value: 'accepted', label: 'Accepted' },
  { value: 'rejected', label: 'Not accepted' },
];

export default async function UploadsPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string; cursor?: string }>;
}) {
  await requirePermission('submission.create');
  const sp = await searchParams;
  const status = FILTERS.find((f) => f.value === sp.status)?.value;
  const client = await api();
  const page = await load(
    client.GET('/submissions', { params: { query: { status, cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Review queue"
        title="Uploads"
        description="Documents you have sent us. A reviewer checks each upload; only accepted files join the property’s register."
        actions={<ButtonLink href="/uploads/new">New upload</ButtonLink>}
      />
      <nav aria-label="Filter uploads" className="flex flex-wrap gap-2">
        {FILTERS.map((f) => {
          const active = f.value === status;
          return (
            <Link
              key={f.label}
              href={f.value ? `/uploads?status=${f.value}` : '/uploads'}
              aria-current={active ? 'page' : undefined}
              className={cn(buttonClass(active ? 'secondary' : 'ghost', 'sm'))}
            >
              {f.label}
            </Link>
          );
        })}
      </nav>
      {page.items.length === 0 ? (
        <EmptyState
          title={status ? 'Nothing here.' : 'You have not uploaded anything yet.'}
          action={<ButtonLink href="/uploads/new">Upload documents</ButtonLink>}
        >
          Upload a deed, porcha, mutation certificate or tax receipt. PDF, JPEG, PNG or TIFF, up to 25 MB
          each.
        </EmptyState>
      ) : (
        <>
          <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
            {page.items.map((s) => (
              <li key={s.id}>
                <Link
                  href={`/uploads/${s.id}`}
                  className="hover:bg-card-2 grid gap-2 px-5 py-4 md:grid-cols-[1fr_10rem_9rem] md:items-center"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{s.propertyLabel}</span>
                    <span className="text-ink-muted text-[0.8125rem]">
                      {formatCount(s.fileCount, 'file', 'files')} · started {formatDate(s.createdAt)}
                      {s.decisionReason ? ` · “${s.decisionReason}”` : ''}
                    </span>
                  </span>
                  <span className="text-ink-muted text-[0.8125rem]">
                    {s.submittedAt ? `Sent ${formatDate(s.submittedAt)}` : 'Not sent yet'}
                  </span>
                  <span className="md:text-right">
                    <SubmissionStatusBadge status={s.status} />
                  </span>
                </Link>
              </li>
            ))}
          </ul>
          <Pager
            basePath="/uploads"
            params={{ status }}
            nextCursor={page.nextCursor}
            hasCursor={Boolean(sp.cursor)}
          />
        </>
      )}
    </div>
  );
}
