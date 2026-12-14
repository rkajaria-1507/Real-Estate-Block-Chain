import { ExternalLink } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Hash } from '@/components/ui/hash';
import { Seal } from '@/components/ui/seal';
import type { Witness } from '@/lib/api/types';
import { describeWitness } from '@/lib/format/chain';
import { formatDateTime } from '@/lib/format/date';

export function WitnessList({ witnesses }: { witnesses: Witness[] }) {
  if (!witnesses.length) {
    return <p className="text-ink-muted text-sm">No witness has stamped this checkpoint yet.</p>;
  }
  return (
    <ul className="space-y-3">
      {witnesses.map((w, i) => {
        const v = describeWitness(w);
        return (
          <li key={`${w.method}-${i}`} className="border-rule bg-card-2 flex gap-4 rounded-md border p-4">
            <Seal size={32} muted={!v.confirmed || v.simulated} />
            <div className="min-w-0 flex-1 space-y-1.5">
              <div className="flex flex-wrap items-center gap-2">
                <p className="text-sm font-medium">{v.title}</p>
                {v.simulated ? (
                  <Badge tone="amber">Simulated · proves nothing</Badge>
                ) : v.confirmed ? (
                  <Badge tone="seal">Confirmed</Badge>
                ) : (
                  <Badge>{w.status}</Badge>
                )}
              </div>
              {v.at ? <p className="text-ink-muted text-[0.8125rem]">{formatDateTime(v.at)}</p> : null}
              {v.lines.length ? (
                <dl className="space-y-1 text-[0.8125rem]">
                  {v.lines.map((l) => (
                    <div key={l.label} className="flex flex-wrap items-center gap-x-2">
                      <dt className="text-ink-muted">{l.label}</dt>
                      <dd className="min-w-0">
                        {l.mono ? (
                          <Hash value={l.value} label={l.label.toLowerCase()} head={10} tail={6} />
                        ) : (
                          l.value
                        )}
                        {l.href ? (
                          <a
                            href={l.href}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="text-brand ml-1 inline-flex items-center gap-1 underline underline-offset-2"
                          >
                            View on explorer <ExternalLink size={12} aria-hidden />
                            <span className="sr-only">(opens in a new tab)</span>
                          </a>
                        ) : null}
                      </dd>
                    </div>
                  ))}
                </dl>
              ) : null}
            </div>
          </li>
        );
      })}
    </ul>
  );
}
