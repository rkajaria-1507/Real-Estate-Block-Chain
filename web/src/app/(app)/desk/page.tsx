import type { Metadata } from 'next';
import Link from 'next/link';
import { ArrowRight } from 'lucide-react';
import { ButtonLink } from '@/components/ui/button';
import { EmptyState, Notice, PageHeader, Section } from '@/components/ui/misc';
import { Register, RegisterEntry } from '@/components/ui/register';
import { TitleBlock } from '@/components/ui/title-block';
import { getMe } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import type { DashboardSummary, Me } from '@/lib/api/types';
import { formatDate, formatRelative } from '@/lib/format/date';
import { titleParts } from '@/lib/format/property';
import { formatCount, formatInteger } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Desk' };

function today(): string {
  return new Intl.DateTimeFormat('en-IN', {
    timeZone: 'Asia/Kolkata',
    weekday: 'long',
    day: 'numeric',
    month: 'long',
    year: 'numeric',
  }).format(new Date());
}

export default async function DeskPage({ searchParams }: { searchParams: Promise<{ welcome?: string }> }) {
  const [me, client, sp] = await Promise.all([getMe(), api(), searchParams]);
  const summary = await load(client.GET('/dashboard/summary'));
  return (
    <div className="space-y-12">
      <PageHeader
        eyebrow={today()}
        title="Desk"
        description="What needs you first, then your recent properties."
      />
      {sp.welcome ? (
        <Notice tone="brand" role="status" title={`You have joined ${me.organisation.name}.`}>
          Start by adding a property you are working on, or open one your colleagues have added.
        </Notice>
      ) : null}
      {summary.scope === 'staff' && summary.staff ? (
        <StaffDesk summary={summary} />
      ) : (
        <CustomerDesk me={me} summary={summary} />
      )}
    </div>
  );
}

type WorkItem = {
  key: string;
  date: string;
  title: string;
  detail: string;
  href: string;
  tone: 'amber' | 'brand' | 'neutral';
};

