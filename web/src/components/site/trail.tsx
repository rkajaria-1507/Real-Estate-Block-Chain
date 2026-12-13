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
    <ol className="border-rule bg-rule grid gap-px overflow-hidden rounded-lg border md:grid-cols-3">
      {steps.map((s, i) => (
        <li key={s.n} className="bg-card relative flex flex-col gap-3 p-6">
          <div className="flex items-center justify-between">
            <span className="text-ink-muted font-mono text-xs">{s.n}</span>
            {i === 2 ? <Seal size={34} /> : <Seal size={34} muted />}
          </div>
          <H className="font-display text-2xl font-medium">{s.title}</H>
          <p className="text-ink-muted text-[0.9375rem] leading-relaxed">{s.body}</p>
          <p className="border-rule text-ink-muted mt-auto border-t border-dashed pt-3 font-mono text-[0.6875rem]">
            {s.detail}
          </p>
        </li>
      ))}
    </ol>
  );
}
