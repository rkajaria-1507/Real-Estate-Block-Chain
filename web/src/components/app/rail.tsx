'use client';

import Link from 'next/link';
import { usePathname } from 'next/navigation';
import {
  BookOpenCheck,
  Coins,
  ClipboardCheck,
  FileStack,
  Home,
  Inbox,
  Landmark,
  MapPinned,
  SearchCheck,
  Upload,
  UserPlus,
  type LucideIcon,
} from 'lucide-react';
import { cn } from '@/components/ui/cn';
import type { IconName, NavItem } from './nav';

const icons: Record<IconName, LucideIcon> = {
  desk: Home,
  properties: MapPinned,
  documents: FileStack,
  uploads: Upload,
  requests: SearchCheck,
  review: ClipboardCheck,
  sourcing: Inbox,
  ledger: BookOpenCheck,
  organisations: Landmark,
  access: UserPlus,
  credits: Coins,
};

export function NavList({
  items,
  label,
  onNavigate,
}: {
  items: NavItem[];
  label: string;
  onNavigate?: () => void;
}) {
  const pathname = usePathname();
  if (!items.length) return null;
  return (
    <ul aria-label={label} className="space-y-0.5">
      {items.map((it) => {
        const Icon = icons[it.icon];
        const active = pathname === it.href || pathname.startsWith(`${it.href}/`);
        return (
          <li key={it.href}>
            <Link
              href={it.href}
              onClick={onNavigate}
              aria-current={active ? 'page' : undefined}
              className={cn(
                'relative flex items-center gap-2.5 rounded-md px-2.5 py-2 text-sm transition-colors duration-150',
                active
                  ? 'bg-card text-ink shadow-hair font-medium'
                  : 'text-ink-muted hover:bg-card/70 hover:text-ink',
              )}
            >
              {active ? (
                <span aria-hidden className="bg-seal absolute top-2 bottom-2 -left-3 w-0.5 rounded-full" />
              ) : null}
              <Icon size={16} aria-hidden strokeWidth={1.75} />
              {it.label}
            </Link>
          </li>
        );
      })}
    </ul>
  );
}
