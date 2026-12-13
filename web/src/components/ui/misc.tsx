import type { ReactNode } from 'react';
import { cn } from './cn';

export function PageHeader({
  eyebrow,
  title,
  description,
  actions,
  className,
}: {
  eyebrow?: ReactNode;
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  className?: string;
}) {
  return (
    <header
      className={cn(
        'border-rule flex flex-col gap-4 border-b pb-6 md:flex-row md:items-end md:justify-between',
        className,
      )}
    >
      <div className="min-w-0 space-y-2">
        {eyebrow ? <p className="eyebrow">{eyebrow}</p> : null}
        <h1 className="font-display text-ink text-[2rem] leading-[1.1] font-medium md:text-[2.25rem]">
          {title}
        </h1>
        {description ? (
          <div className="text-ink-muted max-w-2xl text-[0.9375rem] leading-relaxed">{description}</div>
        ) : null}
      </div>
      {actions ? <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div> : null}
    </header>
  );
}

export function Section({
  title,
  description,
  actions,
  children,
  className,
  id,
}: {
  title: ReactNode;
  description?: ReactNode;
  actions?: ReactNode;
  children: ReactNode;
  className?: string;
  id?: string;
}) {
  const headingId = id ? `${id}-title` : undefined;
  return (
    <section aria-labelledby={headingId} className={cn('space-y-4', className)} id={id}>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="space-y-1">
          <h2 id={headingId} className="font-display text-ink text-xl font-medium">
            {title}
          </h2>
          {description ? <p className="text-ink-muted text-sm">{description}</p> : null}
        </div>
        {actions ? <div className="flex items-center gap-2">{actions}</div> : null}
      </div>
      {children}
    </section>
  );
}

export function Card({ children, className }: { children: ReactNode; className?: string }) {
  return <div className={cn('border-rule bg-card shadow-hair rounded-lg border', className)}>{children}</div>;
}

/** Empty list: say what this place is for and give one real next step. */
export function EmptyState({
  title,
  children,
  action,
  className,
}: {
  title: string;
  children?: ReactNode;
  action?: ReactNode;
  className?: string;
}) {
  return (
    <div
      className={cn(
        'border-rule-strong bg-card-2 rounded-lg border border-dashed px-6 py-10 text-center',
        className,
      )}
    >
      <p className="font-display text-ink text-lg">{title}</p>
      {children ? (
        <div className="text-ink-muted mx-auto mt-2 max-w-md text-sm leading-relaxed">{children}</div>
      ) : null}
      {action ? <div className="mt-5 flex justify-center gap-2">{action}</div> : null}
    </div>
  );
}

export function Skeleton({ className }: { className?: string }) {
  return (
    <div
      aria-hidden="true"
      className={cn('bg-rule/70 animate-[skeleton-pulse_1.6s_ease-in-out_infinite] rounded-md', className)}
    />
  );
}

/** Labelled values in a register-like two-column list. */
export function DataList({
  items,
  className,
  narrow,
}: {
  items: { label: ReactNode; value: ReactNode; key?: string }[];
  className?: string;
  narrow?: boolean;
}) {
  return (
    <dl className={cn('divide-rule divide-y', className)}>
      {items.map((it, i) => (
        <div
          key={it.key ?? i}
          className={cn(
            'grid gap-1 py-2.5',
            narrow ? 'grid-cols-[6rem_1fr] gap-3' : 'sm:grid-cols-[11rem_1fr] sm:gap-4',
          )}
        >
          <dt className="text-ink-muted text-[0.8125rem]">{it.label}</dt>
          <dd className="text-ink min-w-0 text-sm">{it.value}</dd>
        </div>
      ))}
    </dl>
  );
}

export function Notice({
  tone = 'neutral',
  title,
  children,
  className,
  role,
}: {
  tone?: 'neutral' | 'brand' | 'amber' | 'danger' | 'success';
  title?: ReactNode;
  children?: ReactNode;
  className?: string;
  role?: 'status' | 'alert';
}) {
  const t = {
    neutral: 'border-rule bg-card-2',
    brand: 'border-brand/25 bg-brand-tint',
    amber: 'border-amber/30 bg-amber-tint',
    danger: 'border-danger/30 bg-danger-tint',
    success: 'border-success/30 bg-success-tint',
  }[tone];
  return (
    <div
      role={role}
      className={cn('text-ink rounded-md border px-4 py-3 text-sm leading-relaxed', t, className)}
    >
      {title ? <p className="font-medium">{title}</p> : null}
      {children ? <div className={cn(title ? 'mt-1' : '', 'text-ink')}>{children}</div> : null}
    </div>
  );
}
