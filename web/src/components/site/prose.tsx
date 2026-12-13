import type { ReactNode } from 'react';

export function PageIntro({ eyebrow, title, children }: { eyebrow: string; title: ReactNode; children?: ReactNode }) {
  return (
    <section className="border-b border-rule">
      <div className="mx-auto max-w-6xl space-y-5 px-5 py-14 md:px-8 md:py-20">
        <p className="eyebrow">{eyebrow}</p>
        <h1 className="max-w-3xl font-display text-[2.4rem] leading-[1.06] font-medium tracking-tight sm:text-[3rem]">
          {title}
        </h1>
        {children ? <div className="max-w-2xl text-[1.0625rem] leading-relaxed text-ink-muted">{children}</div> : null}
      </div>
    </section>
  );
}

/** A two-column "register" section: label in the margin, prose on the page. */
export function Ruled({ label, title, children, id }: { label: string; title: string; children: ReactNode; id?: string }) {
  return (
    <section id={id} className="grid gap-4 border-t border-rule py-10 md:grid-cols-[13rem_1fr] md:gap-10">
      <p className="eyebrow pt-1.5">{label}</p>
      <div className="max-w-2xl space-y-4">
        <h2 className="font-display text-2xl font-medium">{title}</h2>
        <div className="space-y-4 text-[0.9875rem] leading-relaxed text-ink-muted [&_strong]:font-medium [&_strong]:text-ink">
          {children}
        </div>
      </div>
    </section>
  );
}

export function DraftBanner() {
  return (
    <div role="note" className="rounded-md border border-amber/30 bg-amber-tint px-4 py-3 text-sm text-ink">
      <strong className="font-medium">Draft — pending counsel review.</strong> This text is a working draft and is not yet
      in force. It will be replaced before any customer data is processed.
    </div>
  );
}
