'use client';

import { useActionState } from 'react';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { claimNext } from './actions';

export function ClaimNext() {
  const [state, action] = useActionState(claimNext, idleState);
  return (
    <form action={action} className="flex flex-col items-end gap-2">
      <SubmitButton pendingLabel="Claiming…">Claim next</SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}
