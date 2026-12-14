'use client';

import { useActionState } from 'react';
import { Field, Select, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { createSubmission } from '../actions';

export function NewUploadForm({
  properties,
  selected,
}: {
  properties: { id: string; label: string }[];
  selected?: string;
}) {
  const [state, action] = useActionState(createSubmission, idleState);
  return (
    <form action={action} className="max-w-xl space-y-6" noValidate>
      <Field
        label="Which property are these documents about?"
        name="propertyId"
        error={state.fields?.propertyId}
      >
        {(p) => (
          <Select {...p} defaultValue={selected ?? ''} required>
            <option value="" disabled>
              Choose a property
            </option>
            {properties.map((pr) => (
              <option key={pr.id} value={pr.id}>
                {pr.label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field
        label="Note for the reviewer"
        name="note"
        optional
        hint="For example: “Deed and 2024 mutation. Original khatian is with the bank.”"
      >
        {(p) => <Textarea {...p} rows={3} maxLength={2000} />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Starting…">Continue to files</SubmitButton>
    </form>
  );
}
