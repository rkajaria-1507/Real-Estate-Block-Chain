'use client';

import { Tooltip } from 'radix-ui';
import { Check, Copy } from 'lucide-react';
import { useState } from 'react';
import { truncateMiddle } from '@/lib/format/hash';
import { cn } from './cn';

/**
 * A hash or long identifier: truncated in the middle, full value in a tooltip
 * and for screen readers, with a copy button.
 */
export function Hash({
  value,
  label = 'hash',
  head = 10,
  tail = 8,
  className,
  copy = true,
}: {
  value: string;
  label?: string;
  head?: number;
  tail?: number;
  className?: string;
  copy?: boolean;
}) {
  const [copied, setCopied] = useState(false);
  const short = truncateMiddle(value, head, tail);
  async function onCopy() {
    try {
      await navigator.clipboard.writeText(value);
      setCopied(true);
      setTimeout(() => setCopied(false), 1600);
    } catch {
      setCopied(false);
    }
  }
  return (
    <span className={cn('inline-flex max-w-full items-center gap-1 align-middle', className)}>
      <Tooltip.Provider delayDuration={250}>
        <Tooltip.Root>
          <Tooltip.Trigger asChild>
            <button
              type="button"
              onClick={copy ? onCopy : undefined}
              className="group inline-flex max-w-full items-center gap-1 rounded-sm bg-card-2 px-1 py-0.5 text-left hover:bg-brand-tint"
            >
              <span className="sr-only">{label}: </span>
              <code className="truncate font-mono text-[0.8125rem] text-ink">{short}</code>
              <span className="sr-only">{`, full value ${value}${copy ? '. Activate to copy.' : ''}`}</span>
              {copy ? (
                <span aria-hidden="true" className="text-ink-muted group-hover:text-brand">
                  {copied ? <Check size={13} /> : <Copy size={13} />}
                </span>
              ) : null}
            </button>
          </Tooltip.Trigger>
          <Tooltip.Portal>
            <Tooltip.Content
              side="top"
              sideOffset={6}
              className="z-50 max-w-[min(90vw,36rem)] rounded-md border border-rule bg-card px-2.5 py-1.5 font-mono text-xs break-all text-ink shadow-hair"
            >
              {value}
            </Tooltip.Content>
          </Tooltip.Portal>
        </Tooltip.Root>
      </Tooltip.Provider>
      <span aria-live="polite" className="sr-only">
        {copied ? 'Copied' : ''}
      </span>
    </span>
  );
}
