'use client';

import { useActionState } from 'react';
import { Field, Input } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { acceptInvitation, createAccount } from './actions';

export function AcceptForm({ token }: { token: string }) {
  const [state, action] = useActionState(acceptInvitation, idleState);
  return (
    <form action={action} className="space-y-5" noValidate>
      <input type="hidden" name="token" value={token} />
      <Field
        label="Your name, as colleagues should see it"
        name="displayName"
        error={state.fields?.displayName}
      >
        {(p) => <Input {...p} autoComplete="name" defaultValue={state.values?.displayName} required />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton size="lg" className="w-full" pendingLabel="Joining…">
        Join organisation
      </SubmitButton>
    </form>
  );
}

export function CreateAccountForm({ token }: { token: string }) {
  const [state, action] = useActionState(createAccount, idleState);
  if (state.ok) {
    return (
      <p role="status" className="border-success/30 bg-success-tint rounded-md border px-4 py-3 text-sm">
        {state.message}
      </p>
    );
  }
  return (
    <form action={action} className="space-y-5" noValidate>
      <input type="hidden" name="token" value={token} />
      <Field
        label="Email"
        name="email"
        error={state.fields?.email}
        hint="Use the address this invitation was sent to."
      >
        {(p) => (
          <Input {...p} type="email" autoComplete="username" defaultValue={state.values?.email} required />
        )}
      </Field>
      <Field
        label="Choose a password"
        name="password"
        error={state.fields?.password}
        hint="At least 12 characters."
      >
        {(p) => <Input {...p} type="password" autoComplete="new-password" required />}
      </Field>
      <Field label="Type it again" name="confirm" error={state.fields?.confirm}>
        {(p) => <Input {...p} type="password" autoComplete="new-password" required />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton size="lg" className="w-full" pendingLabel="Creating account…">
        Create account
      </SubmitButton>
    </form>
  );
}
