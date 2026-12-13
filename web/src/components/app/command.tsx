'use client';

import { Dialog } from 'radix-ui';
import { Search } from 'lucide-react';
import { useRouter } from 'next/navigation';
import { useEffect, useId, useMemo, useRef, useState, useTransition } from 'react';
import { searchProperties, type PropertyHit } from '@/app/(app)/search-action';
import { cn } from '@/components/ui/cn';
import type { NavItem } from './nav';

type Option = { key: string; label: string; sub?: string; href: string; group: string };

export function CommandSearch({ nav }: { nav: NavItem[] }) {
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PropertyHit[]>([]);
  const [active, setActive] = useState(0);
  const [pending, start] = useTransition();
  const router = useRouter();
  const listId = useId();
  const timer = useRef<ReturnType<typeof setTimeout> | null>(null);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);

  function onChange(value: string) {
    setQ(value);
    setActive(0);
    if (timer.current) clearTimeout(timer.current);
    timer.current = setTimeout(() => start(async () => setHits(await searchProperties(value))), 180);
  }

  const options: Option[] = useMemo(() => {
    const needle = q.trim().toLowerCase();
    const pages = nav
      .filter((n) => !needle || n.label.toLowerCase().includes(needle))
      .map((n) => ({ key: n.href, label: n.label, href: n.href, group: 'Go to' }));
    const props = hits.map((h) => ({
      key: h.id,
      label: h.label,
      sub: [h.locality, h.identifier].filter(Boolean).join(' · '),
      href: `/properties/${h.id}`,
      group: 'Properties',
    }));
    const all = [...props, ...pages];
    if (needle) all.push({ key: 'all', label: `All properties matching “${q.trim()}”`, href: `/properties?q=${encodeURIComponent(q.trim())}`, group: 'Search' });
    return all;
  }, [q, hits, nav]);

  function go(o: Option | undefined) {
    if (!o) return;
    setOpen(false);
    setQ('');
    setHits([]);
    router.push(o.href);
  }

  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger className="flex h-9 w-full max-w-md items-center gap-2 rounded-md border border-rule bg-card px-3 text-sm text-ink-muted hover:border-rule-strong">
        <Search size={15} aria-hidden />
        <span className="flex-1 text-left">Search properties, khatian, dag, assessee no…</span>
        <kbd className="hidden rounded-sm border border-rule bg-card-2 px-1.5 font-mono text-[0.6875rem] sm:inline">⌘K</kbd>
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-ink/30" />
        <Dialog.Content className="fixed top-[12vh] left-1/2 z-50 w-[calc(100vw-2rem)] max-w-xl -translate-x-1/2 overflow-hidden rounded-lg border border-rule bg-card shadow-xl">
          <Dialog.Title className="sr-only">Search</Dialog.Title>
          <Dialog.Description className="sr-only">Search properties by name, address or identifier, or jump to a page.</Dialog.Description>
          <div className="flex items-center gap-2 border-b border-rule px-4">
            <Search size={16} aria-hidden className="text-ink-muted" />
            <input
              value={q}
              onChange={(e) => onChange(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'ArrowDown') {
                  e.preventDefault();
                  setActive((a) => Math.min(a + 1, options.length - 1));
                } else if (e.key === 'ArrowUp') {
                  e.preventDefault();
                  setActive((a) => Math.max(a - 1, 0));
                } else if (e.key === 'Enter') {
                  e.preventDefault();
                  go(options[active]);
                }
              }}
              role="combobox"
              aria-expanded="true"
              aria-controls={listId}
              aria-activedescendant={options[active] ? `${listId}-${active}` : undefined}
              aria-label="Search"
              placeholder="Type a name, address, dag or assessee number"
              className="h-12 flex-1 bg-transparent text-[0.9375rem] outline-none placeholder:text-ink-muted"
            />
            {pending ? <span className="text-xs text-ink-muted">Searching…</span> : null}
          </div>
          <ul id={listId} role="listbox" aria-label="Results" className="max-h-80 overflow-y-auto py-2">
            {options.length === 0 ? (
              <li className="px-4 py-6 text-center text-sm text-ink-muted">Nothing matches. Try a dag or assessee number.</li>
            ) : (
              options.map((o, i) => (
                <li
                  key={`${o.group}-${o.key}`}
                  id={`${listId}-${i}`}
                  role="option"
                  aria-selected={i === active}
                  onMouseEnter={() => setActive(i)}
                  onClick={() => go(o)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') go(o);
                  }}
                  className={cn('mx-2 flex cursor-pointer items-center justify-between gap-3 rounded-md px-3 py-2', i === active && 'bg-brand-tint')}
                >
                  <span className="min-w-0">
                    <span className="block truncate text-sm text-ink">{o.label}</span>
                    {o.sub ? <span className="block truncate font-mono text-[0.75rem] text-ink-muted">{o.sub}</span> : null}
                  </span>
                  <span className="shrink-0 text-[0.6875rem] text-ink-muted">{o.group}</span>
                </li>
              ))
            )}
          </ul>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
