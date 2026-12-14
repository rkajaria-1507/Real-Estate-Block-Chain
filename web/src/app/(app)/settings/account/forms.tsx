'use client';

import { useActionState } from 'react';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { removeFactor } from './actions';

export function RemoveFactor({ factorId, name }: { factorId: string; name: string }) {
  const [state, action] = useActionState(removeFactor, idleState);
  return (
    <form
      action={action}
      onSubmit={(e) => {
        if (
          !window.confirm(
            `Remove “${name}”? You will need to set up a new authenticator if your role requires one.`,
          )
        )
          e.preventDefault();
      }}
    >
      <input type="hidden" name="factorId" value={factorId} />
      <SubmitButton variant="danger" size="sm" pendingLabel="Removing…">
        Remove
      </SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}
