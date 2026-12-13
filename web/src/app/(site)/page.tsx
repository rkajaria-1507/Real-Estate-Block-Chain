import Link from 'next/link';
import { ButtonLink } from '@/components/ui/button';
import { RegisterSpecimen } from '@/components/site/specimen';
import { Trail } from '@/components/site/trail';
import { brand } from '@/config/brand';

const audiences = [
  {
    who: 'Advocates',
    line: 'Title search files that hold their shape.',
    body: 'Keep every certified copy, khatian and mutation record for a matter in one register, each with the date the source showed it. When a client asks what you relied on, you can show the exact file and when it was recorded.',
    href: '/for-advocates',
  },
  {
    who: 'Lenders',
    line: 'Know what the file looked like on sanction day.',
    body: 'Legal teams see the same documents the panel advocate saw, flagged when a newer copy of a record exists. Months later, the fingerprint and its witnesses show nothing in the file was swapped.',
    href: '/for-lenders',
  },
  {
    who: 'Owners',
    line: 'Your papers, kept and easy to hand over.',
    body: 'Upload your deed, porcha or KMC mutation once. Our team reviews it, and you can share the same recorded copy with a buyer’s advocate or a bank instead of photocopies.',
    href: '/request-access',
  },
  {
    who: 'Government',
    line: 'A trail that sits beside the registers.',
    body: 'Dalil never replaces a register. It can point to NIC and departmental records by reference and keeps a public, checkable history of what was obtained and when.',
    href: '/how-it-works',
  },
];

const never = [
  {
    title: 'No Aadhaar',
    body: 'We never ask for, store or process Aadhaar numbers. PAN, where a lender needs it, is kept only as a keyed hash.',
  },
  {
    title: 'No pass or fail on title',
    body: 'Indian title is presumptive. We say “matched source X on date Y” or “not found as of date”, never that a title is clear or safe. That judgement stays with your advocate.',
  },
  {
    title: 'Nothing personal on chain',
    body: 'Only checkpoint fingerprints leave our systems. Names, addresses, documents and even per-document hashes are never written to a blockchain.',
  },
  {
    title: 'No sharing your uploads',
    body: 'What your organisation uploads is visible to your organisation and our reviewers only. Every view and download is logged.',
  },
];

export default function HomePage() {
  return (
    <>
      <section className="border-rule border-b">
        <div className="mx-auto grid max-w-6xl items-center gap-12 px-5 py-16 md:px-8 md:py-24 lg:grid-cols-[1.1fr_1fr]">
          <div className="space-y-7">
            <p className="eyebrow">Property records · {brand.region}</p>
            <h1 className="font-display text-[2.6rem] leading-[1.04] font-medium tracking-tight sm:text-[3.4rem]">
              Every property document, with a record of where it came from and proof it has not changed.
            </h1>
            <p className="text-ink-muted max-w-xl text-[1.0625rem] leading-relaxed">
              Dalil keeps the deeds, khatians and mutation records behind a Kolkata flat or a rural plot in
              one register. Each one is fingerprinted the moment it arrives and witnessed outside our systems,
              so anyone can later check it is the same file.
            </p>
            <div className="flex flex-wrap gap-3">
              <ButtonLink href="/request-access" size="lg">
                Request access
              </ButtonLink>
              <ButtonLink href="/check" size="lg" variant="secondary">
                Check a document
              </ButtonLink>
            </div>
            <p className="text-ink-muted text-[0.8125rem]">
              Invitation only during launch. Law firms and lenders in West Bengal first.
            </p>
          </div>
          <RegisterSpecimen />
        </div>
      </section>

      <section className="mx-auto max-w-6xl space-y-10 px-5 py-20 md:px-8" aria-labelledby="trail-title">
        <div className="grid gap-6 md:grid-cols-[1fr_1.3fr] md:items-end">
          <div className="space-y-3">
            <p className="eyebrow">The record trail</p>
            <h2 id="trail-title" className="font-display text-3xl font-medium sm:text-4xl">
              Three steps between a file and a proof.
            </h2>
          </div>
          <p className="text-ink-muted md:pb-1">
            None of this asks you to trust us. The proof for a document can be checked with free tools and a
            public blockchain explorer, even if Dalil disappeared tomorrow.{' '}
            <Link href="/how-it-works" className="text-brand underline underline-offset-4">
              How it works, in detail
            </Link>
          </p>
        </div>
        <Trail />
      </section>

      <section className="border-rule bg-card-2 border-y" aria-labelledby="who-title">
        <div className="mx-auto max-w-6xl space-y-10 px-5 py-20 md:px-8">
          <div className="space-y-3">
            <p className="eyebrow">Who it is for</p>
            <h2 id="who-title" className="font-display text-3xl font-medium sm:text-4xl">
              Built with the people who read these papers for a living.
            </h2>
          </div>
          <div className="grid gap-x-10 gap-y-12 md:grid-cols-2">
            {audiences.map((a) => (
              <article key={a.who} className="border-ink/80 grid grid-cols-[6.5rem_1fr] gap-5 border-t pt-5">
                <h3 className="text-ink-muted font-mono text-xs tracking-[0.12em] uppercase">{a.who}</h3>
                <div className="space-y-2">
                  <p className="font-display text-xl leading-snug">{a.line}</p>
                  <p className="text-ink-muted text-[0.9375rem] leading-relaxed">{a.body}</p>
                  <Link
                    href={a.href}
                    className="text-brand inline-block pt-1 text-sm font-medium hover:underline"
                  >
                    Read more <span aria-hidden>→</span>
                  </Link>
                </div>
              </article>
            ))}
          </div>
        </div>
      </section>

      <section className="mx-auto max-w-6xl space-y-10 px-5 py-20 md:px-8" aria-labelledby="never-title">
        <div className="max-w-2xl space-y-3">
          <p className="eyebrow">What we never do</p>
          <h2 id="never-title" className="font-display text-3xl font-medium sm:text-4xl">
            Rules we wrote down before we wrote code.
          </h2>
        </div>
        <ul className="border-rule bg-rule grid gap-px overflow-hidden rounded-lg border sm:grid-cols-2 lg:grid-cols-4">
          {never.map((n) => (
            <li key={n.title} className="bg-card space-y-2 p-6">
              <h3 className="font-display text-lg font-medium">{n.title}</h3>
              <p className="text-ink-muted text-sm leading-relaxed">{n.body}</p>
            </li>
          ))}
        </ul>
      </section>

      <section className="mx-auto max-w-6xl px-5 md:px-8" aria-labelledby="cta-title">
        <div className="border-brand/20 bg-brand-tint grid gap-6 rounded-lg border p-8 md:grid-cols-[1fr_auto] md:items-center md:p-10">
          <div className="space-y-2">
            <h2 id="cta-title" className="font-display text-2xl font-medium">
              Holding a document someone says came from Dalil?
            </h2>
            <p className="text-ink-muted">
              Drop it on the check page. It is fingerprinted in your browser; the file never leaves your
              device.
            </p>
          </div>
          <ButtonLink href="/check" size="lg">
            Check a document
          </ButtonLink>
        </div>
      </section>
    </>
  );
}
