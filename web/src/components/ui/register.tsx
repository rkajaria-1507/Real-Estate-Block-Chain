import type { ReactNode } from 'react';
import { cn } from './cn';

/**
 * A register: entries in date order with the date in the left margin, like
 * a page of a deed register. Used for document timelines and status history.
 */
export function Register({ children, className, label }: { children: ReactNode; className?: string; label: string }) {
  return (
    <ol aria-label={label} className={cn('relative', className)}>
      {children}
    </ol>
  );
}

export function RegisterEntry({
  margin,
  marginSub,
  children,
  marker = 'dot',
}: {
  margin: ReactNode;
  marginSub?: ReactNode;
  children: ReactNode;
  marker?: 'dot' | 'seal' | 'hollow';
}) {
  return (
    <li className="grid grid-cols-[5.5rem_1fr] gap-x-4 sm:grid-cols-[7.5rem_1fr] sm:gap-x-6">
      <div className="pt-4 text-right">
        <div className="font-mono text-[0.75rem] leading-tight text-ink tabular">{margin}</div>
        {marginSub ? <div className="mt-0.5 font-mono text-[0.6875rem] text-ink-muted">{marginSub}</div> : null}
      </div>
      <div className="relative border-l border-seal/40 pb-1 pl-5 sm:pl-6">
        <span
          aria-hidden="true"
          className={cn(
            'absolute top-[1.15rem] -left-[5px] size-[9px] rounded-full',
            marker === 'seal' && 'bg-seal ring-2 ring-paper',
            marker === 'dot' && 'bg-ink-muted ring-2 ring-paper',
            marker === 'hollow' && 'border border-ink-muted bg-paper',
          )}
        />
        <div className="border-b border-rule py-3.5">{children}</div>
      </div>
    </li>
  );
}
