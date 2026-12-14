import { describe, expect, it } from 'vitest';
import { isSha256, parseSha256, shortHex, toHex, truncateMiddle } from './hash';

const H = 'a'.repeat(32) + 'b'.repeat(32);

describe('truncateMiddle', () => {
  it('keeps head and tail with an ellipsis', () => {
    expect(truncateMiddle(H, 8, 6)).toBe('aaaaaaaa…bbbbbb');
  });
  it('leaves short values alone', () => {
    expect(truncateMiddle('abc123', 8, 6)).toBe('abc123');
  });
});

describe('parseSha256', () => {
  it('normalises case, whitespace and prefixes', () => {
    expect(parseSha256(`  SHA256: ${H.toUpperCase()} `)).toBe(H);
    expect(parseSha256(`sha-256=${H.slice(0, 32)} ${H.slice(32)}`)).toBe(H);
  });
  it('rejects anything that is not 64 hex characters', () => {
    expect(parseSha256('xyz')).toBeNull();
    expect(parseSha256(H.slice(1))).toBeNull();
    expect(parseSha256(`${H}0`)).toBeNull();
    expect(parseSha256('g'.repeat(64))).toBeNull();
  });
  it('isSha256 only accepts lower-case canonical form', () => {
    expect(isSha256(H)).toBe(true);
    expect(isSha256(H.toUpperCase())).toBe(false);
  });
});

describe('toHex and shortHex', () => {
  it('hex-encodes bytes with leading zeros', () => {
    expect(toHex(new Uint8Array([0, 15, 255]).buffer)).toBe('000fff');
  });
  it('shortens EVM hashes keeping the 0x', () => {
    expect(shortHex(`0x${'1'.repeat(64)}`)).toBe('0x111111…1111');
  });
});
