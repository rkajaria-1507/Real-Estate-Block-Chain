'use client';

import { useActionState, useState } from 'react';
import { Uploader } from '@/components/app/uploader';
import { Field, Input, Select, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { addSourcedDocument, closeSourcing, startSourcing } from '../actions';

const ROUTES = [
  ['certified_copy', 'Certified copy from the office'],
  ['rti', 'RTI application'],
  ['public_portal_by_customer', 'Public portal'],
  ['customer_obtained', 'Customer obtained it'],
] as const;

export function StartForm({
  id,
  properties,
  propertyId,
}: {
  id: string;
  properties: { id: string; label: string }[];
  propertyId?: string | null;
}) {
  const [state, action] = useActionState(startSourcing, idleState);
  return (
    <form action={action} className="space-y-4" noValidate>
      <input type="hidden" name="id" value={id} />
      <Field
        label="Property"
        name="propertyId"
        error={state.fields?.propertyId}
        hint="Link the request to the property the records are about. Add the property first if it is not on Dalil."
      >
        {(p) => (
          <Select {...p} defaultValue={propertyId ?? ''} required>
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
      <Field label="Route" name="route" error={state.fields?.route}>
        {(p) => (
          <Select {...p} defaultValue="certified_copy">
            {ROUTES.map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Starting…">Start sourcing</SubmitButton>
    </form>
  );
}

export function SourcedDocumentForm({
  requestId,
  propertyId,
  sources,
  today,
}: {
  requestId: string;
  propertyId: string;
  sources: { code: string; label: string }[];
  today: string;
}) {
  const [uploadId, setUploadId] = useState<string | null>(null);
  const [filename, setFilename] = useState('');
  const [state, action] = useActionState(addSourcedDocument, idleState);
  const f = state.fields ?? {};
  if (state.ok && uploadId) {
    return (
      <div className="space-y-3">
        <FormMessage state={state} />
        <button
          type="button"
          className="text-brand text-sm underline underline-offset-4"
          onClick={() => {
            setUploadId(null);
            window.location.reload();
          }}
        >
          Add another document
        </button>
      </div>
    );
  }
  if (!uploadId) {
    return (
      <Uploader
        multiple={false}
        label="Choose the obtained file"
        onUploaded={async (id, file) => {
          setUploadId(id);
          setFilename(file.name);
          return { ok: true };
        }}
      />
    );
  }
  return (
    <form action={action} className="border-rule bg-card space-y-4 rounded-lg border p-5" noValidate>
      <p className="text-ink-muted font-mono text-[0.75rem]">{filename} · uploaded</p>
      <input type="hidden" name="uploadId" value={uploadId} />
      <input type="hidden" name="propertyId" value={propertyId} />
      <input type="hidden" name="searchRequestId" value={requestId} />
      <Field label="Source" name="sourceSystem" error={f.sourceSystem}>
        {(p) => (
          <Select {...p} defaultValue="" required>
            <option value="" disabled>
              Choose the register
            </option>
            {sources.map((s) => (
              <option key={s.code} value={s.code}>
                {s.label}
              </option>
            ))}
          </Select>
        )}
      </Field>
      <Field label="Title" name="title" error={f.title}>
        {(p) => <Input {...p} required maxLength={200} />}
      </Field>
      <div className="grid gap-4 sm:grid-cols-3">
        <Field label="Obtained as" name="retrievalMethod" error={f.retrievalMethod}>
          {(p) => (
            <Select {...p} defaultValue="certified_copy">
              <option value="certified_copy">Certified copy</option>
              <option value="rti">RTI reply</option>
              <option value="public_portal_by_customer">Public portal</option>
              <option value="api">Source API</option>
            </Select>
          )}
        </Field>
        <Field label="Record as of" name="recordAsOf" error={f.recordAsOf}>
          {(p) => <Input {...p} type="date" max={today} required />}
        </Field>
        <Field label="Source reference" name="sourceRecordRef" optional error={f.sourceRecordRef}>
          {(p) => <Input {...p} className="font-mono" maxLength={200} />}
        </Field>
      </div>
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Recording…">Record document</SubmitButton>
    </form>
  );
}

export function CloseForm({ id }: { id: string }) {
  const [state, action] = useActionState(closeSourcing, idleState);
  const f = state.fields ?? {};
  return (
    <form action={action} className="space-y-4" noValidate>
      <input type="hidden" name="id" value={id} />
      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">Outcome</legend>
        <label className="flex items-center gap-2 text-sm">
          <input
            type="radio"
            name="outcome"
            value="fulfilled"
            defaultChecked
            className="accent-[var(--brand)]"
          />{' '}
          Fulfilled: records are attached
        </label>
        <label className="flex items-center gap-2 text-sm">
          <input type="radio" name="outcome" value="not_found" className="accent-[var(--brand)]" /> Not found
          at source
        </label>
      </fieldset>
      <Field
        label="Note"
        name="note"
        optional
        error={f.note}
        hint="For “not found”: where you searched and as of which date."
      >
        {(p) => <Textarea {...p} rows={3} maxLength={2000} />}
      </Field>
      <Field
        label="Our cost (₹)"
        name="sourcingCostRupees"
        optional
        error={f.sourcingCostRupees}
        hint="Fees and travel, for unit economics. Not shown to the customer."
      >
        {(p) => <Input {...p} type="number" min={0} step="1" inputMode="numeric" className="max-w-40" />}
      </Field>
      <FormMessage state={state} />
      <SubmitButton variant="secondary" pendingLabel="Closing…">
        Close request
      </SubmitButton>
    </form>
  );
}