async function CustomerDesk({ me, summary }: { me: Me; summary: DashboardSummary }) {
  const client = await api();
  const canSubmit = me.permissions.includes('submission.create');
  const canSearch = me.permissions.includes('search.create');
  const [stale, returned, drafts, fulfilled, props] = await Promise.all([
    load(client.GET('/documents', { params: { query: { updatesWaiting: true, limit: 5 } } })),
    canSubmit
      ? load(client.GET('/submissions', { params: { query: { status: 'needs_info', limit: 5 } } }))
      : null,
    canSubmit ? load(client.GET('/submissions', { params: { query: { status: 'draft', limit: 5 } } })) : null,
    canSearch
      ? load(client.GET('/search-requests', { params: { query: { status: 'fulfilled', limit: 5 } } }))
      : null,
    load(client.GET('/properties', { params: { query: { limit: 6 } } })),
  ]);
  const work: WorkItem[] = [
    ...(returned?.items ?? []).map((s) => ({
      key: `r-${s.id}`,
      date: s.decidedAt ?? s.createdAt,
      title: `Reviewer needs more for ${s.propertyLabel}`,
      detail: s.decisionReason ?? 'Open the submission to see what was asked.',
      href: `/uploads/${s.id}`,
      tone: 'amber' as const,
    })),
    ...stale.items.map((d) => ({
      key: `d-${d.id}`,
      date: d.latestAsOf,
      title: `Newer copy of “${d.title}”`,
      detail: `${d.updatesWaiting === 1 ? '1 update' : `${d.updatesWaiting} updates`} waiting since ${formatDate(d.recordAsOf)}${d.propertyLabel ? ` · ${d.propertyLabel}` : ''}`,
      href: `/documents/${d.id}`,
      tone: 'amber' as const,
    })),
    ...(fulfilled?.items ?? []).map((r) => ({
      key: `f-${r.id}`,
      date: r.closedAt ?? r.createdAt,
      title: `Search request fulfilled${r.propertyLabel ? ` for ${r.propertyLabel}` : ''}`,
      detail: `${formatCount(r.documentCount, 'document', 'documents')} added to the register.`,
      href: `/requests/${r.id}`,
      tone: 'brand' as const,
    })),
    ...(drafts?.items ?? []).map((s) => ({
      key: `s-${s.id}`,
      date: s.createdAt,
      title: `Draft upload for ${s.propertyLabel} not yet sent`,
      detail: `${formatCount(s.fileCount, 'file', 'files')} attached. Send it for review when ready.`,
      href: `/uploads/${s.id}`,
      tone: 'neutral' as const,
    })),
  ].sort((a, b) => b.date.localeCompare(a.date));
  const c = summary.customer;

  return (
    <div className="grid gap-12 lg:grid-cols-[1fr_16rem]">
      <div className="space-y-12">
        <Section
          id="attention"
          title="Needs your attention"
          description="Returned uploads, newer copies of records you hold and finished searches."
        >
          {work.length ? (
            <Register label="Needs your attention">
              {work.map((w) => (
                <RegisterEntry
                  key={w.key}
                  margin={formatDate(w.date)}
                  marker={w.tone === 'amber' ? 'seal' : 'dot'}
                >
                  <Link href={w.href} className="group flex items-start justify-between gap-4">
                    <span className="min-w-0">
                      <span className="text-ink group-hover:text-brand block font-medium group-hover:underline">
                        {w.title}
                      </span>
                      <span className="text-ink-muted mt-0.5 block text-sm">{w.detail}</span>
                    </span>
                    <ArrowRight
                      size={16}
                      aria-hidden
                      className="text-ink-muted group-hover:text-brand mt-1 shrink-0"
                    />
                  </Link>
                </RegisterEntry>
              ))}
            </Register>
          ) : (
            <EmptyState title="Nothing is waiting on you.">
              When a reviewer returns an upload, a newer copy of a record appears, or a search request is
              finished, it shows up here.
            </EmptyState>
          )}
        </Section>

        <Section
          id="recent"
          title="Recent properties"
          actions={
            <Link href="/properties" className="text-brand text-sm font-medium hover:underline">
              All properties
            </Link>
          }
        >
          {props.items.length ? (
            <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
              {props.items.map((p) => (
                <li key={p.id}>
                  <Link
                    href={`/properties/${p.id}`}
                    className="hover:bg-card-2 flex flex-col gap-2 px-5 py-4 md:flex-row md:items-center md:justify-between"
                  >
                    <span className="min-w-0">
                      <span className="text-ink block truncate font-medium">{p.label}</span>
                      <span className="text-ink-muted text-sm">
                        {formatCount(p.documentCount, 'document', 'documents')}
                      </span>
                    </span>
                    <TitleBlock compact parts={titleParts(p).slice(0, 3)} />
                  </Link>
                </li>
              ))}
            </ul>
          ) : (
            <EmptyState
              title="No properties yet."
              action={
                me.permissions.includes('property.add') ? (
                  <ButtonLink href="/properties/new">Add a property</ButtonLink>
                ) : undefined
              }
            >
              Add a Kolkata flat by its ward and assessee number, or a plot by its mouza and dag number.
            </EmptyState>
          )}
        </Section>
      </div>

      {c ? (
        <aside aria-label="Your organisation in numbers" className="space-y-4">
          <p className="eyebrow">In the register</p>
          <dl className="divide-rule border-rule divide-y border-y">
            <Stat label="Properties" value={c.properties} href="/properties" />
            <Stat label="Documents" value={c.documents} href="/documents" />
            <Stat
              label="With updates waiting"
              value={c.documentsWithUpdatesWaiting}
              href="/documents?updates=1"
              accent={c.documentsWithUpdatesWaiting > 0}
            />
            <Stat
              label="Uploads in review"
              value={(c.submissionsByStatus.submitted ?? 0) + (c.submissionsByStatus.in_review ?? 0)}
              href="/uploads"
            />
            <Stat label="Open search requests" value={c.openSearchRequests} href="/requests" />
          </dl>
          <div className="flex flex-col gap-2 pt-2">
            {me.permissions.includes('property.add') ? (
              <ButtonLink href="/properties/new" variant="secondary">
                Add a property
              </ButtonLink>
            ) : null}
            {canSearch ? (
              <ButtonLink href="/requests/new" variant="ghost">
                Ask us to find a record
              </ButtonLink>
            ) : null}
          </div>
        </aside>
      ) : null}
    </div>
  );
}

