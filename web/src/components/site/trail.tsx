import { Seal } from '@/components/ui/seal';

const steps = [
  {
    n: '01',
    title: 'Recorded',
    body: 'When a document enters Dalil we compute its SHA-256 fingerprint and append it to an append-only ledger, each entry chained to the one before. Changing any past entry breaks every link after it.',
    detail: 'Ledger entry · seq, time, fingerprint',
  },
  {
    n: '02',
    title: 'Checkpointed',
    body: 'Every few minutes the new entries are gathered into a Merkle tree. Its root goes into a checkpoint that we sign and chain to the previous checkpoint.',
    detail: 'Signed checkpoint · ES256, RFC 6962 root',
  },
  {
    n: '03',
    title: 'Witnessed',
    body: 'Two parties outside Dalil stamp each checkpoint: an RFC 3161 timestamp authority, and the Base public blockchain. Neither can be edited by us later.',
    detail: 'RFC 3161 token · Base transaction',
  },
];

export function Trail({ headingLevel = 3 }: { headingLevel?: 2 | 3 }) {
  const H = headingLevel === 2 ? 'h2' : 'h3';
  return (
    <ol className="grid gap-px overflow-hidden rounded-lg border border-rule bg-rule md:grid-cols-3">
      {steps.map((s, i) => (
        <li key={s.n} className="relative flex flex-col gap-3 bg-card p-6">
          <div className="flex items-center justify-between">
            <span className="font-mono text-xs text-ink-muted">{s.n}</span>
            {i === 2 ? <Seal size={34} /> : <Seal size={34} muted />}
          </div>
          <H className="font-display text-2xl font-medium">{s.title}</H>
          <p className="text-[0.9375rem] leading-relaxed text-ink-muted">{s.body}</p>
          <p className="mt-auto border-t border-dashed border-rule pt-3 font-mono text-[0.6875rem] text-ink-muted">
            {s.detail}
          </p>
        </li>
      ))}
    </ol>
  );
}
