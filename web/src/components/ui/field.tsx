import { useId, type ComponentProps, type ReactNode } from 'react';
import { cn } from './cn';

export const inputClass =
  'block w-full rounded-md border border-rule-strong bg-card px-3 py-2 text-sm text-ink placeholder:text-ink-muted/70 transition-colors duration-150 hover:border-ink-muted focus-visible:border-brand focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-brand aria-[invalid=true]:border-danger disabled:opacity-60';

type FieldProps = {
  label: string;
  name: string;
  hint?: ReactNode;
  error?: string;
  optional?: boolean;
  className?: string;
  children: (props: {
    id: string;
    name: string;
    'aria-invalid'?: boolean;
    'aria-describedby'?: string;
  }) => ReactNode;
};

/** Label, control, hint and inline error, wired for screen readers. */
export function Field({ label, name, hint, error, optional, className, children }: FieldProps) {
  const id = useId();
  const hintId = hint ? `${id}-hint` : undefined;
  const errId = error ? `${id}-err` : undefined;
  const describedBy = [hintId, errId].filter(Boolean).join(' ') || undefined;
  return (
    <div className={cn('space-y-1.5', className)}>
      <label htmlFor={id} className="text-ink block text-sm font-medium">
        {label}
        {optional ? <span className="text-ink-muted ml-1.5 font-normal">(optional)</span> : null}
      </label>
      {children({ id, name, 'aria-invalid': error ? true : undefined, 'aria-describedby': describedBy })}
      {hint ? (
        <p id={hintId} className="text-ink-muted text-[0.8125rem]">
          {hint}
        </p>
      ) : null}
      {error ? (
        <p id={errId} className="text-danger text-[0.8125rem] font-medium">
          {error}
        </p>
      ) : null}
    </div>
  );
}

export function Input({ className, ...rest }: ComponentProps<'input'>) {
  return <input className={cn(inputClass, 'h-10', className)} {...rest} />;
}

export function Textarea({ className, ...rest }: ComponentProps<'textarea'>) {
  return <textarea className={cn(inputClass, 'min-h-24 leading-relaxed', className)} {...rest} />;
}

export function Select({ className, ...rest }: ComponentProps<'select'>) {
  return <select className={cn(inputClass, 'h-10 appearance-auto pr-8', className)} {...rest} />;
}
