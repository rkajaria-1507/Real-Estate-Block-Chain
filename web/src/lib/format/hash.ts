const HEX64 = /^[0-9a-f]{64}$/;

/** "3f9a1c…7be2": keeps the start and end of a long hash, which is how people compare them. */
export function truncateMiddle(value: string, head = 8, tail = 6): string {
  if (value.length <= head + tail + 1) return value;
  return `${value.slice(0, head)}…${value.slice(-tail)}`;
}

/** Normalises pasted SHA-256 text (spaces, upper case, "sha256:" prefix) or returns null. */
export function parseSha256(input: string): string | null {
  const v = input
    .trim()
    .toLowerCase()
    .replace(/^sha-?256[:=\s]*/, '')
    .replace(/[\s:]/g, '');
  return HEX64.test(v) ? v : null;
}

export function isSha256(value: string): boolean {
  return HEX64.test(value);
}

/** Hex encoding of a digest. */
export function toHex(buf: ArrayBuffer): string {
  return Array.from(new Uint8Array(buf), (b) => b.toString(16).padStart(2, '0')).join('');
}

/** "0x12ab…" short form for EVM transaction hashes and addresses. */
export function shortHex(value: string): string {
  return value.startsWith('0x') ? `0x${truncateMiddle(value.slice(2), 6, 4)}` : truncateMiddle(value, 6, 4);
}
