import { Hash } from '@/components/ui/hash';
import { Seal } from '@/components/ui/seal';
import { WitnessList } from '@/components/proof/witnesses';
import type { DocumentCheckResult } from '@/lib/api/types';
import { formatDateTime } from '@/lib/format/date';

export function CheckResult({ result }: { result: DocumentCheckResult }) {
  if (!result.found) {
    return (
      <div className="border-rule bg-card space-y-3 rounded-lg border p-6" data-testid="check-not-found">
        <p className="eyebrow">Not found</p>
        <h2 className="font-display text-2xl">No ledger entry records this exact file.</h2>
        <p className="text-ink-muted text-sm leading-relaxed">
          Even a re-saved or re-scanned copy of the same paper has a different fingerprint, so this does not
          mean the document is false. It means these exact bytes were not recorded by Dalil. Ask whoever gave
          it to you for the copy they downloaded from Dalil.
        </p>
        <p className="text-sm">
          <span className="text-ink-muted">Fingerprint checked: </span>
          <Hash value={result.sha256} label="fingerprint" />
        </p>
      </div>
    );
  }
  const anchoring = result.anchoring;
  const cp = anchoring?.checkpoint ?? null;
  const anchored = anchoring?.status === 'anchored' && cp;
  return (
    <div className="border-rule bg-card overflow-hidden rounded-lg border" data-testid="check-found">
      <div className="border-rule flex items-start gap-5 border-b p-6">
        {anchored ? (
          <Seal size={56} label="Anchored" />
        ) : (
          <Seal size={56} muted label="Recorded, not yet anchored" />
        )}
        <div className="space-y-2">
          <p className="eyebrow">Matched a ledger entry</p>
          <h2 className="font-display text-2xl">
            This exact file was recorded on {formatDateTime(result.firstRecordedAt)}.
          </h2>
          <p className="text-ink-muted text-sm leading-relaxed">
            {anchored
              ? 'A signed checkpoint covering that entry has been stamped by the witnesses below. The file has not changed since then.'
              : 'The entry is waiting for its checkpoint to be witnessed. This usually takes about ten minutes; check again shortly.'}{' '}
            This says nothing about what the document states or who holds the property.
          </p>
        </div>
      </div>
      <dl className="grid gap-x-8 gap-y-3 p-6 text-sm sm:grid-cols-2">
        <div>
          <dt className="text-ink-muted">Fingerprint (SHA-256)</dt>
          <dd>
            <Hash value={result.sha256} label="fingerprint" />
          </dd>
        </div>
        <div>
          <dt className="text-ink-muted">Ledger entry</dt>
          <dd className="tabular font-mono">#{result.entrySeq ?? '—'}</dd>
        </div>
        {cp ? (
          <>
            <div>
              <dt className="text-ink-muted">Checkpoint</dt>
              <dd>
                <Hash value={cp.checkpointHash} label="checkpoint hash" />
              </dd>
            </div>
            <div>
              <dt className="text-ink-muted">Signed</dt>
              <dd>
                {formatDateTime(cp.issuedAt)} · key <span className="font-mono">{cp.keyId}</span>
              </dd>
            </div>
          </>
        ) : null}
      </dl>
      {cp && cp.witnesses.length ? (
        <div className="border-rule border-t p-6">
          <h3 className="mb-3 text-sm font-medium">Witnesses</h3>
          <WitnessList witnesses={cp.witnesses} />
        </div>
      ) : null}
    </div>
  );
}
