'use client';

import { DropdownMenu } from 'radix-ui';
import Link from 'next/link';
import { useRef } from 'react';

export function UserMenu({
  name,
  email,
  canManageOrg,
}: {
  name: string;
  email: string | null;
  canManageOrg: boolean;
}) {
  const formRef = useRef<HTMLFormElement>(null);
  const initials = name
    .replace(/\(.*?\)/g, '')
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => w[0]?.toUpperCase())
    .join('');
  const item =
    'flex cursor-pointer items-center rounded-sm px-2.5 py-2 text-sm text-ink outline-none data-[highlighted]:bg-brand-tint';
  return (
    <>
      <form ref={formRef} action="/auth/sign-out" method="post" className="hidden" />
      <DropdownMenu.Root>
        <DropdownMenu.Trigger className="border-rule-strong bg-card text-ink hover:border-ink-muted inline-flex size-9 items-center justify-center rounded-full border font-mono text-xs font-medium">
          <span aria-hidden="true">{initials || '·'}</span>
          <span className="sr-only">Account menu for {name}</span>
        </DropdownMenu.Trigger>
        <DropdownMenu.Portal>
          <DropdownMenu.Content
            align="end"
            sideOffset={8}
            className="border-rule bg-card z-50 min-w-56 rounded-md border p-1 shadow-lg"
          >
            <div className="border-rule border-b px-2.5 pt-1.5 pb-2.5">
              <p className="text-ink text-sm font-medium">{name}</p>
              {email ? <p className="text-ink-muted truncate text-xs">{email}</p> : null}
            </div>
            <div className="py-1">
              <DropdownMenu.Item asChild className={item}>
                <Link href="/settings/account">Account and security</Link>
              </DropdownMenu.Item>
              {canManageOrg ? (
                <DropdownMenu.Item asChild className={item}>
                  <Link href="/settings/organisation">Organisation settings</Link>
                </DropdownMenu.Item>
              ) : null}
            </div>
            <DropdownMenu.Separator className="bg-rule my-1 h-px" />
            <DropdownMenu.Item className={item} onSelect={() => formRef.current?.requestSubmit()}>
              Sign out
            </DropdownMenu.Item>
          </DropdownMenu.Content>
        </DropdownMenu.Portal>
      </DropdownMenu.Root>
    </>
  );
}
