import { Badge } from '@/components/ui/badge';
import { Hash } from '@/components/ui/hash';
import { Seal } from '@/components/ui/seal';
import type { DocumentDetail } from '@/lib/api/types';
import { formatDateTime } from '@/lib/format/date';
import { formatInteger } from '@/lib/format/text';
import { WitnessList } from './witnesses';

type Integrity = DocumentDetail['integrity'];

function Row({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="grid gap-1 py-2.5 sm:grid-cols-[10rem_1fr] sm:gap-4">
      <dt className="text-ink-muted text-[0.8125rem]">{label}</dt>
      <dd className="min-w-0 text-sm">{children}</dd>
    </div>
  );
}

/**
 * How to check this document without trusting us: file hash → ledger entry →
 * Merkle inclusion → signed checkpoint → witnesses.
 */
export function IntegrityPanel({ integrity, proofHref }: { integrity: Integrity; proofHref?: string }) {
  const entry = integrity.ledgerEntry;
  const inc = integrity.inclusion;
  const cp = integrity.anchoring.checkpoint ?? null;
  const anchored = integrity.anchoring.status === 'anchored' && cp;
  const realWitness = cp?.witnesses.some((w) => w.status === 'confirmed' && !w.simulated) ?? false;
  return (
    <section
      aria-labelledby="integrity-title"
      className="border-rule bg-card overflow-hidden rounded-lg border"
    >
      <header className="border-rule flex items-start gap-4 border-b p-5">
        {anchored && realWitness ? (
          <Seal size={48} label="Anchored and witnessed" />
        ) : (
          <Seal
            size={48}
            muted
            label={anchored ? 'Checkpoint confirmed by a simulated witness only' : 'Not yet anchored'}
          />
        )}
        <div className="space-y-1">
          <h2 id="integrity-title" className="font-display text-xl font-medium">
            Integrity
          </h2>
          <p className="text-ink-muted text-sm leading-relaxed">
            {anchored
              ? realWitness
                ? `This file has not changed since ${formatDateTime(cp.issuedAt)}: its fingerprint is in a ledger entry covered by a signed checkpoint that outside witnesses stamped.`
                : 'Covered by a signed checkpoint, but only a development stand-in witness has stamped it. In production an RFC 3161 timestamp and a Base anchor stamp every checkpoint.'
              : 'Recorded in the ledger. Its checkpoint has not been witnessed yet; this usually takes about ten minutes.'}
          </p>
          {anchored && !realWitness ? <Badge tone="amber">Development environment</Badge> : null}
        </div>
      </header>
      <dl className="divide-rule divide-y px-5">
        <Row label="Content SHA-256">
          <Hash value={integrity.contentSha256} label="content hash" />
        </Row>
        {entry ? (
          <>
            <Row label="Ledger entry">
              <span className="tabular font-mono">#{formatInteger(entry.seq)}</span>
              <span className="text-ink-muted ml-2">
                {entry.entityType} · {entry.event} · {formatDateTime(entry.recordedAt)}
              </span>
            </Row>
            <Row label="Entry hash">
              <Hash value={entry.entryHash} label="entry hash" />
            </Row>
            <Row label="Previous entry hash">
              <Hash value={entry.prevHash} label="previous entry hash" />
            </Row>
            <Row label="Payload hash">
              <Hash value={entry.payloadSha256} label="payload hash" />
            </Row>
          </>
        ) : (
          <Row label="Ledger entry">Not recorded yet.</Row>
        )}
        {inc ? (
          <Row label="Inclusion proof">
            <span>
              Leaf index {formatInteger(inc.leafIndex)} of {formatInteger(inc.treeSize)},{' '}
              {inc.auditPath.length} hashes on the audit path to root{' '}
            </span>
            <Hash value={inc.merkleRoot} label="Merkle root" />
          </Row>
        ) : null}
        {cp ? (
          <>
            <Row label="Checkpoint">
              <Hash value={cp.checkpointHash} label="checkpoint hash" />
              <span className="text-ink-muted mt-1 block text-[0.8125rem]">
                Entries #{formatInteger(cp.fromSeq)}–#{formatInteger(cp.toSeq)} · signed{' '}
                {formatDateTime(cp.issuedAt)} · key <span className="font-mono">{cp.keyId}</span>
              </span>
            </Row>
            <Row label="Previous checkpoint">
              <Hash value={cp.prevCheckpointHash} label="previous checkpoint hash" />
            </Row>
          </>
        ) : null}
      </dl>
      {cp ? (
        <div className="border-rule border-t p-5">
          <h3 className="mb-3 text-sm font-medium">Witnesses</h3>
          <WitnessList witnesses={cp.witnesses} />
        </div>
      ) : null}
      {proofHref && anchored ? (
        <div className="border-rule bg-card-2 flex flex-wrap items-center justify-between gap-3 border-t px-5 py-4">
          <p className="text-ink-muted max-w-md text-[0.8125rem]">
            The proof bundle lets anyone run the seven checks offline, without an account.
          </p>
          <a
            href={proofHref}
            className="text-brand text-sm font-medium underline underline-offset-4"
            download
          >
            Download proof bundle (JSON)
          </a>
        </div>
      ) : null}
    </section>
  );
}
