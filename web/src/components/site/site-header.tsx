import Link from 'next/link';
import { ButtonLink } from '@/components/ui/button';
import { Wordmark } from '@/components/ui/seal';
import { MobileNav } from './mobile-nav';

export const siteNav = [
  { href: '/how-it-works', label: 'How it works' },
  { href: '/check', label: 'Check a document' },
  { href: '/for-advocates', label: 'Advocates' },
  { href: '/for-lenders', label: 'Lenders' },
  { href: '/security', label: 'Security' },
];

export function SiteHeader() {
  return (
    <header className="border-rule bg-paper/95 border-b">
      <div className="mx-auto flex h-16 max-w-6xl items-center justify-between gap-6 px-5 md:px-8">
        <Link href="/" aria-label="Dalil home" className="rounded-sm">
          <Wordmark />
        </Link>
        <nav aria-label="Main" className="hidden items-center gap-1 lg:flex">
          {siteNav.map((n) => (
            <Link
              key={n.href}
              href={n.href}
              className="text-ink-muted hover:bg-card hover:text-ink rounded-md px-3 py-2 text-sm transition-colors"
            >
              {n.label}
            </Link>
          ))}
        </nav>
        <div className="hidden items-center gap-2 lg:flex">
          <ButtonLink href="/sign-in" variant="ghost" size="sm">
            Sign in
          </ButtonLink>
          <ButtonLink href="/request-access" size="sm">
            Request access
          </ButtonLink>
        </div>
        <MobileNav items={siteNav} />
      </div>
    </header>
  );
}
