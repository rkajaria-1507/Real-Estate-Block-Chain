/** Block explorer for an EVM chain id (Base mainnet and Base Sepolia). */
export function explorerBase(chainId: number): string | null {
  if (chainId === 8453) return 'https://basescan.org';
  if (chainId === 84532) return 'https://sepolia.basescan.org';
  return null;
}

export function chainName(chainId: number): string {
  if (chainId === 8453) return 'Base';
  if (chainId === 84532) return 'Base Sepolia (test network)';
  return `Chain ${chainId}`;
}

export function txUrl(chainId: number, tx: string): string | null {
  const base = explorerBase(chainId);
  return base && /^0x[0-9a-fA-F]{64}$/.test(tx) ? `${base}/tx/${tx}` : null;
}

type WitnessLike = {
  method: string;
  status: string;
  externalRef?: string | null;
  confirmedAt?: string | null;
  simulated: boolean;
  details: Record<string, unknown>;
};

export type WitnessView = {
  title: string;
  method: string;
  confirmed: boolean;
  simulated: boolean;
  at: string | null;
  lines: { label: string; value: string; href?: string; mono?: boolean }[];
};

function str(v: unknown): string | null {
  if (typeof v === 'string' && v) return v;
  if (typeof v === 'number') return String(v);
  return null;
}

/** Plain-language description of one witness for the integrity panel and public check. */
export function describeWitness(w: WitnessLike): WitnessView {
  const d = w.details ?? {};
  const lines: WitnessView['lines'] = [];
  let title = 'Witness';
  let at = w.confirmedAt ?? null;
  if (w.method === 'evm') {
    const chainId = Number(d.chain_id ?? 0);
    title = `Anchored on ${chainName(chainId)}`;
    const tx = str(d.tx_hash) ?? w.externalRef ?? null;
    if (tx)
      lines.push({ label: 'Transaction', value: tx, href: txUrl(chainId, tx) ?? undefined, mono: true });
    const block = str(d.block_number);
    if (block) lines.push({ label: 'Block', value: block, mono: true });
    const contract = str(d.contract);
    if (contract) lines.push({ label: 'Contract', value: contract, mono: true });
    at = str(d.anchored_at) ?? at;
  } else if (w.method === 'rfc3161') {
    title = 'RFC 3161 timestamp';
    const tsa = str(d.tsa);
    if (tsa) lines.push({ label: 'Timestamp authority', value: tsa });
    const serial = str(d.serial) ?? w.externalRef ?? null;
    if (serial) lines.push({ label: 'Serial', value: serial, mono: true });
    at = str(d.gen_time) ?? at;
  } else if (w.method === 'fabric') {
    title = 'Hyperledger Fabric';
    if (w.externalRef) lines.push({ label: 'Transaction', value: w.externalRef, mono: true });
  } else if (w.method === 'simulated') {
    title = 'Simulated witness (development only)';
  }
  return { title, method: w.method, confirmed: w.status === 'confirmed', simulated: w.simulated, at, lines };
}
