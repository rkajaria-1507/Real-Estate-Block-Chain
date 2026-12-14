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
        className="text-ink hover:bg-card inline-flex size-10 items-center justify-center rounded-md lg:hidden"
        aria-label="Open menu"
      >
        <Menu size={20} aria-hidden />
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="bg-ink/30 fixed inset-0 z-40" />
        <Dialog.Content className="border-rule bg-paper fixed inset-y-0 right-0 z-50 flex w-[min(22rem,90vw)] flex-col gap-6 border-l p-6">
          <div className="flex items-center justify-between">
            <Dialog.Title className="font-display text-lg">Menu</Dialog.Title>
            <Dialog.Close
              className="hover:bg-card inline-flex size-9 items-center justify-center rounded-md"
              aria-label="Close menu"
            >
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
                className="border-rule text-ink border-b py-3 text-base"
              >
                {n.label}
              </Link>
            ))}
          </nav>
          <div className="mt-auto flex flex-col gap-2">
            <Link
              href="/request-access"
              onClick={() => setOpen(false)}
              className={buttonClass('primary', 'lg')}
            >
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
