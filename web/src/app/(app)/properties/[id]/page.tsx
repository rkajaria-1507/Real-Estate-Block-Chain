import type { Metadata } from 'next';
import Link from 'next/link';
import { Lock, LockOpen } from 'lucide-react';
import { Freshness } from '@/components/app/freshness';
import { SearchStatusBadge, SubmissionStatusBadge } from '@/components/app/status';
import { Badge } from '@/components/ui/badge';
import { ButtonLink } from '@/components/ui/button';
import { DataList, EmptyState, Notice, PageHeader, Section } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { Register, RegisterEntry } from '@/components/ui/register';
import { TitleBlock } from '@/components/ui/title-block';
import { can, getMe } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { titleParts } from '@/lib/format/property';
import { formatCount, propertyKindLabel, retrievalLabel } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Property' };

type Props = {
  params: Promise<{ id: string }>;
  searchParams: Promise<{ cursor?: string; added?: string; linked?: string }>;
};

export default async function PropertyPage({ params, searchParams }: Props) {
  const [{ id }, sp, me, client] = await Promise.all([params, searchParams, getMe(), api()]);
  const property = await load(client.GET('/properties/{id}', { params: { path: { id } } }));
  const canSubmit = can(me, 'submission.create');
  const canSearch = can(me, 'search.create');
  const [docs, subs, reqs] = await Promise.all([
    load(
      client.GET('/properties/{id}/documents', {
        params: { path: { id }, query: { cursor: sp.cursor, limit: 50 } },
      }),
    ),
    canSubmit ? load(client.GET('/submissions', { params: { query: { limit: 100 } } })) : null,
    canSearch ? load(client.GET('/search-requests', { params: { query: { limit: 100 } } })) : null,
  ]);
  const mySubs = (subs?.items ?? []).filter((s) => s.propertyId === id);
  const myReqs = (reqs?.items ?? []).filter((r) => r.propertyId === id);
  const documents = [...docs.items].sort((a, b) => b.recordAsOf.localeCompare(a.recordAsOf));

  return (
    <div className="space-y-12">
      <PageHeader
        eyebrow={
          <Link href="/properties" className="hover:underline">
            Properties
          </Link>
        }
        title={property.label}
        description={
          <span className="flex flex-wrap items-center gap-2">
            <span>
              {propertyKindLabel(property.kind)}
              {property.localityPath ? ` · ${property.localityPath}` : null}
            </span>
            {property.provenance === 'platform_curated' ? <Badge tone="brand">Curated by Dalil</Badge> : null}
          </span>
        }
        actions={
          <>
            {canSubmit ? (
              <ButtonLink href={`/uploads/new?property=${id}`}>Upload documents</ButtonLink>
            ) : null}
            {canSearch ? (
              <ButtonLink href={`/requests/new?property=${id}`} variant="secondary">
                Ask us to find a record
              </ButtonLink>
            ) : null}
          </>
        }
      />
      {sp.added ? (
        <Notice tone="success" role="status">
          Property added. Upload what you have, or ask us to obtain missing records.
        </Notice>
      ) : null}
      {sp.linked ? (
        <Notice tone="brand" role="status">
          This property was already on Dalil with that identifier, so we linked it to your organisation
          instead of creating a duplicate.
        </Notice>
      ) : null}

      <div className="grid gap-12 lg:grid-cols-[1fr_18rem]">
        <div className="space-y-12">
          <Section
            id="documents"
            title="Documents"
            description="Newest record date first. The date on the left is the date the source showed."
          >
            {documents.length ? (
              <>
                <Register label="Documents for this property">
                  {documents.map((d) => (
                    <RegisterEntry
                      key={d.id}
                      margin={formatDate(d.recordAsOf)}
                      marginSub={d.sourceRecordRef ?? undefined}
                      marker={d.unlocked || d.owned ? 'seal' : 'hollow'}
                    >
                      <div className="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
                        <div className="min-w-0 space-y-1">
                          <Link
                            href={`/documents/${d.id}`}
                            className="text-ink hover:text-brand font-medium hover:underline"
                          >
                            {d.title}
                          </Link>
                          <p className="text-ink-muted text-[0.8125rem]">
                            {d.sourceLabel} · {retrievalLabel(d.retrievalMethod)}
                          </p>
                          <div className="flex flex-wrap gap-1.5 pt-0.5">
                            <Freshness
                              updatesWaiting={d.updatesWaiting}
                              latestAsOf={d.latestAsOf}
                              recordAsOf={d.recordAsOf}
                            />
                            {d.withdrawnAt ? (
                              <Badge tone="danger">Withdrawn {formatDate(d.withdrawnAt)}</Badge>
                            ) : null}
                          </div>
                        </div>
                        <span className="text-ink-muted inline-flex shrink-0 items-center gap-1.5 text-[0.8125rem]">
                          {d.unlocked || d.owned ? (
                            <>
                              <LockOpen size={14} aria-hidden /> {d.owned ? 'Held by you' : 'Unlocked'}
                            </>
                          ) : (
                            <>
                              <Lock size={14} aria-hidden /> Not unlocked
                            </>
                          )}
                        </span>
                      </div>
                    </RegisterEntry>
                  ))}
                </Register>
                <Pager
                  basePath={`/properties/${id}`}
                  nextCursor={docs.nextCursor}
                  hasCursor={Boolean(sp.cursor)}
                />
              </>
            ) : (
              <EmptyState
                title="No documents for this property yet."
                action={
                  <>
                    {canSubmit ? (
                      <ButtonLink href={`/uploads/new?property=${id}`}>Upload documents</ButtonLink>
                    ) : null}
                    {canSearch ? (
                      <ButtonLink href={`/requests/new?property=${id}`} variant="secondary">
                        Ask us to find one
                      </ButtonLink>
                    ) : null}
                  </>
                }
              >
                Upload a deed, porcha or mutation certificate you hold. Our reviewers check it within a week;
                only accepted documents appear here.
              </EmptyState>
            )}
          </Section>

          {canSubmit ? (
            <Section id="uploads" title="Your uploads for this property">
              {mySubs.length ? (
                <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
                  {mySubs.map((s) => (
                    <li key={s.id}>
                      <Link
                        href={`/uploads/${s.id}`}
                        className="hover:bg-card-2 flex items-center justify-between gap-3 px-5 py-3.5"
                      >
                        <span className="text-sm">
                          {formatCount(s.fileCount, 'file', 'files')} · started {formatDate(s.createdAt)}
                        </span>
                        <SubmissionStatusBadge status={s.status} />
                      </Link>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-ink-muted text-sm">Nothing uploaded for this property yet.</p>
              )}
            </Section>
          ) : null}

          {canSearch ? (
            <Section id="requests" title="Search requests for this property">
              {myReqs.length ? (
                <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
                  {myReqs.map((r) => (
                    <li key={r.id}>
                      <Link
                        href={`/requests/${r.id}`}
                        className="hover:bg-card-2 flex items-center justify-between gap-3 px-5 py-3.5"
                      >
                        <span className="text-sm">
                          {r.priority === 'express' ? 'Express' : 'Standard'} · due {formatDate(r.dueAt)}
                        </span>
                        <SearchStatusBadge status={r.status} />
                      </Link>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-ink-muted text-sm">No search requests for this property.</p>
              )}
            </Section>
          ) : null}
        </div>

        <aside className="space-y-6">
          <div className="space-y-3">
            <p className="eyebrow">Title block</p>
            <TitleBlock parts={titleParts(property)} vertical />
          </div>
          <DataList
            narrow
            items={[
              { label: 'Address', value: property.address ?? '—' },
              { label: 'Added', value: formatDate(property.createdAt) },
              { label: 'Documents', value: property.documentCount },
            ]}
          />
          <div className="border-rule space-y-2 border-t pt-4">
            <p className="eyebrow">Identifiers over time</p>
            <ul className="space-y-1.5 text-[0.8125rem]">
              {property.identifiers.map((i) => (
                <li key={`${i.scheme}-${i.value}`} className="grid grid-cols-[minmax(0,1fr)_auto] gap-x-3">
                  <span className="text-ink-muted">{i.schemeLabel}</span>
                  <span className="text-right font-mono">{i.value}</span>
                  <span className="text-ink-muted col-span-2 font-mono text-[0.75rem]">
                    {formatDate(i.validFrom)} – {i.validTo ? formatDate(i.validTo) : 'now'}
                  </span>
                </li>
              ))}
            </ul>
          </div>
        </aside>
      </div>
    </div>
  );
}