function Stat({
  label,
  value,
  href,
  accent,
}: {
  label: string;
  value: number;
  href: string;
  accent?: boolean;
}) {
  return (
    <div className="flex items-baseline justify-between gap-3 py-2.5">
      <dt className="text-ink-muted text-sm">
        <Link href={href} className="hover:text-ink hover:underline">
          {label}
        </Link>
      </dt>
      <dd className={`tabular font-mono text-base ${accent ? 'text-amber' : 'text-ink'}`}>
        {formatInteger(value)}
      </dd>
    </div>
  );
}

async function StaffDesk({ summary }: { summary: DashboardSummary }) {
  const s = summary.staff;
  if (!s) return null;
  const client = await api();
  const me = await getMe();
  const queue = me.permissions.includes('review.work')
    ? await load(client.GET('/review/queue', { params: { query: { limit: 6 } } }))
    : null;
  const panels = [
    {
      title: 'Review queue',
      value: s.reviewQueue.depth,
      unit: 'uploads waiting',
      lines: [
        s.reviewQueue.overdue ? `${s.reviewQueue.overdue} past the review SLA` : 'None overdue',
        s.reviewQueue.oldestWaitingSince
          ? `Oldest waiting since ${formatRelative(s.reviewQueue.oldestWaitingSince)}`
          : 'Queue is empty',
      ],
      href: '/review',
      alert: s.reviewQueue.overdue > 0,
    },
    {
      title: 'Sourcing queue',
      value: s.sourcingQueue.depth,
      unit: 'requests open',
      lines: [
        s.sourcingQueue.overdue ? `${s.sourcingQueue.overdue} overdue` : 'None overdue',
        s.sourcingQueue.oldestDueAt
          ? `Next due ${formatRelative(s.sourcingQueue.oldestDueAt)}`
          : 'Nothing due',
      ],
      href: '/sourcing',
      alert: s.sourcingQueue.overdue > 0,
    },
    {
      title: 'Ledger',
      value: s.ledger.unanchoredEntries,
      unit: 'entries not yet witnessed',
      lines: [
        `Head at #${formatInteger(s.ledger.headSeq)}`,
        s.ledger.oldestUnanchoredAt
          ? `Oldest unwitnessed ${formatRelative(s.ledger.oldestUnanchoredAt)}`
          : 'Every entry is covered',
      ],
      href: '/ledger',
      alert: false,
    },
  ];
  return (
    <div className="space-y-12">
      <div className="border-rule bg-rule grid gap-px overflow-hidden rounded-lg border md:grid-cols-3">
        {panels.map((p) => (
          <Link key={p.title} href={p.href} className="group bg-card hover:bg-card-2 space-y-3 p-6">
            <p className="eyebrow">{p.title}</p>
            <p className="flex items-baseline gap-2">
              <span className={`font-display tabular text-4xl ${p.alert ? 'text-seal' : 'text-ink'}`}>
                {formatInteger(p.value)}
              </span>
              <span className="text-ink-muted text-sm">{p.unit}</span>
            </p>
            <ul className="text-ink-muted space-y-0.5 text-sm">
              {p.lines.map((l) => (
                <li key={l}>{l}</li>
              ))}
            </ul>
          </Link>
        ))}
      </div>
      {queue ? (
        <Section
          id="queue"
          title="Next in the review queue"
          description="Overdue first, then oldest."
          actions={
            <ButtonLink href="/review" size="sm">
              Open the queue
            </ButtonLink>
          }
        >
          {queue.items.length ? (
            <Register label="Review queue">
              {queue.items.map((q) => (
                <RegisterEntry
                  key={q.id}
                  margin={formatDate(q.submittedAt ?? q.createdAt)}
                  marginSub={q.overdue ? 'overdue' : undefined}
                  marker={q.overdue ? 'seal' : 'dot'}
                >
                  <Link href={`/review/${q.id}`} className="group block">
                    <span className="group-hover:text-brand block font-medium group-hover:underline">
                      {q.propertyLabel}
                    </span>
                    <span className="text-ink-muted text-sm">
                      {q.organisation} · {formatCount(q.fileCount, 'file', 'files')}
                    </span>
                  </Link>
                </RegisterEntry>
              ))}
            </Register>
          ) : (
            <EmptyState title="The review queue is empty.">
              New customer uploads appear here as soon as they are sent for review.
            </EmptyState>
          )}
        </Section>
      ) : null}
    </div>
  );
}
