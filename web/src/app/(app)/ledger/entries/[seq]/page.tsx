import type { Metadata } from 'next';
import Link from 'next/link';
import { notFound } from 'next/navigation';
import { WitnessList } from '@/components/proof/witnesses';
import { CliBlock } from '@/components/proof/seven-steps';
import { Hash } from '@/components/ui/hash';
import { DataList, Notice, PageHeader, Section } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { isProblem } from '@/lib/api/problem';
import { formatDateTime } from '@/lib/format/date';
import { formatInteger } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Ledger entry' };

export default async function EntryPage({ params }: { params: Promise<{ seq: string }> }) {
  await requirePermission('ledger.view');
  const { seq: raw } = await params;
  const seq = Number(raw);
  if (!Number.isInteger(seq) || seq < 1) notFound();
  const client = await api();
  const entry = await load(client.GET('/ledger/entries/{seq}', { params: { path: { seq } } }));
  const proofRes = await client.GET('/ledger/entries/{seq}/proof', { params: { path: { seq } } });
  const proof = proofRes.data ?? null;
  const notAnchored = !proof && isProblem(proofRes.error) && proofRes.error.status === 404;
  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow={
          <Link href="/ledger" className="hover:underline">
            Ledger
          </Link>
        }
        title={`Entry #${formatInteger(entry.seq)}`}
        description={`${entry.entityType} · ${entry.event} · ${formatDateTime(entry.recordedAt)}`}
        actions={
          proof ? (
            <a
              href={`/api/ledger/entries/${seq}/proof`}
              download
              className="text-brand text-sm font-medium underline underline-offset-4"
            >
              Download proof bundle
            </a>
          ) : null
        }
      />
      <DataList
        items={[
          { label: 'Entity id', value: <span className="font-mono text-[0.8125rem]">{entry.entityId}</span> },
          { label: 'Payload hash', value: <Hash value={entry.payloadSha256} label="payload hash" /> },
          { label: 'Previous hash', value: <Hash value={entry.prevHash} label="previous hash" /> },
          { label: 'Entry hash', value: <Hash value={entry.entryHash} label="entry hash" /> },
        ]}
      />
      {notAnchored ? (
        <Notice tone="amber" title="Not anchored yet">
          No witnessed checkpoint covers this entry yet. The anchor worker runs every ten minutes.
        </Notice>
      ) : null}
      {proof ? (
        <>
          <Section id="inclusion" title="Inclusion proof" description={proof.inclusion.algorithm}>
            <p className="text-sm">
              Leaf {formatInteger(proof.inclusion.leafIndex)} of {formatInteger(proof.inclusion.treeSize)} →
              root <Hash value={proof.inclusion.merkleRoot} label="Merkle root" />
            </p>
            <ol className="space-y-1.5">
              {proof.inclusion.auditPath.map((h, i) => (
                <li key={i} className="flex items-center gap-3 text-sm">
                  <span className="text-ink-muted tabular w-8 font-mono text-[0.75rem]">{i + 1}</span>
                  <Hash value={h} label={`audit path hash ${i + 1}`} />
                </li>
              ))}
            </ol>
          </Section>
          <Section id="checkpoint" title="Checkpoint and witnesses">
            <DataList
              items={[
                {
                  label: 'Checkpoint hash',
                  value: <Hash value={proof.checkpoint.checkpointHash} label="checkpoint hash" />,
                },
                { label: 'Range', value: `#${proof.checkpoint.fromSeq}–#${proof.checkpoint.toSeq}` },
                {
                  label: 'Signed',
                  value: `${formatDateTime(proof.checkpoint.issuedAt)} · key ${proof.checkpoint.keyId}`,
                },
              ]}
            />
            <WitnessList witnesses={proof.checkpoint.witnesses} />
          </Section>
          <Section id="offline" title="Check it offline">
            <CliBlock />
          </Section>
        </>
      ) : null}
    </div>
  );
}
