import Link from 'next/link';
import { brand } from '@/config/brand';
import { Wordmark } from '@/components/ui/seal';

const cols = [
  {
    title: 'Product',
    links: [
      { href: '/how-it-works', label: 'How the record trail works' },
      { href: '/check', label: 'Check a document' },
      { href: '/security', label: 'Security and privacy' },
    ],
  },
  {
    title: 'Who it is for',
    links: [
      { href: '/for-advocates', label: 'Advocates and law firms' },
      { href: '/for-lenders', label: 'Lenders' },
      { href: '/request-access', label: 'Request access' },
    ],
  },
  {
    title: 'Legal',
    links: [
      { href: '/privacy', label: 'Privacy notice (draft)' },
      { href: '/terms', label: 'Terms of use (draft)' },
    ],
  },
];

export function SiteFooter() {
  return (
    <footer className="mt-24 border-t border-rule bg-card-2">
      <div className="mx-auto grid max-w-6xl gap-10 px-5 py-12 md:grid-cols-[1.4fr_repeat(3,1fr)] md:px-8">
        <div className="space-y-3">
          <Wordmark />
          <p className="max-w-xs text-sm leading-relaxed text-ink-muted">
            {brand.nameBengali} — a deed. Property records for {brand.region}, with a trail anyone can check.
          </p>
        </div>
        {cols.map((c) => (
          <nav key={c.title} aria-label={c.title} className="space-y-3">
            <p className="eyebrow">{c.title}</p>
            <ul className="space-y-2 text-sm">
              {c.links.map((l) => (
                <li key={l.href}>
                  <Link href={l.href} className="text-ink hover:text-brand hover:underline">
                    {l.label}
                  </Link>
                </li>
              ))}
            </ul>
          </nav>
        ))}
      </div>
      <div className="border-t border-rule">
        <p className="mx-auto max-w-6xl px-5 py-5 text-[0.8125rem] leading-relaxed text-ink-muted md:px-8">
          Dalil states what a source showed and when. It does not give title opinions and does not replace an
          advocate&apos;s search report.
        </p>
      </div>
    </footer>
  );
}
