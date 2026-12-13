'use client';

import { useActionState } from 'react';
import { Field, Input, Select, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { Seal } from '@/components/ui/seal';
import { idleState } from '@/lib/action-state';
import { requestAccess } from './actions';

const segments = [
  ['law_firm', 'Advocate or law firm'],
  ['lender', 'Bank, NBFC or housing finance company'],
  ['broker', 'Broker'],
  ['developer', 'Developer'],
  ['government', 'Government department'],
  ['individual', 'Property owner or buyer'],
  ['other', 'Something else'],
] as const;

export function RequestAccessForm({ segment }: { segment?: string }) {
  const [state, action] = useActionState(requestAccess, idleState);
  if (state.ok) {
    return (
      <div role="status" className="border-rule bg-card space-y-3 rounded-lg border p-8">
        <Seal size={40} />
        <h2 className="font-display text-2xl">Request received.</h2>
        <p className="text-ink-muted">{state.message}</p>
      </div>
    );
  }
  const v = state.values ?? {};
  const f = state.fields ?? {};
  return (
    <form action={action} className="border-rule bg-card space-y-5 rounded-lg border p-6 md:p-8" noValidate>
      <div className="grid gap-5 sm:grid-cols-2">
        <Field label="Your name" name="name" error={f.name}>
          {(p) => <Input {...p} autoComplete="name" defaultValue={v.name} required />}
        </Field>
        <Field label="Work email" name="email" error={f.email}>
          {(p) => <Input {...p} type="email" autoComplete="email" defaultValue={v.email} required />}
        </Field>
      </div>
      <Field label="Organisation" name="organisation" error={f.organisation}>
        {(p) => <Input {...p} autoComplete="organization" defaultValue={v.organisation} required />}
      </Field>
      <Field label="What describes you best?" name="segment" error={f.segment}>
        {(p) => (
          <Select {...p} defaultValue={v.segment ?? segment ?? ''} required>
            <option value="" disabled>
              Choose one
            </option>
            {segments.map(([value, label]) => (
              <option key={value} value={value}>
                {label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field
        label="What would you like to use Dalil for?"
        name="message"
        optional
        hint="For example: the number of files a month, Kolkata flats or rural plots, which districts."
        error={f.message}
      >
        {(p) => <Textarea {...p} rows={4} defaultValue={v.message} />}
      </Field>
      {/* Honeypot: hidden from people and assistive technology. */}
      <div aria-hidden="true" className="absolute -left-[9999px] h-0 overflow-hidden">
        <label>
          Website
          <input type="text" name="website" tabIndex={-1} autoComplete="off" />
        </label>
      </div>
      <FormMessage state={state} />
      <div className="flex flex-wrap items-center justify-between gap-4">
        <p className="text-ink-muted max-w-sm text-[0.8125rem]">
          We use these details only to reply to you. See the privacy notice.
        </p>
        <SubmitButton pendingLabel="Sending…">Send request</SubmitButton>
      </div>
    </form>
  );
}
