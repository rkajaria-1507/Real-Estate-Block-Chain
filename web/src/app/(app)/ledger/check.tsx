'use client';

import { useState, useTransition } from 'react';
import { Button } from '@/components/ui/button';
import { formatDateTime } from '@/lib/format/date';
import { formatInteger } from '@/lib/format/text';
import { checkChain, type VerifyOutcome } from './actions';

export function ChainCheck() {
  const [out, setOut] = useState<VerifyOutcome | null>(null);
  const [pending, start] = useTransition();
  return (
    <div className="space-y-3">
      <Button
        variant="secondary"
        onClick={() => start(async () => setOut(await checkChain()))}
        disabled={pending}
      >
        {pending ? 'Checking every entry…' : 'Check the whole chain'}
      </Button>
      <div aria-live="polite" role="status">
        {out && !pending ? (
          out.ok ? (
            <div
              className={`space-y-2 rounded-md border p-4 text-sm ${out.result.intact ? 'border-success/30 bg-success-tint' : 'border-danger/30 bg-danger-tint'}`}
            >
              <p className="font-medium">
                {out.result.intact
                  ? 'Intact: every check passed.'
                  : 'A check failed. Investigate before anything else.'}{' '}
                <span className="text-ink-muted font-normal">{formatDateTime(out.at)}</span>
              </p>
              <ul className="space-y-0.5 text-[0.8125rem]">
                <li>
                  Hash chain (Go): {formatInteger(out.result.go.checked)} entries
                  {out.result.go.firstBadSeq
                    ? `, first bad #${out.result.go.firstBadSeq}: ${out.result.go.reason}`
                    : ''}
                </li>
                <li>
                  Hash chain (SQL): {formatInteger(out.result.sql.checked)} entries
                  {out.result.sql.firstBadSeq ? `, first bad #${out.result.sql.firstBadSeq}` : ''}
                </li>
                <li>
                  Stored documents re-hashed: {formatInteger(out.result.snapshots.checked)}
                  {out.result.snapshots.mismatched.length
                    ? `, ${out.result.snapshots.mismatched.length} mismatched`
                    : ''}
                </li>
                <li>
                  Checkpoints: {formatInteger(out.result.checkpoints.checked)}
                  {out.result.checkpoints.firstBadFromSeq
                    ? `, first bad from #${out.result.checkpoints.firstBadFromSeq}`
                    : ''}
                </li>
              </ul>
            </div>
          ) : (
            <p className="border-danger/30 bg-danger-tint rounded-md border px-3 py-2 text-sm">
              {out.message}
            </p>
          )
        ) : null}
      </div>
    </div>
  );
}
