import type { Metadata } from 'next';
import Link from 'next/link';
import { SubmissionStatusBadge } from '@/components/app/status';
import { Hash } from '@/components/ui/hash';
import { Notice, PageHeader, Section } from '@/components/ui/misc';
import { Register, RegisterEntry } from '@/components/ui/register';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatDateTime } from '@/lib/format/date';
import { formatBytes } from '@/lib/format/text';
import { SubmissionUploader, SubmitForm, WithdrawForm } from './client';

export const metadata: Metadata = { title: 'Upload' };

export default async function SubmissionPage({ params }: { params: Promise<{ id: string }> }) {
  await requirePermission('submission.create');
  const { id } = await params;
  const client = await api();
  const s = await load(client.GET('/submissions/{id}', { params: { path: { id } } }));
  const editable = s.status === 'draft' || s.status === 'needs_info';
  const withdrawable = ['draft', 'submitted', 'needs_info'].includes(s.status);
  const history = [
    { at: s.createdAt, text: 'Started', sub: s.customerNote ?? undefined },
    ...(s.submittedAt
      ? [
          {
            at: s.submittedAt,
            text: 'Sent for review',
            sub: s.dueAt ? `Review due by ${formatDate(s.dueAt)}` : undefined,
          },
        ]
      : []),
    ...(s.decidedAt
      ? [
          {
            at: s.decidedAt,
            text:
              s.status === 'needs_info'
                ? 'Returned with a question'
                : s.status === 'accepted'
                  ? 'Accepted'
                  : s.status === 'rejected'
                    ? 'Not accepted'
                    : 'Decided',
            sub: s.decisionReason ?? undefined,
          },
        ]
      : []),
  ].reverse();
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          <Link href="/uploads" className="hover:underline">
            Uploads
          </Link>
        }
        title={s.propertyLabel}
        description={
          <span className="flex items-center gap-2">
            <SubmissionStatusBadge status={s.status} />
            {s.overdue ? <span className="text-amber">Review is overdue</span> : null}
          </span>
        }
        actions={withdrawable ? <WithdrawForm id={id} /> : null}
      />
      {s.status === 'needs_info' && s.decisionReason ? (
        <Notice tone="amber" title="The reviewer asked:">
          “{s.decisionReason}” Add the missing files below, then send it back.
        </Notice>
      ) : null}
      {s.status === 'rejected' && s.decisionReason ? (
        <Notice tone="danger" title="Not accepted">
          {s.decisionReason}
        </Notice>
      ) : null}

      <div className="grid gap-10 lg:grid-cols-[1fr_18rem]">
        <div className="space-y-10">
          <Section
            id="files"
            title="Files"
            description={
              editable
                ? 'Each file is fingerprinted in your browser, sent in parts, then checked and encrypted on our side.'
                : undefined
            }
          >
            {s.files.length ? (
              <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
                {s.files.map((f) => (
                  <li
                    key={f.id}
                    className="flex flex-col gap-1.5 px-5 py-3.5 sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0">
                      <a
                        href={`/api/submissions/${id}/files/${f.id}`}
                        className="hover:text-brand block truncate text-sm font-medium hover:underline"
                      >
                        {f.filename}
                      </a>
                      <span className="text-ink-muted text-[0.75rem]">
                        {f.mediaType} · {formatBytes(f.sizeBytes)}
                      </span>
                    </div>
                    <div className="flex items-center gap-3">
                      <Hash value={f.sha256} label="file fingerprint" head={8} tail={6} />
                      {f.documentId ? (
                        <Link
                          href={`/documents/${f.documentId}`}
                          className="text-brand text-sm hover:underline"
                        >
                          Document
                        </Link>
                      ) : null}
                    </div>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="text-ink-muted text-sm">No files yet.</p>
            )}
            {editable ? <SubmissionUploader id={id} /> : null}
          </Section>
          {editable ? (
            <Section id="send" title={s.status === 'needs_info' ? 'Send it back' : 'Send for review'}>
              <SubmitForm id={id} disabled={s.files.length === 0} />
            </Section>
          ) : null}
        </div>
        <aside className="space-y-3">
          <p className="eyebrow">History</p>
          <Register label="Status history">
            {history.map((h, i) => (
              <RegisterEntry key={i} margin={formatDate(h.at)} marker={i === 0 ? 'seal' : 'dot'}>
                <p className="text-sm font-medium">{h.text}</p>
                <p className="text-ink-muted text-[0.75rem]">{formatDateTime(h.at)}</p>
                {h.sub ? <p className="text-ink-muted mt-1 text-[0.8125rem]">{h.sub}</p> : null}
              </RegisterEntry>
            ))}
          </Register>
        </aside>
      </div>
    </div>
  );
}
