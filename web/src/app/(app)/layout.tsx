import Link from 'next/link';
import type { ReactNode } from 'react';
import { CommandSearch } from '@/components/app/command';
import { MobileRail } from '@/components/app/mobile-rail';
import { mainNav, staffNav, visible } from '@/components/app/nav';
import { NavList } from '@/components/app/rail';
import { UserMenu } from '@/components/app/user-menu';
import { Wordmark } from '@/components/ui/seal';
import { can, getMe } from '@/lib/api/me';
import { orgKindLabel, roleLabel } from '@/lib/format/text';

export default async function AppLayout({ children }: { children: ReactNode }) {
  const me = await getMe();
  const main = visible(mainNav, me);
  const staff = visible(staffNav, me);
  return (
    <div className="min-h-dvh lg:grid lg:grid-cols-[15rem_1fr]">
      <aside className="border-rule bg-card-2 sticky top-0 hidden h-dvh flex-col border-r px-5 py-5 lg:flex">
        <Link href="/desk" aria-label="Dalil desk" className="mb-8 inline-block rounded-sm">
          <Wordmark />
        </Link>
        <nav aria-label="App" className="flex-1 space-y-8 overflow-y-auto pl-3">
          <NavList items={main} label="Workspace" />
          {staff.length ? (
            <div className="space-y-2">
              <p className="eyebrow px-2.5">Dalil staff</p>
              <NavList items={staff} label="Staff" />
            </div>
          ) : null}
        </nav>
        <div className="border-rule text-ink-muted border-t pt-4 text-xs leading-relaxed">
          <p className="text-ink font-medium">{me.organisation.name}</p>
          <p>
            {orgKindLabel(me.organisation.kind)} · {roleLabel(me.role)}
          </p>
        </div>
      </aside>
      <div className="flex min-w-0 flex-col">
        <header className="border-rule bg-paper/95 sticky top-0 z-30 flex h-14 items-center gap-3 border-b px-4 backdrop-blur-[2px] md:px-6">
          <MobileRail main={main} staff={staff} org={me.organisation.name} />
          <div className="hidden min-w-0 items-center gap-2 text-sm md:flex">
            <span className="text-ink truncate font-medium" title={me.organisation.name}>
              {me.organisation.name}
            </span>
            {me.isStaff ? (
              <span className="border-seal/30 bg-seal-tint text-seal rounded-sm border px-1.5 py-0.5 text-[0.6875rem] font-medium">
                Staff
              </span>
            ) : null}
          </div>
          <div className="flex flex-1 justify-center">
            <CommandSearch nav={[...main, ...staff]} />
          </div>
          <UserMenu
            name={me.actor.displayName}
            email={me.actor.email ?? null}
            canManageOrg={can(me, 'org.members.manage')}
          />
        </header>
        <main id="main" className="mx-auto w-full max-w-6xl flex-1 px-4 py-8 md:px-8 md:py-10">
          {children}
        </main>
      </div>
    </div>
  );
}
