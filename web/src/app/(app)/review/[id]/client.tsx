'use client';

import { Tabs } from 'radix-ui';
import { useActionState } from 'react';
import { Field, Input, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { claim, decide, release } from '../actions';

export function ClaimForm({ id }: { id: string }) {
  const [state, action] = useActionState(claim, idleState);
  return (
    <form action={action} className="flex flex-col items-end gap-2">
      <input type="hidden" name="id" value={id} />
      <SubmitButton pendingLabel="Claiming…">Claim for review</SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}

export function ReleaseForm({ id }: { id: string }) {
  const [state, action] = useActionState(release, idleState);
  return (
    <form action={action}>
      <input type="hidden" name="id" value={id} />
      <SubmitButton variant="ghost" size="sm" pendingLabel="Releasing…">
        Release back to queue
      </SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}

const tab =
  'border-b-2 border-transparent px-3 pb-2.5 text-sm text-ink-muted data-[state=active]:border-ink data-[state=active]:font-medium data-[state=active]:text-ink hover:text-ink';

export function DecisionForm({
  id,
  files,
  today,
}: {
  id: string;
  files: { id: string; filename: string }[];
  today: string;
}) {
  const [state, action] = useActionState(decide, idleState);
  const f = state.fields ?? {};
  return (
    <Tabs.Root defaultValue="accept" className="space-y-5">
      <Tabs.List aria-label="Decision" className="border-rule flex gap-2 border-b">
        <Tabs.Trigger value="accept" className={tab}>
          Accept
        </Tabs.Trigger>
        <Tabs.Trigger value="needs_info" className={tab}>
          Ask for more
        </Tabs.Trigger>
        <Tabs.Trigger value="reject" className={tab}>
          Reject
        </Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="accept">
        <form action={action} className="space-y-5" noValidate>
          <input type="hidden" name="id" value={id} />
          <input type="hidden" name="outcome" value="accept" />
          <p className="text-ink-muted text-sm">
            Describe each file as a register entry. The record date is the date the document itself shows, not
            today.
          </p>
          {files.map((file, i) => (
            <fieldset key={file.id} className="border-rule space-y-4 rounded-md border p-4">
              <legend className="text-ink-muted px-1 font-mono text-[0.75rem]">
                {String(i + 1).padStart(2, '0')} · {file.filename}
              </legend>
              <input type="hidden" name="fileId" value={file.id} />
              <Field
                label="Title"
                name={`title-${file.id}`}
                error={f[`title-${file.id}`]}
                hint="e.g. “Deed of conveyance 1234/2009, ADSR Sonarpur”"
              >
                {(p) => <Input {...p} required maxLength={200} />}
              </Field>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="Record as of" name={`asof-${file.id}`} error={f[`asof-${file.id}`]}>
                  {(p) => <Input {...p} type="date" max={today} required />}
                </Field>
                <Field label="Source reference" name={`ref-${file.id}`} optional error={f[`ref-${file.id}`]}>
                  {(p) => <Input {...p} className="font-mono" maxLength={200} />}
                </Field>
              </div>
            </fieldset>
          ))}
          <FormMessage state={state} />
          <SubmitButton pendingLabel="Recording…">Accept and record</SubmitButton>
        </form>
      </Tabs.Content>
      <Tabs.Content value="needs_info">
        <form action={action} className="space-y-4" noValidate>
          <input type="hidden" name="id" value={id} />
          <input type="hidden" name="outcome" value="needs_info" />
          <Field label="What do you need from the customer?" name="reason" error={f.reason}>
            {(p) => <Textarea {...p} rows={3} required maxLength={2000} />}
          </Field>
          <FormMessage state={state} />
          <SubmitButton variant="secondary" pendingLabel="Sending…">
            Return to customer
          </SubmitButton>
        </form>
      </Tabs.Content>
      <Tabs.Content value="reject">
        <form action={action} className="space-y-4" noValidate>
          <input type="hidden" name="id" value={id} />
          <input type="hidden" name="outcome" value="reject" />
          <Field
            label="Reason (the customer sees this)"
            name="reason"
            error={f.reason}
            hint="Say what is wrong in plain words, e.g. “Pages 3–5 of the deed are missing.”"
          >
            {(p) => <Textarea {...p} rows={3} required maxLength={2000} />}
          </Field>
          <FormMessage state={state} />
          <SubmitButton variant="danger" pendingLabel="Rejecting…">
            Reject upload
          </SubmitButton>
        </form>
      </Tabs.Content>
    </Tabs.Root>
  );
}
