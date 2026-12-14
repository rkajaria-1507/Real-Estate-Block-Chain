import type { Metadata } from 'next';
import { ButtonLink } from '@/components/ui/button';
import { PageIntro, Ruled } from '@/components/site/prose';

export const metadata: Metadata = { title: 'For lenders' };

export default function ForLenders() {
  return (
    <>
      <PageIntro eyebrow="For lenders" title="The legal file behind a mortgage, kept exactly as it was.">
        Home loans and loans against property in West Bengal rest on a stack of papers: the chain of deeds,
        the record of rights, KMC or NKDA mutation, and your CERSAI search. Dalil keeps that stack with dates
        and fingerprints, so the file your credit team sanctioned is the file you can produce later.
      </PageIntro>
      <div className="mx-auto max-w-6xl px-5 py-6 md:px-8">
        <Ruled label="The problem" title="Files drift between sanction and dispute.">
          <p>
            Copies get re-scanned, pages are replaced, and a newer khatian appears after disbursement. When a
            dispute reaches DRT or a civil court years later, it is hard to show what the panel advocate
            actually relied on and when.
          </p>
        </Ruled>
        <Ruled label="What you get" title="A register per property, with freshness flags.">
          <p>
            Each property has a register of documents with the date each source showed it. When a newer copy
            of the same record exists, the document is flagged with the number of updates waiting, so a stale
            khatian is visible before you rely on it.
          </p>
          <p>
            Every document carries a proof that it was recorded unchanged by a witnessed time. Your auditors
            and your advocates can check that proof without logging in to Dalil.
          </p>
        </Ruled>
        <Ruled label="Wording" title="We never tell you a title is clear.">
          <p>
            Our records say &ldquo;matched source X on date Y&rdquo; or &ldquo;not found in source X as of
            date Y&rdquo;. The opinion on title stays with your panel advocate, where your policy already puts
            it.
          </p>
        </Ruled>
        <Ruled label="Getting started" title="A pilot on live files.">
          <p>
            During launch we work with a small number of lenders and their panel advocates on a set of real
            properties. Nothing is charged during the pilot.
          </p>
          <ButtonLink href="/request-access?segment=lender">Request access for your team</ButtonLink>
        </Ruled>
      </div>
    </>
  );
}
