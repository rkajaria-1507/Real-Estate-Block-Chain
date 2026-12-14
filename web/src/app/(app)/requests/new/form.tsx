'use client';

import { useActionState } from 'react';
import { Field, Select, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { cn } from '@/components/ui/cn';
import { idleState } from '@/lib/action-state';
import { createSearchRequest } from '../actions';

export function SearchRequestForm({
  properties,
  selected,
}: {
  properties: { id: string; label: string }[];
  selected?: string;
}) {
  const [state, action] = useActionState(createSearchRequest, idleState);
  const v = state.values ?? {};
  const f = state.fields ?? {};
  return (
    <form action={action} className="max-w-2xl space-y-6" noValidate>
      <Field
        label="Property"
        name="propertyId"
        optional
        error={f.propertyId}
        hint="Leave empty if the property is not on Dalil yet and describe it below."
      >
        {(p) => (
          <Select {...p} defaultValue={v.propertyId ?? selected ?? ''}>
            <option value="">Not on Dalil yet</option>
            {properties.map((pr) => (
              <option key={pr.id} value={pr.id}>
                {pr.label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field
        label="Address"
        name="addressText"
        optional
        error={f.addressText}
        hint="Premises number, street, ward and municipality, as far as you know them."
      >
        {(p) => <Textarea {...p} rows={2} maxLength={1000} defaultValue={v.addressText} />}
      </Field>
      <Field
        label="Land details and what you need"
        name="landDetails"
        optional
        error={f.landDetails}
        hint="Mouza, JL number, khatian and dag if known, and which records: e.g. “certified copy of deed 1234/2009 at ADSR Sonarpur”."
      >
        {(p) => <Textarea {...p} rows={4} maxLength={2000} defaultValue={v.landDetails} />}
      </Field>
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">How soon?</legend>
        <div className="grid gap-3 sm:grid-cols-2">
          {[
            { value: 'standard', title: 'Standard', body: 'Due in about 14 days.' },
            { value: 'express', title: 'Express', body: 'Due in about 3 days, where the source allows.' },
          ].map((o) => (
            <label
              key={o.value}
              className={cn(
                'border-rule bg-card has-[:checked]:border-brand has-[:checked]:ring-brand has-[:focus-visible]:outline-brand cursor-pointer rounded-lg border p-4 has-[:checked]:ring-1 has-[:focus-visible]:outline-2',
              )}
            >
              <input
                type="radio"
                name="priority"
                value={o.value}
                defaultChecked={(v.priority ?? 'standard') === o.value}
                className="sr-only"
              />
              <span className="block font-medium">{o.title}</span>
              <span className="text-ink-muted text-[0.8125rem]">{o.body}</span>
            </label>
          ))}
        </div>
      </fieldset>
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Sending…">Send request</SubmitButton>
    </form>
  );
}
