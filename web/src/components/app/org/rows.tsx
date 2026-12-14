'use client';

import { useActionState } from 'react';
import { Select } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { roleLabel } from '@/lib/format/text';
import { changeRole, deactivateMember, revokeInvitation } from './actions';

export function RoleForm({
  orgId,
  actorId,
  role,
  roles,
}: {
  orgId: string;
  actorId: string;
  role: string;
  roles: string[];
}) {
  const [state, action] = useActionState(changeRole, idleState);
  return (
    <form action={action} className="grid grid-cols-[auto_auto] items-center gap-2">
      <input type="hidden" name="orgId" value={orgId} />
      <input type="hidden" name="actorId" value={actorId} />
      <label className="sr-only" htmlFor={`role-${actorId}`}>
        Role
      </label>
      <Select id={`role-${actorId}`} name="role" defaultValue={role} className="h-8 w-40 text-[0.8125rem]">
        {roles.map((r) => (
          <option key={r} value={r}>
            {roleLabel(r)}
          </option>
        ))}
      </Select>
      <SubmitButton variant="ghost" size="sm" pendingLabel="Saving…">
        Save
      </SubmitButton>
      <FormMessage state={state} className="col-span-2" />
    </form>
  );
}

export function DeactivateForm({ orgId, actorId, name }: { orgId: string; actorId: string; name: string }) {
  const [state, action] = useActionState(deactivateMember, idleState);
  return (
    <form
      action={action}
      onSubmit={(e) => {
        if (!window.confirm(`Remove ${name}'s access? They lose access on their next request.`))
          e.preventDefault();
      }}
    >
      <input type="hidden" name="orgId" value={orgId} />
      <input type="hidden" name="actorId" value={actorId} />
      <SubmitButton variant="danger" size="sm" pendingLabel="Removing…">
        Remove access
      </SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}

export function RevokeForm({ orgId, invitationId }: { orgId: string; invitationId: string }) {
  const [state, action] = useActionState(revokeInvitation, idleState);
  return (
    <form action={action}>
      <input type="hidden" name="orgId" value={orgId} />
      <input type="hidden" name="invitationId" value={invitationId} />
      <SubmitButton variant="ghost" size="sm" pendingLabel="Withdrawing…">
        Withdraw
      </SubmitButton>
      <FormMessage state={state} />
    </form>
  );
}
