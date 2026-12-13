'use client';

import { useActionState } from 'react';
import { Field, Input } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { requestReset } from './actions';

export function ForgotForm() {
  const [state, action] = useActionState(requestReset, idleState);
  return (
    <form action={action} className="space-y-5" noValidate>
      <Field label="Email" name="email" error={state.fields?.email}>
        {(p) => (
          <Input {...p} type="email" autoComplete="email" defaultValue={state.values?.email} required />
        )}
      </Field>
      <FormMessage state={state} />
      <SubmitButton className="w-full" size="lg" pendingLabel="Sending…">
        Email me a reset link
      </SubmitButton>
    </form>
  );
}
