'use client';

import { Dialog } from 'radix-ui';
import { Menu, X } from 'lucide-react';
import Link from 'next/link';
import { useState } from 'react';
import { buttonClass } from '@/components/ui/button';

export function MobileNav({ items }: { items: { href: string; label: string }[] }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger
        className="inline-flex size-10 items-center justify-center rounded-md text-ink hover:bg-card lg:hidden"
        aria-label="Open menu"
      >
        <Menu size={20} aria-hidden />
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 z-40 bg-ink/30" />
        <Dialog.Content className="fixed inset-y-0 right-0 z-50 flex w-[min(22rem,90vw)] flex-col gap-6 border-l border-rule bg-paper p-6">
          <div className="flex items-center justify-between">
            <Dialog.Title className="font-display text-lg">Menu</Dialog.Title>
            <Dialog.Close className="inline-flex size-9 items-center justify-center rounded-md hover:bg-card" aria-label="Close menu">
              <X size={18} aria-hidden />
            </Dialog.Close>
          </div>
          <Dialog.Description className="sr-only">Site navigation</Dialog.Description>
          <nav aria-label="Mobile" className="flex flex-col">
            {items.map((n) => (
              <Link
                key={n.href}
                href={n.href}
                onClick={() => setOpen(false)}
                className="border-b border-rule py-3 text-base text-ink"
              >
                {n.label}
              </Link>
            ))}
          </nav>
          <div className="mt-auto flex flex-col gap-2">
            <Link href="/request-access" onClick={() => setOpen(false)} className={buttonClass('primary', 'lg')}>
              Request access
            </Link>
            <Link href="/sign-in" onClick={() => setOpen(false)} className={buttonClass('secondary', 'lg')}>
              Sign in
            </Link>
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
