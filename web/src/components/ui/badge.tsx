import type { ReactNode } from 'react';
import { cn } from './cn';

export type Tone = 'neutral' | 'brand' | 'amber' | 'success' | 'danger' | 'seal' | 'outline';

const tones: Record<Tone, string> = {
  neutral: 'bg-card-2 text-ink-muted border-rule',
  brand: 'bg-brand-tint text-brand border-brand/20',
  amber: 'bg-amber-tint text-amber border-amber/25',
  success: 'bg-success-tint text-success border-success/25',
  danger: 'bg-danger-tint text-danger border-danger/25',
  seal: 'bg-seal-tint text-seal border-seal/25',
  outline: 'bg-transparent text-ink border-rule-strong',
};

export function Badge({
  tone = 'neutral',
  children,
  className,
}: {
  tone?: Tone;
  children: ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1 rounded-sm border px-1.5 py-0.5 text-[0.75rem] leading-none font-medium whitespace-nowrap',
        tones[tone],
        className,
      )}
    >
      {children}
    </span>
  );
}
