import type { Metadata } from 'next';
import { DraftBanner, PageIntro, Ruled } from '@/components/site/prose';

export const metadata: Metadata = { title: 'Terms of use (draft)' };

export default function Terms() {
  return (
    <>
      <PageIntro eyebrow="Terms of use" title="The terms that govern use of Dalil.">
        <DraftBanner />
      </PageIntro>
      <div className="mx-auto max-w-6xl px-5 py-6 md:px-8">
        <Ruled label="Not a title opinion" title="What Dalil states">
          <p>
            Dalil records what a source showed and when. Nothing in Dalil is a title opinion, a search report
            or legal advice, and nothing in it states that a title is clear.
          </p>
        </Ruled>
        <Ruled label="Accounts" title="Invitation-only access">
          <p>
            Accounts are personal. Organisation admins are responsible for who they invite and for removing
            leavers.
          </p>
        </Ruled>
        <Ruled label="Lawful sources" title="What may be uploaded">
          <p>Upload only documents you are entitled to hold and share with Dalil for the purposes above.</p>
        </Ruled>
      </div>
    </>
  );
}
