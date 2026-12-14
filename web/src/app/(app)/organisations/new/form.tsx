'use client';

import Link from 'next/link';
import { useActionState } from 'react';
import { Field, Input, Select } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { Hash } from '@/components/ui/hash';
import { idleState } from '@/lib/action-state';
import { orgKindLabel } from '@/lib/format/text';
import { createOrganisation } from '../actions';

const KINDS = ['law_firm', 'lender', 'broker', 'developer', 'government', 'individual'];

export function NewOrganisationForm() {
  const [state, action] = useActionState(createOrganisation, idleState);
  if (state.ok) {
    return (
      <div role="status" className="border-brand/25 bg-brand-tint max-w-2xl space-y-4 rounded-lg border p-6">
        <p className="font-medium">{state.message}</p>
        {state.data?.link ? (
          <p className="flex flex-wrap items-center gap-2 text-sm">
            <span className="text-ink-muted">Join link</span>
            <Hash value={state.data.link} label="invitation link" head={40} tail={10} />
          </p>
        ) : null}
        {state.data?.orgId ? (
          <Link
            href={`/organisations/${state.data.orgId}`}
            className="text-brand inline-block text-sm font-medium underline underline-offset-4"
          >
            Open the organisation
          </Link>
        ) : null}
      </div>
    );
  }
  const v = state.values ?? {};
  const f = state.fields ?? {};
  return (
    <form action={action} className="max-w-2xl space-y-6" noValidate>
      <div className="grid gap-5 sm:grid-cols-[1fr_12rem]">
        <Field label="Legal name" name="legalName" error={f.legalName}>
          {(p) => <Input {...p} defaultValue={v.legalName} required maxLength={200} />}
        </Field>
        <Field label="Kind" name="kind" error={f.kind}>
          {(p) => (
            <Select {...p} defaultValue={v.kind ?? 'law_firm'}>
              {KINDS.map((k) => (
                <option key={k} value={k}>
                  {orgKindLabel(k)}
                </option>
              ))}
            </Select>
          )}
        </Field>
      </div>
      <Field
        label="Short code"
        name="shortCode"
        optional
        error={f.shortCode}
        hint="2–20 capital letters, digits or underscores. Derived from the name if left empty."
      >
        {(p) => (
          <Input {...p} defaultValue={v.shortCode} className="max-w-60 font-mono uppercase" maxLength={20} />
        )}
      </Field>
      <Field
        label="First admin’s email"
        name="adminEmail"
        optional
        error={f.adminEmail}
        hint="We create an invitation for them as admin. You send them the link."
      >
        {(p) => <Input {...p} type="email" defaultValue={v.adminEmail} autoComplete="off" />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Creating…">Create organisation</SubmitButton>
    </form>
  );
}
