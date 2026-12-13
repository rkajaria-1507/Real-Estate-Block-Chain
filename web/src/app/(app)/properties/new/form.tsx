'use client';

import { useActionState, useState, useTransition } from 'react';
import { Field, Input, Select, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { cn } from '@/components/ui/cn';
import { idleState } from '@/lib/action-state';
import type { IdentifierScheme, Locality } from '@/lib/api/types';
import { createProperty, findLocalities } from './actions';

type Kind = 'flat' | 'plot' | 'independent_house';

const KINDS: { value: Kind; title: string; body: string }[] = [
  {
    value: 'flat',
    title: 'Flat in Kolkata or a town',
    body: 'Identified by ward and the municipal assessee or premises number.',
  },
  { value: 'plot', title: 'Rural plot', body: 'Identified by mouza and the LR (or old RS) dag number.' },
  {
    value: 'independent_house',
    title: 'Independent house',
    body: 'A house on its own land, in a ward or a mouza.',
  },
];

export function AddPropertyForm({
  localities: initial,
  schemes,
}: {
  localities: Locality[];
  schemes: IdentifierScheme[];
}) {
  const [state, action] = useActionState(createProperty, idleState);
  const v = state.values ?? {};
  const f = state.fields ?? {};
  const [kind, setKind] = useState<Kind>((v.kind as Kind) || 'flat');
  const [localities, setLocalities] = useState(initial);
  const [lq, setLq] = useState('');
  const [searching, start] = useTransition();
  const level = kind === 'plot' ? 'mouza' : kind === 'flat' ? 'ward' : null;
  const subject = kind === 'plot' ? 'land_parcel' : kind === 'flat' ? 'property_unit' : null;
  const shownLocalities = localities.filter((l) => !level || l.level === level);
  const shownSchemes = schemes.filter((s) => !subject || s.subjectKind === subject);

  return (
    <form action={action} className="space-y-8" noValidate>
      <fieldset className="space-y-3">
        <legend className="mb-2 text-sm font-medium">What kind of property?</legend>
        <div className="grid gap-3 md:grid-cols-3">
          {KINDS.map((k) => (
            <label
              key={k.value}
              className={cn(
                'bg-card has-[:focus-visible]:outline-brand relative cursor-pointer rounded-lg border p-4 transition-colors has-[:focus-visible]:outline-2',
                kind === k.value ? 'border-brand ring-brand ring-1' : 'border-rule hover:border-rule-strong',
              )}
            >
              <input
                type="radio"
                name="kind"
                value={k.value}
                checked={kind === k.value}
                onChange={() => setKind(k.value)}
                className="sr-only"
              />
              <span className="block font-medium">{k.title}</span>
              <span className="text-ink-muted mt-1 block text-[0.8125rem] leading-relaxed">{k.body}</span>
            </label>
          ))}
        </div>
        {f.kind ? <p className="text-danger text-[0.8125rem] font-medium">{f.kind}</p> : null}
      </fieldset>

      <Field
        label="A name you will recognise"
        name="label"
        error={f.label}
        hint={
          kind === 'plot'
            ? 'For example: “Plot, LR dag 1123, Bishnupur”.'
            : 'For example: “Flat 3C, Lake View Apartments”.'
        }
      >
        {(p) => <Input {...p} defaultValue={v.label} required maxLength={200} />}
      </Field>

      <div className="space-y-2">
        <Field
          label={level === 'mouza' ? 'Mouza' : level === 'ward' ? 'Ward' : 'Ward or mouza'}
          name="localityId"
          error={f.localityId}
          hint="Only places we have reference data for are listed. If yours is missing, raise a search request instead."
        >
          {(p) => (
            <Select key={kind} {...p} defaultValue={v.localityId ?? ''} required>
              <option value="" disabled>
                {shownLocalities.length ? 'Choose one' : 'None found, search below'}
              </option>
              {shownLocalities.map((l) => (
                <option key={l.id} value={l.id}>
                  {l.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <div className="flex items-center gap-2">
          <label htmlFor="locality-search" className="sr-only">
            Search places
          </label>
          <Input
            id="locality-search"
            value={lq}
            onChange={(e) => setLq(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                start(async () => setLocalities(await findLocalities(lq)));
              }
            }}
            placeholder="Search by name, then press Enter"
            className="h-9 max-w-xs text-[0.8125rem]"
          />
          <span aria-live="polite" className="text-ink-muted text-[0.8125rem]">
            {searching ? 'Searching…' : ''}
          </span>
        </div>
      </div>

      <div className="grid gap-5 md:grid-cols-[1fr_1.2fr]">
        <Field label="Register identifier" name="identifierScheme" optional error={f.identifierScheme}>
          {(p) => (
            <Select key={`s-${kind}`} {...p} defaultValue={v.identifierScheme ?? ''}>
              <option value="">None yet</option>
              {shownSchemes.map((s) => (
                <option key={s.code} value={s.code}>
                  {s.label}
                </option>
              ))}
            </Select>
          )}
        </Field>
        <Field
          label="Number"
          name="identifierValue"
          optional
          error={f.identifierValue}
          hint="As written in the register. Bengali digits are fine."
        >
          {(p) => <Input {...p} defaultValue={v.identifierValue} className="font-mono" maxLength={100} />}
        </Field>
      </div>

      <Field label="Address" name="address" optional error={f.address}>
        {(p) => <Textarea {...p} rows={2} defaultValue={v.address} maxLength={500} />}
      </Field>

      <FormMessage state={state} />
      <div className="border-rule flex items-center gap-3 border-t pt-6">
        <SubmitButton pendingLabel="Adding…">Add property</SubmitButton>
        <p className="text-ink-muted text-[0.8125rem]">
          If it is already on Dalil, we link the existing property.
        </p>
      </div>
    </form>
  );
}
