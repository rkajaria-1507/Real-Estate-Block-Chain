import Link from 'next/link';
import type { ReactNode } from 'react';
import { Wordmark } from '@/components/ui/seal';

export default function AuthLayout({ children }: { children: ReactNode }) {
  return (
    <div className="grid min-h-dvh lg:grid-cols-[minmax(0,1fr)_28rem]">
      <div className="flex flex-col">
        <header className="px-6 py-5 md:px-10">
          <Link href="/" aria-label="Dalil home" className="inline-block rounded-sm">
            <Wordmark />
          </Link>
        </header>
        <main
          id="main"
          className="flex flex-1 items-start justify-center px-5 pt-6 pb-16 md:items-center md:pt-0"
        >
          <div className="w-full max-w-[26rem]">{children}</div>
        </main>
      </div>
      <aside className="ruled border-rule bg-card-2 hidden border-l lg:flex lg:flex-col lg:justify-end lg:p-10">
        <blockquote className="bg-card-2/90 space-y-4 py-2">
          <p className="font-display text-ink text-2xl leading-snug">
            “Matched source X on date Y.” Nothing more, nothing less.
          </p>
          <p className="text-ink-muted text-sm leading-relaxed">
            Dalil records what each source showed and when, and leaves the opinion on title to the advocate.
          </p>
        </blockquote>
      </aside>
    </div>
  );
}
