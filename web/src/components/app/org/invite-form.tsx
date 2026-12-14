'use client';

import { useActionState } from 'react';
import { Field, Input, Select } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { Hash } from '@/components/ui/hash';
import { idleState } from '@/lib/action-state';
import { roleLabel } from '@/lib/format/text';
import { inviteMember } from './actions';

export function InviteForm({
  orgId,
  roles,
  defaultRole,
}: {
  orgId: string;
  roles: string[];
  defaultRole: string;
}) {
  const [state, action] = useActionState(inviteMember, idleState);
  return (
    <div className="space-y-4">
      <form action={action} className="grid gap-4 sm:grid-cols-[1fr_12rem_auto] sm:items-end" noValidate>
        <input type="hidden" name="orgId" value={orgId} />
        <Field label="Email" name="email" error={state.fields?.email}>
          {(p) => (
            <Input
              {...p}
              type="email"
              autoComplete="off"
              defaultValue={state.ok ? '' : state.values?.email}
              required
            />
          )}
        </Field>
        <Field label="Role" name="role" error={state.fields?.role}>
          {(p) => (
            <Select {...p} defaultValue={state.values?.role ?? defaultRole}>
              {roles.map((r) => (
                <option key={r} value={r}>
                  {roleLabel(r)}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <SubmitButton pendingLabel="Creating…">Create invitation</SubmitButton>
      </form>
      {state.ok && state.data?.link ? (
        <div role="status" className="border-brand/25 bg-brand-tint space-y-2 rounded-md border p-4">
          <p className="text-sm font-medium">{state.message}</p>
          <div className="flex flex-wrap items-center gap-2 text-sm">
            <span className="text-ink-muted">Join link</span>
            <Hash value={state.data.link} label="invitation link" head={40} tail={10} />
          </div>
          <p className="text-ink-muted text-[0.8125rem]">
            Send it to {state.data.email} yourself. It expires in seven days and works once.
          </p>
        </div>
      ) : (
        <FormMessage state={state} />
      )}
    </div>
  );
}
