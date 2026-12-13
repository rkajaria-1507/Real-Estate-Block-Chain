'use client';

import { useFormStatus } from 'react-dom';
import type { ReactNode } from 'react';
import { Button } from './button';
import { cn } from './cn';

export function SubmitButton({
  children,
  pendingLabel,
  variant = 'primary',
  size = 'md',
  className,
  name,
  value,
}: {
  children: ReactNode;
  pendingLabel?: string;
  variant?: 'primary' | 'secondary' | 'danger' | 'ghost';
  size?: 'sm' | 'md' | 'lg';
  className?: string;
  name?: string;
  value?: string;
}) {
  const { pending } = useFormStatus();
  return (
    <Button
      type="submit"
      variant={variant}
      size={size}
      className={className}
      disabled={pending}
      aria-disabled={pending}
      name={name}
      value={value}
    >
      {pending ? (
        <>
          <span
            aria-hidden="true"
            className="size-3.5 animate-spin rounded-full border-2 border-current border-r-transparent"
          />
          {pendingLabel ?? 'Working…'}
        </>
      ) : (
        children
      )}
    </Button>
  );
}

/** Form-level status, announced to screen readers. */
export function FormMessage({
  state,
  className,
}: {
  state: { ok: boolean; message?: string };
  className?: string;
}) {
  return (
    <div aria-live="polite" role="status" className={state.message ? className : 'sr-only'}>
      {state.message ? (
        <p
          className={cn(
            'rounded-md border px-3 py-2 text-sm',
            state.ok
              ? 'border-success/30 bg-success-tint text-ink'
              : 'border-danger/30 bg-danger-tint text-ink',
          )}
        >
          {state.message}
        </p>
      ) : null}
    </div>
  );
}
