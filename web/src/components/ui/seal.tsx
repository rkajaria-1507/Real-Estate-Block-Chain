import { brand } from '@/config/brand';
import { cn } from './cn';

/**
 * The seal: a vermilion ring stamp. Shown only where a signed checkpoint
 * covering the record has been confirmed by a witness. Decorative unless a
 * label is given.
 */
export function Seal({
  size = 40,
  label,
  className,
  muted = false,
}: {
  size?: number;
  label?: string;
  className?: string;
  muted?: boolean;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 48 48"
      className={cn(muted ? 'text-ink-muted/50' : 'text-seal', 'shrink-0', className)}
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
    >
      <circle cx="24" cy="24" r="22" fill="none" stroke="currentColor" strokeWidth="1.5" />
      <circle
        cx="24"
        cy="24"
        r="18.5"
        fill="none"
        stroke="currentColor"
        strokeWidth="0.75"
        strokeDasharray="1.2 2.2"
      />
      <circle cx="24" cy="24" r="14" fill="none" stroke="currentColor" strokeWidth="1.25" />
      <path
        d="M17.5 24.5l4.2 4.2 8.8-9.4"
        fill="none"
        stroke="currentColor"
        strokeWidth="2"
        strokeLinecap="round"
        strokeLinejoin="round"
        opacity={muted ? 0 : 1}
      />
      {muted ? <circle cx="24" cy="24" r="2" fill="currentColor" /> : null}
    </svg>
  );
}

/** The wordmark: a small seal and the name in the display serif. */
export function Wordmark({ className }: { className?: string }) {
  return (
    <span className={cn('inline-flex items-center gap-2', className)}>
      <Seal size={22} />
      <span className="font-display text-ink text-[1.35rem] leading-none font-semibold tracking-tight">
        {brand.name}
      </span>
    </span>
  );
}
