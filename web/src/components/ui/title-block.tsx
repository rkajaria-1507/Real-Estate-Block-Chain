import type { ReactNode } from 'react';
import { cn } from './cn';

export type TitlePart = { label: string; value: ReactNode };

/**
 * A property's identity the way the registers write it:
 * Mouza · JL No · Khatian · Dag for land, Ward · Holding · Premises for a flat.
 */
export function TitleBlock({
  parts,
  className,
  compact,
  vertical,
}: {
  parts: TitlePart[];
  className?: string;
  compact?: boolean;
  vertical?: boolean;
}) {
  if (!parts.length) return null;
  return (
    <dl
      className={cn(
        'border-rule bg-card-2 overflow-x-auto rounded-md border font-mono',
        vertical ? 'grid w-full' : 'inline-grid auto-cols-max grid-flow-col',
        compact ? 'text-[0.75rem]' : 'text-[0.8125rem]',
        className,
      )}
    >
      {parts.map((p, i) => (
        <div
          key={i}
          className={cn(
            'border-rule px-3',
            compact ? 'py-1' : 'py-1.5',
            i > 0 && (vertical ? 'border-t' : 'border-l'),
          )}
        >
          <dt className="text-ink-muted text-[0.625rem] tracking-[0.1em] uppercase">{p.label}</dt>
          <dd className="text-ink tabular">{p.value}</dd>
        </div>
      ))}
    </dl>
  );
}
