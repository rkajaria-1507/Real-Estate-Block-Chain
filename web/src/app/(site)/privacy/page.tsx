import type { Metadata } from 'next';
import { DraftBanner, PageIntro, Ruled } from '@/components/site/prose';

export const metadata: Metadata = { title: 'Privacy notice (draft)' };

export default function Privacy() {
  return (
    <>
      <PageIntro eyebrow="Privacy notice" title="How Dalil handles personal data.">
        <DraftBanner />
      </PageIntro>
      <div className="mx-auto max-w-6xl px-5 py-6 md:px-8">
        <Ruled label="Who we are" title="Data fiduciary">
          <p>
            Dalil processes personal data as a data fiduciary under the Digital Personal Data Protection Act,
            2023.
          </p>
        </Ruled>
        <Ruled label="What we collect" title="Account and record data">
          <p>
            For accounts: name, work email and organisation. For property records: the documents your
            organisation uploads or asks us to obtain, which may name owners, heirs and addresses. We do not
            collect Aadhaar.
          </p>
        </Ruled>
        <Ruled label="Why" title="Purposes">
          <p>
            To keep property records for the organisation that holds them, to show who accessed them, and to
            secure the service.
          </p>
        </Ruled>
        <Ruled label="Your rights" title="Access, correction and erasure">
          <p>
            You may ask for access, correction or erasure. Erasure removes personal data; the ledger keeps
            only fingerprints and ids, which identify no one. Write to privacy@dalil.app.
          </p>
        </Ruled>
      </div>
    </>
  );
}
