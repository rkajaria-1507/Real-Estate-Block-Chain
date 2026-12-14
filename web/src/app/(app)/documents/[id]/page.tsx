import type { Metadata } from 'next';
import Link from 'next/link';
import { Download } from 'lucide-react';
import { Freshness } from '@/components/app/freshness';
import { IntegrityPanel } from '@/components/proof/integrity-panel';
import { Badge } from '@/components/ui/badge';
import { buttonClass } from '@/components/ui/button';
import { DataList, Notice, PageHeader, Section } from '@/components/ui/misc';
import { can, getMe } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate, formatDateTime } from '@/lib/format/date';
import { formatBytes, formatPrice, retrievalLabel } from '@/lib/format/text';
import { UnlockButton } from './unlock';

export const metadata: Metadata = { title: 'Document' };

export default async function DocumentPage({
  params,
  searchParams,
}: {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ download?: string }>;
}) {
  const [{ id }, sp, me, client] = await Promise.all([params, searchParams, getMe(), api()]);
  const detail = await load(client.GET('/documents/{id}', { params: { path: { id } } }));
  const d = detail.document;
  const canUnlock = can(me, 'document.unlock') && !detail.canOpen;
  const [quote, log] = await Promise.all([
    canUnlock ? load(client.GET('/documents/{id}/quote', { params: { path: { id } } })) : null,
    detail.canOpen
      ? load(client.GET('/documents/{id}/access-log', { params: { path: { id }, query: { limit: 10 } } }))
      : null,
  ]);

  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          d.propertyId ? (
            <Link href={`/properties/${d.propertyId}`} className="hover:underline">
              {d.propertyLabel ?? 'Property'}
            </Link>
          ) : (
            'Document'
          )
        }
        title={d.title}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <span>
              {d.sourceLabel}, as of {formatDate(d.recordAsOf)}
            </span>
            <Freshness
              updatesWaiting={d.updatesWaiting}
              latestAsOf={d.latestAsOf}
              recordAsOf={d.recordAsOf}
            />
          </span>
        }
        actions={
          detail.canOpen ? (
            <a href={`/api/documents/${id}/download`} className={buttonClass('primary')}>
              <Download size={15} aria-hidden /> Download
            </a>
          ) : canUnlock && quote ? (
            <UnlockButton
              id={id}
              title={d.title}
              price={formatPrice(quote.priceMinor, quote.priceUnit)}
              priceNote={quote.description ?? null}
              allowed={quote.allowed}
              denyReason={quote.denyReason ?? null}
            />
          ) : null
        }
      />
      {sp.download === 'failed' ? (
        <Notice tone="danger" role="alert" title="The download did not start">
          The file could not be fetched just now. Try again in a minute; if it keeps failing, the document may
          have been withdrawn.
        </Notice>
      ) : null}
      {d.withdrawnAt ? (
        <Notice tone="danger" title={`No longer available since ${formatDate(d.withdrawnAt)}`}>
          This document was withdrawn. Its ledger history and your unlock record stay, but the file can no
          longer be opened.
        </Notice>
      ) : null}
      {d.updatesWaiting > 0 ? (
        <Notice tone="amber" title="A newer copy of this record exists">
          The source showed a newer version on {formatDate(d.latestAsOf)}. This copy is as of{' '}
          {formatDate(d.recordAsOf)}. Open the property to unlock the newer one.
        </Notice>
      ) : null}

      <div className="grid gap-10 lg:grid-cols-[1fr_1.15fr]">
        <Section id="record" title="Record">
          <DataList
            items={[
              { label: 'Source', value: d.sourceLabel },
              { label: 'Custodian', value: d.custodian },
              { label: 'How we got it', value: retrievalLabel(d.retrievalMethod) },
              {
                label: 'Source reference',
                value: d.sourceRecordRef ? <span className="font-mono">{d.sourceRecordRef}</span> : '—',
              },
              { label: 'Record as of', value: formatDate(d.recordAsOf) },
              { label: 'Obtained', value: formatDateTime(d.retrievedAt) },
              {
                label: 'File',
                value: `${d.mediaType.replace('application/', '').replace('image/', '').toUpperCase()} · ${formatBytes(d.sizeBytes)}`,
              },
              {
                label: 'Your access',
                value: d.owned ? (
                  <Badge tone="brand">Held by your organisation</Badge>
                ) : d.unlocked ? (
                  <Badge tone="success">Unlocked {formatDate(d.unlockedAt)}</Badge>
                ) : (
                  <Badge>Not unlocked</Badge>
                ),
              },
            ]}
          />
          <p className="text-ink-muted text-[0.8125rem] leading-relaxed">
            This record states what {d.sourceLabel} showed on {formatDate(d.recordAsOf)}. It is not a title
            opinion.
          </p>
        </Section>
        <IntegrityPanel
          integrity={detail.integrity}
          proofHref={detail.canOpen ? `/api/documents/${id}/proof` : undefined}
        />
      </div>

      {log ? (
        <Section
          id="access"
          title="Access log"
          description="Every view and download, as your organisation can see it."
        >
          {log.items.length ? (
            <ul className="divide-rule border-rule bg-card divide-y rounded-lg border text-sm">
              {log.items.map((a, i) => (
                <li key={i} className="grid gap-1 px-5 py-3 sm:grid-cols-[12rem_6rem_1fr]">
                  <span className="text-ink-muted tabular font-mono text-[0.8125rem]">
                    {formatDateTime(a.at)}
                  </span>
                  <span className="capitalize">{a.action}</span>
                  <span className="text-ink-muted">
                    {a.organisation} · {a.purpose}
                  </span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-ink-muted text-sm">Nobody has opened this document yet.</p>
          )}
        </Section>
      ) : null}
    </div>
  );
}
