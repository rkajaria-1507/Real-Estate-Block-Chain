import { describe, expect, it } from 'vitest';
import { describeWitness, explorerBase, txUrl } from './chain';

const tx = `0x${'ab'.repeat(32)}`;

describe('block explorers', () => {
  it('maps Base and Base Sepolia', () => {
    expect(explorerBase(8453)).toBe('https://basescan.org');
    expect(explorerBase(84532)).toBe('https://sepolia.basescan.org');
    expect(explorerBase(1)).toBeNull();
  });
  it('only links well-formed transaction hashes', () => {
    expect(txUrl(84532, tx)).toBe(`https://sepolia.basescan.org/tx/${tx}`);
    expect(txUrl(84532, 'javascript:alert(1)')).toBeNull();
  });
});

describe('describeWitness', () => {
  it('describes an EVM anchor with a link', () => {
    const v = describeWitness({
      method: 'evm',
      status: 'confirmed',
      simulated: false,
      details: { chain_id: 8453, tx_hash: tx, block_number: 123, anchored_at: '2026-12-13T10:00:00Z' },
    });
    expect(v.title).toBe('Anchored on Base');
    expect(v.confirmed).toBe(true);
    expect(v.lines.find((l) => l.label === 'Transaction')?.href).toBe(`https://basescan.org/tx/${tx}`);
    expect(v.at).toBe('2026-12-13T10:00:00Z');
  });
  it('describes an RFC 3161 stamp', () => {
    const v = describeWitness({
      method: 'rfc3161',
      status: 'confirmed',
      simulated: false,
      details: { tsa: 'Test TSA', serial: '42', gen_time: '2026-12-13T10:00:00Z' },
    });
    expect(v.title).toBe('RFC 3161 timestamp');
    expect(v.lines.map((l) => l.value)).toEqual(['Test TSA', '42']);
  });
  it('flags simulated witnesses', () => {
    expect(
      describeWitness({ method: 'simulated', status: 'confirmed', simulated: true, details: {} }).simulated,
    ).toBe(true);
  });
});
