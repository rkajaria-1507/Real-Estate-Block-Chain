'use client';

import { useActionState } from 'react';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { setOrganisationActive } from '../actions';

export function ActiveToggle({ orgId, isActive }: { orgId: string; isActive: boolean }) {
  const [state, action] = useActionState(setOrganisationActive, idleState);
  return (
    <form action={action} className="flex flex-col items-end gap-2">
      <input type="hidden" name="orgId" value={orgId} />
      <input type="hidden" name="active" value={isActive ? '0' : '1'} />
      <SubmitButton variant={isActive ? 'danger' : 'secondary'} size="sm" pendingLabel="Saving…">
        {isActive ? 'Deactivate organisation' : 'Reactivate organisation'}
      </SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}
