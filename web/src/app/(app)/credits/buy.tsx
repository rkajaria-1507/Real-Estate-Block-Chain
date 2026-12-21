'use client';

import { useActionState, useState } from 'react';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { startPurchase } from './actions';

export function BuyPack({ orgId, code, label }: { orgId: string; code: string; label: string }) {
  // One key per mounted form: a double click or a retried request opens one order.
  const [key] = useState(() => crypto.randomUUID());
  const [state, action] = useActionState(startPurchase, idleState);
  return (
    <form action={action} className="space-y-2">
      <input type="hidden" name="orgId" value={orgId} />
      <input type="hidden" name="packCode" value={code} />
      <input type="hidden" name="idempotencyKey" value={key} />
      <FormMessage state={state} />
      <SubmitButton pendingLabel="Opening…">Buy {label}</SubmitButton>
    </form>
  );
}
