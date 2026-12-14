/**
 * ADR 0004: never say "verified". Scans every source file for the word
 * family. The only allowed occurrences are code, never copy shown to people:
 * the offline tool's name (`ledgerctl verify-proof`), the API path
 * `/ledger/verify`, and the Supabase MFA factor status value `'verified'`.
 */
import { readdirSync, readFileSync, statSync } from 'node:fs';
import path from 'node:path';
import { describe, expect, it } from 'vitest';

const ROOT = path.resolve(import.meta.dirname, '..');
const WORD = /\bverif(y|ied|ication)\b/gi;
const ALLOWED_CONTEXTS = [/ledgerctl verify-proof/, /'\/ledger\/verify'/, /status === 'verified'/];
const SKIP = new Set(['lib/api/schema.d.ts', 'test/wording.test.ts']);

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const p = path.join(dir, name);
    if (statSync(p).isDirectory()) return files(p);
    return /\.(ts|tsx|css|md|json)$/.test(name) ? [p] : [];
  });
}

describe('ADR 0004 wording', () => {
  it('no user-facing "verify / verified / verification"', () => {
    const offenders: string[] = [];
    for (const file of files(ROOT)) {
      const rel = path.relative(ROOT, file).split(path.sep).join('/');
      if (SKIP.has(rel)) continue;
      readFileSync(file, 'utf8')
        .split('\n')
        .forEach((line, i) => {
          for (const m of line.matchAll(WORD)) {
            const ctx = line.slice(Math.max(0, (m.index ?? 0) - 12), (m.index ?? 0) + 20);
            if (!ALLOWED_CONTEXTS.some((re) => re.test(ctx)))
              offenders.push(`${rel}:${i + 1}: ${line.trim()}`);
          }
        });
    }
    expect(offenders).toEqual([]);
  });
});
