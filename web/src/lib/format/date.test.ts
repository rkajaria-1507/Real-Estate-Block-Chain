import { describe, expect, it } from 'vitest';
import { formatDate, formatDateTime, formatRelative, todayIso } from './date';

describe('dates in Asia/Kolkata', () => {
  it('formats an instant in IST, en-IN', () => {
    // 20:00 UTC is 01:30 the next day in Kolkata.
    expect(formatDate('2026-12-13T20:00:00Z')).toBe('14 Dec 2026');
    expect(formatDateTime('2026-12-13T20:00:00Z')).toBe('14 Dec 2026, 01:30 IST');
  });
  it('treats a record date as a calendar date', () => {
    expect(formatDate('2025-08-01')).toBe('1 Aug 2025');
  });
  it('handles missing and invalid values', () => {
    expect(formatDate(null)).toBe('—');
    expect(formatDate('not a date')).toBe('—');
  });
  it('gives relative phrases', () => {
    const now = new Date('2026-12-13T12:00:00Z');
    expect(formatRelative('2026-12-10T12:00:00Z', now)).toBe('3 days ago');
    expect(formatRelative('2026-12-13T11:59:40Z', now)).toBe('just now');
  });
  it('today is the Kolkata date', () => {
    expect(todayIso(new Date('2026-12-13T19:00:00Z'))).toBe('2026-12-14');
  });
});
