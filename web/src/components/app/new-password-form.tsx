'use client';

import { useActionState } from 'react';
import { Field, Input } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState, type ActionState } from '@/lib/action-state';

export function NewPasswordForm({
  action,
  email,
  submitLabel = 'Save new password',
}: {
  action: (prev: ActionState, fd: FormData) => Promise<ActionState>;
  email?: string | null;
  submitLabel?: string;
}) {
  const [state, formAction] = useActionState(action, idleState);
  return (
    <form action={formAction} className="space-y-5" noValidate>
      {/* Lets password managers attach the new password to the right account. */}
      <input
        type="email"
        name="username"
        autoComplete="username"
        defaultValue={email ?? ''}
        hidden
        readOnly
      />
      <Field label="New password" name="password" error={state.fields?.password}>
        {(p) => <Input {...p} type="password" autoComplete="new-password" minLength={12} required />}
      </Field>
      <Field label="Type it again" name="confirm" error={state.fields?.confirm}>
        {(p) => <Input {...p} type="password" autoComplete="new-password" required />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton size="lg" className="w-full" pendingLabel="Saving…">
        {submitLabel}
      </SubmitButton>
    </form>
  );
}
