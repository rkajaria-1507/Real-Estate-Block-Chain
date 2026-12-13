import 'server-only';
import { redirect } from 'next/navigation';
import { ApiError, problemAction, problemMessage } from '@/lib/api/problem';

import type { ActionState } from '@/lib/action-state';

export type { ActionState };

/** Turns an API problem into form state, or navigates for auth problems. */
export function fromError(e: unknown, values?: Record<string, string>): ActionState {
  if (!(e instanceof ApiError)) throw e;
  const action = problemAction(e.problem, e.retryAfter);
  switch (action.kind) {
    case 'sign-in':
      redirect('/sign-in');
    case 'mfa':
      redirect('/mfa');
    case 'no-membership':
      redirect('/no-access');
    case 'inactive':
      redirect('/no-access?reason=inactive');
    case 'rate-limited':
      return {
        ok: false,
        values,
        message: action.retryAfterSeconds
          ? `Too many attempts. Try again in ${action.retryAfterSeconds} seconds.`
          : 'Too many attempts. Wait a minute and try again.',
      };
    case 'invalid':
      return {
        ok: false,
        values,
        fields: action.fields,
        message: Object.keys(action.fields).length
          ? 'Check the highlighted fields.'
          : problemMessage(e.problem),
      };
    case 'forbidden':
      return {
        ok: false,
        values,
        message: 'Your role does not allow this. Ask an admin of your organisation.',
      };
    case 'not-found':
      return {
        ok: false,
        values,
        message: 'That item no longer exists or you cannot see it. Reload the page.',
      };
    default:
      return { ok: false, values, message: problemMessage(e.problem) };
  }
}
