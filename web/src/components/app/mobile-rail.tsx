'use client';

import { Dialog } from 'radix-ui';
import { Menu, X } from 'lucide-react';
import { useState } from 'react';
import { Wordmark } from '@/components/ui/seal';
import { NavList } from './rail';
import type { NavItem } from './nav';

export function MobileRail({ main, staff, org }: { main: NavItem[]; staff: NavItem[]; org: string }) {
  const [open, setOpen] = useState(false);
  return (
    <Dialog.Root open={open} onOpenChange={setOpen}>
      <Dialog.Trigger
        className="hover:bg-card inline-flex size-9 items-center justify-center rounded-md lg:hidden"
        aria-label="Open navigation"
      >
        <Menu size={19} aria-hidden />
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className="bg-ink/30 fixed inset-0 z-40" />
        <Dialog.Content className="border-rule bg-paper fixed inset-y-0 left-0 z-50 flex w-72 flex-col gap-6 border-r p-5">
          <div className="flex items-center justify-between">
            <Wordmark />
            <Dialog.Close
              className="hover:bg-card inline-flex size-9 items-center justify-center rounded-md"
              aria-label="Close navigation"
            >
              <X size={18} aria-hidden />
            </Dialog.Close>
          </div>
          <Dialog.Title className="sr-only">Navigation</Dialog.Title>
          <Dialog.Description className="sr-only">{org}</Dialog.Description>
          <nav aria-label="App" className="space-y-6 pl-3">
            <NavList items={main} label="Workspace" onNavigate={() => setOpen(false)} />
            {staff.length ? (
              <div className="space-y-2">
                <p className="eyebrow px-2.5">Dalil staff</p>
                <NavList items={staff} label="Staff" onNavigate={() => setOpen(false)} />
              </div>
            ) : null}
          </nav>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
