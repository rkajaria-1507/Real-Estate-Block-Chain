import type { Metadata } from 'next';
import Link from 'next/link';
import { WitnessList } from '@/components/proof/witnesses';
import { Hash } from '@/components/ui/hash';
import { EmptyState, PageHeader, Section } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { Seal } from '@/components/ui/seal';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDateTime, formatRelative } from '@/lib/format/date';
import { formatInteger } from '@/lib/format/text';
import { ChainCheck } from './check';

export const metadata: Metadata = { title: 'Ledger' };

export default async function LedgerPage({ searchParams }: { searchParams: Promise<{ cursor?: string }> }) {
  await requirePermission('ledger.view');
  const sp = await searchParams;
  const client = await api();
  const [head, cps, entries] = await Promise.all([
    load(client.GET('/ledger/head')),
    load(client.GET('/ledger/checkpoints', { params: { query: { limit: 5 } } })),
    load(client.GET('/ledger/entries', { params: { query: { cursor: sp.cursor, limit: 25 } } })),
  ]);
  const unwitnessed = head.lastSeq - head.anchoredTo;
  return (
    <div className="space-y-12">
      <PageHeader eyebrow="Staff" title="Ledger" description="The append-only record behind every document, decision and unlock, and the checkpoints that seal it." />
      <div className="grid gap-px overflow-hidden rounded-lg border border-rule bg-rule md:grid-cols-[1.2fr_1fr]">
        <div className="space-y-4 bg-card p-6">
          <p className="eyebrow">Head</p>
          <p className="font-display text-4xl tabular">#{formatInteger(head.lastSeq)}</p>
          <Hash value={head.lastHash} label="head hash" />
          <p className="text-sm text-ink-muted">
            Witnessed up to #{formatInteger(head.anchoredTo)}.{' '}
            {unwitnessed > 0
              ? `${formatInteger(unwitnessed)} newer ${unwitnessed === 1 ? 'entry is' : 'entries are'} waiting, oldest ${formatRelative(head.oldestUnanchoredAt)}.`
              : 'Every entry is covered by a witnessed checkpoint.'}
          </p>
        </div>
        <div className="space-y-3 bg-card p-6">
          <p className="eyebrow">Integrity check</p>
          <p className="text-sm text-ink-muted">Recomputes the hash chain in Go and SQL, re-hashes stored documents and re-checks every checkpoint signature.</p>
          <ChainCheck />
        </div>
      </div>

      <Section id="checkpoints" title="Latest checkpoints">
        {cps.items.length ? (
          <ol className="space-y-4">
            {cps.items.map((c) => {
              const real = c.witnesses.some((w) => w.status === 'confirmed' && !w.simulated);
              return (
                <li key={c.id} className="grid gap-4 rounded-lg border border-rule bg-card p-5 md:grid-cols-[auto_1fr_1.2fr]">
                  <Seal size={44} muted={!real} />
                  <div className="space-y-1.5 text-sm">
                    <p className="font-medium">
                      Entries #{formatInteger(c.fromSeq)}–#{formatInteger(c.toSeq)}
                      <span className="ml-2 font-normal text-ink-muted">({formatInteger(c.entryCount)})</span>
                    </p>
                    <p className="text-ink-muted">Signed {formatDateTime(c.issuedAt)} · key <span className="font-mono">{c.keyId}</span></p>
                    <p>
                      <span className="text-ink-muted">Checkpoint </span>
                      <Hash value={c.checkpointHash} label="checkpoint hash" />
                    </p>
                    <p>
                      <span className="text-ink-muted">Merkle root </span>
                      <Hash value={c.merkleRoot} label="Merkle root" />
                    </p>
                  </div>
                  <WitnessList witnesses={c.witnesses} />
                </li>
              );
            })}
          </ol>
        ) : (
          <EmptyState title="No checkpoints yet.">The anchor worker issues the first checkpoint within ten minutes of the first entry.</EmptyState>
        )}
      </Section>

      <Section id="entries" title="Entries" description="Newest first. Open an entry for its inclusion proof.">
        <div className="overflow-x-auto rounded-lg border border-rule bg-card">
          <table className="w-full text-sm">
            <caption className="sr-only">Ledger entries</caption>
            <thead className="bg-card-2 text-left">
              <tr className="border-b border-rule text-[0.75rem] text-ink-muted">
                <th scope="col" className="px-5 py-2.5 font-medium">Seq</th>
                <th scope="col" className="px-3 py-2.5 font-medium">Recorded</th>
                <th scope="col" className="px-3 py-2.5 font-medium">Entity</th>
                <th scope="col" className="px-3 py-2.5 font-medium">Event</th>
                <th scope="col" className="px-5 py-2.5 font-medium">Entry hash</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-rule">
              {entries.items.map((e) => (
                <tr key={e.seq} className="hover:bg-card-2">
                  <td className="px-5 py-3 font-mono tabular">
                    <Link href={`/ledger/entries/${e.seq}`} className="text-brand hover:underline">
                      #{e.seq}
                    </Link>
                  </td>
                  <td className="px-3 py-3 whitespace-nowrap text-ink-muted">{formatDateTime(e.recordedAt)}</td>
                  <td className="px-3 py-3 font-mono text-[0.8125rem]">{e.entityType}</td>
                  <td className="px-3 py-3">{e.event}</td>
                  <td className="px-5 py-3">
                    <Hash value={e.entryHash} label="entry hash" head={8} tail={6} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        <Pager basePath="/ledger" nextCursor={entries.nextCursor} hasCursor={Boolean(sp.cursor)} />
      </Section>
    </div>
  );
}
