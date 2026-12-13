'use client';

import { useActionState } from 'react';
import { Input, Select } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { triage } from './actions';

export function TriageForm({ id, status }: { id: string; status: string }) {
  const [state, action] = useActionState(triage, idleState);
  return (
    <form action={action} className="flex flex-wrap items-center gap-2">
      <input type="hidden" name="id" value={id} />
      <label htmlFor={`st-${id}`} className="sr-only">
        Status
      </label>
      <Select
        id={`st-${id}`}
        name="status"
        defaultValue={status === 'new' ? 'contacted' : status}
        className="h-8 w-36 text-[0.8125rem]"
      >
        <option value="contacted">Contacted</option>
        <option value="invited">Invited</option>
        <option value="declined">Declined</option>
        <option value="spam">Spam</option>
      </Select>
      <label htmlFor={`nt-${id}`} className="sr-only">
        Note
      </label>
      <Input
        id={`nt-${id}`}
        name="note"
        placeholder="Note (staff only)"
        className="h-8 w-56 text-[0.8125rem]"
        maxLength={2000}
      />
      <SubmitButton variant="secondary" size="sm" pendingLabel="Saving…">
        Save
      </SubmitButton>
      <FormMessage state={state} className="w-full" />
    </form>
  );
}
