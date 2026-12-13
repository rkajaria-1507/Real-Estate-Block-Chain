'use client';

import { useActionState } from 'react';
import { Uploader } from '@/components/app/uploader';
import { Field, Textarea } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { attachFile, submitSubmission, withdrawSubmission } from '../actions';

export function SubmissionUploader({ id }: { id: string }) {
  return <Uploader onUploaded={(uploadId) => attachFile(id, uploadId)} />;
}

export function SubmitForm({ id, disabled }: { id: string; disabled: boolean }) {
  const [state, action] = useActionState(submitSubmission, idleState);
  return (
    <form action={action} className="space-y-4">
      <input type="hidden" name="id" value={id} />
      <Field label="Anything the reviewer should know?" name="note" optional>
        {(p) => <Textarea {...p} rows={2} maxLength={2000} />}
      </Field>
      <FormMessage state={state} />
      {disabled ? <p className="text-[0.8125rem] text-ink-muted">Add at least one file first.</p> : null}
      {disabled ? null : <SubmitButton pendingLabel="Sending…">Send for review</SubmitButton>}
    </form>
  );
}

export function WithdrawForm({ id }: { id: string }) {
  const [state, action] = useActionState(withdrawSubmission, idleState);
  return (
    <form action={action} className="space-y-2">
      <input type="hidden" name="id" value={id} />
      <FormMessage state={state} />
      <SubmitButton variant="danger" size="sm" pendingLabel="Withdrawing…">
        Withdraw upload
      </SubmitButton>
    </form>
  );
}
