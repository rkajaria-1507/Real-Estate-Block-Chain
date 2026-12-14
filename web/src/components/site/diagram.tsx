/** How it works diagram: entries → Merkle tree → checkpoint → witnesses. Plain HTML so it reflows on phones. */
export function TrailDiagram() {
  const entries = ['#1041 deed', '#1042 khatian', '#1043 mutation', '#1044 review'];
  return (
    <figure className="border-rule bg-card rounded-lg border p-5 md:p-8">
      <div className="grid items-stretch gap-4 md:grid-cols-[1fr_auto_1fr_auto_1fr] md:gap-3">
        <div className="space-y-2">
          <p className="eyebrow">Ledger entries</p>
          <ol className="space-y-1.5">
            {entries.map((e, i) => (
              <li
                key={e}
                className="border-rule bg-card-2 flex items-center gap-2 rounded-sm border px-2.5 py-1.5 font-mono text-[0.75rem]"
              >
                <span className="text-ink-muted">{i === 0 ? '…' : '↳'}</span>
                <span>{e}</span>
              </li>
            ))}
          </ol>
          <p className="text-ink-muted text-[0.75rem]">Each entry includes the hash of the one before it.</p>
        </div>
        <Arrow />
        <div className="space-y-2">
          <p className="eyebrow">Signed checkpoint</p>
          <div className="border-ink/70 bg-card rounded-md border p-3 font-mono text-[0.75rem] leading-relaxed">
            <div>from_seq 1041</div>
            <div>to_seq 1044</div>
            <div>merkle_root 7d1f…e20a</div>
            <div>prev_checkpoint 31c8…9b04</div>
            <div className="border-rule text-ink-muted mt-1 border-t border-dashed pt-1">
              sig ES256 · key ck-2026-12
            </div>
          </div>
          <p className="text-ink-muted text-[0.75rem]">
            Checkpoints chain to each other, so none can be dropped quietly.
          </p>
        </div>
        <Arrow />
        <div className="space-y-2">
          <p className="eyebrow">Witnesses</p>
          <div className="space-y-2">
            <div className="border-seal/40 bg-seal-tint rounded-md border p-3 text-[0.8125rem]">
              <p className="text-ink font-medium">RFC 3161 timestamp</p>
              <p className="text-ink-muted">A timestamp authority signs the checkpoint hash and the time.</p>
            </div>
            <div className="border-seal/40 bg-seal-tint rounded-md border p-3 text-[0.8125rem]">
              <p className="text-ink font-medium">Base blockchain</p>
              <p className="text-ink-muted">
                The checkpoint hash is written to a public contract nobody can edit.
              </p>
            </div>
          </div>
        </div>
      </div>
      <figcaption className="border-rule text-ink-muted mt-5 border-t pt-4 text-[0.8125rem]">
        Only the checkpoint hash leaves Dalil. Document contents, names and per-document hashes stay inside.
      </figcaption>
    </figure>
  );
}

function Arrow() {
  return (
    <div aria-hidden="true" className="text-ink-muted flex items-center justify-center">
      <span className="hidden font-mono text-lg md:block">→</span>
      <span className="font-mono text-lg md:hidden">↓</span>
    </div>
  );
}
