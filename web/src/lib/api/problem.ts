import type { Problem } from './types';

/** What the UI should do with a failed API call. */
export type ProblemAction =
  | { kind: 'sign-in' }
  | { kind: 'mfa' }
  | { kind: 'no-membership' }
  | { kind: 'inactive' }
  | { kind: 'forbidden' }
  | { kind: 'not-found' }
  | { kind: 'rate-limited'; retryAfterSeconds: number | null }
  | { kind: 'invalid'; fields: Record<string, string> }
  | { kind: 'conflict'; message: string }
  | { kind: 'error'; message: string };

export function isProblem(value: unknown): value is Problem {
  return (
    typeof value === 'object' &&
    value !== null &&
    typeof (value as { status?: unknown }).status === 'number' &&
    typeof (value as { code?: unknown }).code === 'string'
  );
}

const MESSAGES: Record<string, string> = {
  invitation_invalid:
    'This invitation link has expired, been used or been withdrawn. Ask whoever invited you for a new one.',
  invitation_email_mismatch:
    'You are signed in with a different email address from the one this invitation was sent to. Sign out and use the invited address.',
  email_not_verified: 'Confirm your email address first: open the link we emailed you, then try again.',
  already_member: 'You are already a member of an organisation on Dalil.',
  last_admin: 'An organisation needs at least one admin. Make someone else an admin first.',
  self_action: 'You cannot do this to your own account. Ask another admin.',
  upload_incomplete: 'Some parts of the file did not arrive. Try the upload again.',
  upload_size_mismatch: 'The file changed size while uploading. Choose it again and retry.',
  upload_hash_mismatch:
    'The file changed while uploading (its fingerprint no longer matches). Choose it again and retry.',
  upload_type_not_allowed: 'Only PDF, JPEG, PNG or TIFF files can be uploaded.',
  upload_consumed: 'This upload has already been attached to something else.',
  payload_too_large: 'That file is larger than 25 MB. Scan at a lower resolution or split it.',
  idempotency_conflict:
    'This action was already submitted with different details. Reload the page and try again.',
  not_anchored:
    'The proof is not ready yet: no witness has confirmed the checkpoint covering this record. Check again in about ten minutes.',
  internal: 'Something went wrong on our side. It has been logged; please try again in a minute.',
};

/** A message a person can act on. Never exposes internals. */
export function problemMessage(p: Problem): string {
  const known = MESSAGES[p.code];
  if (known) return known;
  if (p.detail && p.status < 500) return p.detail;
  if (p.status === 429) return 'Too many attempts in a short time. Wait a minute and try again.';
  if (p.status >= 500) return MESSAGES.internal as string;
  return p.title || 'That did not work. Please try again.';
}

export function problemAction(p: Problem, retryAfter?: string | null): ProblemAction {
  switch (p.code) {
    case 'unauthenticated':
    case 'invalid_token':
      return { kind: 'sign-in' };
    case 'mfa_required':
      return { kind: 'mfa' };
    case 'no_membership':
      return { kind: 'no-membership' };
    case 'account_inactive':
      return { kind: 'inactive' };
    case 'rate_limited': {
      const n = retryAfter ? Number.parseInt(retryAfter, 10) : NaN;
      return { kind: 'rate-limited', retryAfterSeconds: Number.isFinite(n) && n > 0 ? n : null };
    }
    case 'validation_failed': {
      const fields: Record<string, string> = {};
      for (const e of p.errors ?? []) fields[e.field] = e.message;
      return { kind: 'invalid', fields };
    }
  }
  if (p.status === 401) return { kind: 'sign-in' };
  if (p.status === 404) return { kind: 'not-found' };
  if (p.status === 403) return { kind: 'forbidden' };
  if (p.status === 429) return { kind: 'rate-limited', retryAfterSeconds: null };
  if (p.status === 409) return { kind: 'conflict', message: problemMessage(p) };
  if (p.status === 422) return { kind: 'invalid', fields: {} };
  return { kind: 'error', message: problemMessage(p) };
}

/** A failed API call, carried as an exception through server code. */
export class ApiError extends Error {
  readonly problem: Problem;
  readonly retryAfter: string | null;
  constructor(problem: Problem, retryAfter: string | null = null) {
    super(`${problem.status} ${problem.code}: ${problem.title}`);
    this.name = 'ApiError';
    this.problem = problem;
    this.retryAfter = retryAfter;
  }
}

/** Builds a Problem for a response that did not carry one (proxy error, HTML, network). */
export function syntheticProblem(status: number, code = status >= 500 ? 'internal' : 'bad_request'): Problem {
  return { type: 'about:blank', title: 'Request failed', status, code };
}
