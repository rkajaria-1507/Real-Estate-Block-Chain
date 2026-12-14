import type { Metadata } from 'next';
import Link from 'next/link';
import { SubmissionStatusBadge } from '@/components/app/status';
import { Hash } from '@/components/ui/hash';
import { DataList, Notice, PageHeader, Section } from '@/components/ui/misc';
import { getMe, requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatDateTime, todayIso } from '@/lib/format/date';
import { formatBytes } from '@/lib/format/text';
import { ClaimForm, DecisionForm, ReleaseForm } from './client';

export const metadata: Metadata = { title: 'Review' };

export default async function ReviewItem({ params }: { params: Promise<{ id: string }> }) {
  await requirePermission('review.work');
  const [{ id }, me, client] = await Promise.all([params, getMe(), api()]);
  const s = await load(client.GET('/submissions/{id}', { params: { path: { id } } }));
  const mine = s.status === 'in_review' && s.reviewerId === me.actor.id;
  const claimable = s.status === 'submitted';
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          <Link href="/review" className="hover:underline">
            Review queue
          </Link>
        }
        title={s.propertyLabel}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <SubmissionStatusBadge status={s.status} /> <span>from {s.organisation}</span>
            {s.overdue ? <span className="text-seal font-medium">Overdue</span> : null}
          </span>
        }
        actions={claimable ? <ClaimForm id={id} /> : mine ? <ReleaseForm id={id} /> : null}
      />
      {s.status === 'in_review' && !mine ? (
        <Notice tone="amber">Another reviewer has claimed this upload.</Notice>
      ) : null}
      <div className="grid gap-10 lg:grid-cols-[1.1fr_1fr]">
        <div className="space-y-8">
          <Section id="files" title="Files">
            <ul className="space-y-4">
              {s.files.map((f) => (
                <li key={f.id} className="border-rule bg-card overflow-hidden rounded-lg border">
                  {f.mediaType === 'image/png' || f.mediaType === 'image/jpeg' ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img
                      src={`/api/submissions/${id}/files/${f.id}?inline=1`}
                      alt={`Preview of ${f.filename}`}
                      className="bg-card-2 max-h-96 w-full object-contain"
                    />
                  ) : null}
                  <div className="flex flex-col gap-2 px-4 py-3 sm:flex-row sm:items-center sm:justify-between">
                    <div className="min-w-0">
                      <a
                        href={`/api/submissions/${id}/files/${f.id}`}
                        className="text-brand block truncate text-sm font-medium hover:underline"
                      >
                        {f.filename}
                      </a>
                      <span className="text-ink-muted text-[0.75rem]">
                        {f.mediaType} · {formatBytes(f.sizeBytes)} · uploaded {formatDateTime(f.createdAt)}
                      </span>
                    </div>
                    <Hash value={f.sha256} label="file fingerprint" head={8} tail={6} />
                  </div>
                </li>
              ))}
            </ul>
          </Section>
          <DataList
            items={[
              { label: 'Customer note', value: s.customerNote ?? '—' },
              { label: 'Sent', value: formatDateTime(s.submittedAt) },
              { label: 'Due', value: formatDate(s.dueAt) },
              {
                label: 'Property',
                value: (
                  <Link className="text-brand hover:underline" href={`/properties/${s.propertyId}`}>
                    {s.propertyLabel}
                  </Link>
                ),
              },
            ]}
          />
        </div>
        <Section id="decision" title="Decision">
          {mine ? (
            <DecisionForm
              id={id}
              files={s.files.map((f) => ({ id: f.id, filename: f.filename }))}
              today={todayIso()}
            />
          ) : claimable ? (
            <p className="text-ink-muted text-sm">Claim this upload to record a decision.</p>
          ) : (
            <p className="text-ink-muted text-sm">
              {s.decidedAt
                ? `Decided ${formatDateTime(s.decidedAt)}${s.decisionReason ? `: “${s.decisionReason}”` : '.'}`
                : 'No decision can be recorded from here.'}
            </p>
          )}
        </Section>
      </div>
    </div>
  );
}
