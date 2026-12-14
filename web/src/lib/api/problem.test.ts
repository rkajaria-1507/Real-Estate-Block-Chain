import { describe, expect, it } from 'vitest';
import { isProblem, problemAction, problemMessage } from './problem';
import type { Problem } from './types';

const p = (status: number, code: string, extra: Partial<Problem> = {}): Problem => ({
  type: 'about:blank',
  title: 'T',
  status,
  code,
  ...extra,
});

describe('problemAction', () => {
  it.each([
    [p(401, 'unauthenticated'), 'sign-in'],
    [p(401, 'invalid_token'), 'sign-in'],
    [p(403, 'mfa_required'), 'mfa'],
    [p(403, 'no_membership'), 'no-membership'],
    [p(403, 'account_inactive'), 'inactive'],
    [p(403, 'forbidden'), 'forbidden'],
    [p(404, 'not_found'), 'not-found'],
    [p(409, 'conflict'), 'conflict'],
    [p(500, 'internal'), 'error'],
  ])('maps %o', (problem, kind) => {
    expect(problemAction(problem).kind).toBe(kind);
  });

  it('reads Retry-After for rate limits', () => {
    expect(problemAction(p(429, 'rate_limited'), '30')).toEqual({
      kind: 'rate-limited',
      retryAfterSeconds: 30,
    });
    expect(problemAction(p(429, 'rate_limited'), 'soon')).toEqual({
      kind: 'rate-limited',
      retryAfterSeconds: null,
    });
  });

  it('collects field errors', () => {
    const a = problemAction(p(422, 'validation_failed', { errors: [{ field: 'email', message: 'bad' }] }));
    expect(a).toEqual({ kind: 'invalid', fields: { email: 'bad' } });
  });
});

describe('problemMessage', () => {
  it('uses our wording for known codes', () => {
    expect(problemMessage(p(422, 'upload_type_not_allowed'))).toMatch(/PDF, JPEG, PNG or TIFF/);
  });
  it('never shows server error details', () => {
    expect(problemMessage(p(500, 'weird', { detail: 'pq: relation does not exist' }))).not.toMatch(/pq:/);
  });
  it('shows safe client-error details', () => {
    expect(problemMessage(p(400, 'bad_request', { detail: 'limit must be at most 100' }))).toBe(
      'limit must be at most 100',
    );
  });
});

describe('isProblem', () => {
  it('recognises problem documents', () => {
    expect(isProblem(p(400, 'x'))).toBe(true);
    expect(isProblem({ status: 400 })).toBe(false);
    expect(isProblem(null)).toBe(false);
  });
});
