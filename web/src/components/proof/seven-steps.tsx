export const PROOF_STEPS = [
  { title: 'The file', body: 'The SHA-256 of the file you hold equals the content hash in the recorded payload.' },
  { title: 'The payload', body: 'The SHA-256 of the canonical payload (RFC 8785) equals the payload hash in the ledger entry.' },
  { title: 'The entry', body: 'The entry hash recomputes from its fields and the previous entry’s hash.' },
  { title: 'The tree', body: 'The Merkle audit path leads from the entry hash to the checkpoint’s root (RFC 6962).' },
  {
    title: 'The checkpoint',
    body: 'The checkpoint hash recomputes, and its ES256 signature checks out under our published key for that date.',
  },
  { title: 'The timestamp', body: 'The RFC 3161 token stamps the checkpoint hash and chains to the timestamp authority’s root.' },
  { title: 'The chain', body: 'The CheckpointAnchor contract on Base records that checkpoint hash, sent by our published submitter.' },
] as const;

export const PROOF_CLI =
  'go run ./cmd/ledgerctl verify-proof bundle.json --file deed.pdf --keys ledger-keys.json --tsa-roots roots.pem --rpc https://mainnet.base.org';

export function SevenSteps({ compact }: { compact?: boolean }) {
  return (
    <ol className="divide-y divide-rule rounded-lg border border-rule bg-card">
      {PROOF_STEPS.map((s, i) => (
        <li key={s.title} className={`grid grid-cols-[2.5rem_1fr] gap-3 ${compact ? 'px-4 py-3' : 'px-5 py-4'}`}>
          <span className="font-mono text-sm text-seal tabular">{String(i + 1).padStart(2, '0')}</span>
          <div>
            <p className="text-sm font-medium text-ink">{s.title}</p>
            <p className="text-sm leading-relaxed text-ink-muted">{s.body}</p>
          </div>
        </li>
      ))}
    </ol>
  );
}

export function CliBlock() {
  return (
    <div className="space-y-2">
      <pre className="rounded-md break-all whitespace-pre-wrap border border-rule bg-ink p-4 font-mono text-[0.75rem] leading-relaxed text-paper">
        <code>{PROOF_CLI}</code>
      </pre>
      <p className="text-[0.8125rem] text-ink-muted">
        Exit code 0: every step passed. 3: nothing failed but some steps could not be run with the inputs given. 1: a
        step failed. The tool is open source in our repository; you can also write your own from the steps above.
      </p>
    </div>
  );
}
