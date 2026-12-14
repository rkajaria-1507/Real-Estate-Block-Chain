'use client';

import { useActionState, useState } from 'react';
import { LockOpen } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Dialog, DialogClose } from '@/components/ui/dialog';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { unlockDocument } from './actions';

export function UnlockButton({
  id,
  title,
  price,
  priceNote,
  allowed,
  denyReason,
}: {
  id: string;
  title: string;
  price: string;
  priceNote: string | null;
  allowed: boolean;
  denyReason: string | null;
}) {
  const [open, setOpen] = useState(false);
  const [key] = useState(() => crypto.randomUUID());
  const [state, action] = useActionState(unlockDocument, idleState);
  return (
    <Dialog
      open={open}
      onOpenChange={setOpen}
      title="Unlock this document"
      description="Unlocking gives everyone in your organisation access to this copy for as long as Dalil holds it."
      trigger={
        <Button>
          <LockOpen size={15} aria-hidden /> Unlock
        </Button>
      }
    >
      <form action={action} className="space-y-5">
        <input type="hidden" name="id" value={id} />
        <input type="hidden" name="idempotencyKey" value={key} />
        <dl className="divide-rule border-rule divide-y rounded-md border">
          <div className="flex justify-between gap-4 px-4 py-3 text-sm">
            <dt className="text-ink-muted">Document</dt>
            <dd className="text-right font-medium">{title}</dd>
          </div>
          <div className="flex justify-between gap-4 px-4 py-3 text-sm">
            <dt className="text-ink-muted">Price</dt>
            <dd className="text-right">
              <span className="font-medium">{price}</span>
              {priceNote ? <span className="text-ink-muted block text-[0.8125rem]">{priceNote}</span> : null}
            </dd>
          </div>
        </dl>
        {!allowed ? (
          <p role="alert" className="border-danger/30 bg-danger-tint rounded-md border px-3 py-2 text-sm">
            {denyReason ?? 'Your organisation cannot unlock this document.'}
          </p>
        ) : null}
        <FormMessage state={state} />
        <div className="flex justify-end gap-2">
          <DialogClose asChild>
            <Button variant="ghost">Cancel</Button>
          </DialogClose>
          {allowed ? <SubmitButton pendingLabel="Unlocking…">Unlock for my organisation</SubmitButton> : null}
        </div>
      </form>
    </Dialog>
  );
}
