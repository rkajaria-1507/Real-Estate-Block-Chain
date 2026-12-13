'use client';

import { useActionState } from 'react';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { cancelSearchRequest } from '../actions';

export function CancelRequest({ id }: { id: string }) {
  const [state, action] = useActionState(cancelSearchRequest, idleState);
  return (
    <form action={action} className="space-y-2">
      <input type="hidden" name="id" value={id} />
      <FormMessage state={state} />
      <SubmitButton variant="danger" size="sm" pendingLabel="Cancelling…">
        Cancel request
      </SubmitButton>
    </form>
  );
}
