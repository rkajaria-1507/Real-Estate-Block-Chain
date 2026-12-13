import { describe, expect, it } from 'vitest';
import { safeNext } from './redirect';

describe('safeNext', () => {
  it('keeps same-site paths', () => {
    expect(safeNext('/properties/1?x=1#a')).toBe('/properties/1?x=1#a');
  });
  it.each(['https://evil.example', '//evil.example', '/\\evil.example', 'javascript:alert(1)', '', null])(
    'rejects %s',
    (v) => {
      expect(safeNext(v)).toBe('/desk');
    },
  );
});
