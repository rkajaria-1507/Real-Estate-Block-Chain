import type { ReactNode } from 'react';

export function PageIntro({
  eyebrow,
  title,
  children,
}: {
  eyebrow: string;
  title: ReactNode;
  children?: ReactNode;
}) {
  return (
    <section className="border-rule border-b">
      <div className="mx-auto max-w-6xl space-y-5 px-5 py-14 md:px-8 md:py-20">
        <p className="eyebrow">{eyebrow}</p>
        <h1 className="font-display max-w-3xl text-[2.4rem] leading-[1.06] font-medium tracking-tight sm:text-[3rem]">
          {title}
        </h1>
        {children ? (
          <div className="text-ink-muted max-w-2xl text-[1.0625rem] leading-relaxed">{children}</div>
        ) : null}
      </div>
    </section>
  );
}

/** A two-column "register" section: label in the margin, prose on the page. */
export function Ruled({
  label,
  title,
  children,
  id,
}: {
  label: string;
  title: string;
  children: ReactNode;
  id?: string;
}) {
  return (
    <section id={id} className="border-rule grid gap-4 border-t py-10 md:grid-cols-[13rem_1fr] md:gap-10">
      <p className="eyebrow pt-1.5">{label}</p>
      <div className="max-w-2xl space-y-4">
        <h2 className="font-display text-2xl font-medium">{title}</h2>
        <div className="text-ink-muted [&_strong]:text-ink space-y-4 text-[0.9875rem] leading-relaxed [&_strong]:font-medium">
          {children}
        </div>
      </div>
    </section>
  );
}

export function DraftBanner() {
  return (
    <div role="note" className="border-amber/30 bg-amber-tint text-ink rounded-md border px-4 py-3 text-sm">
      <strong className="font-medium">Draft — pending counsel review.</strong> This text is a working draft
      and is not yet in force. It will be replaced before any customer data is processed.
    </div>
  );
}
