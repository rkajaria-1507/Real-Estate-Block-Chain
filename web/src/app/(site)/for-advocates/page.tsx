import type { Metadata } from 'next';
import { ButtonLink } from '@/components/ui/button';
import { PageIntro, Ruled } from '@/components/site/prose';

export const metadata: Metadata = { title: 'For advocates' };

export default function ForAdvocates() {
  return (
    <>
      <PageIntro eyebrow="For advocates and law firms" title="Your search file, recorded as you build it.">
        A title search in Bengal means certified copies from the registry, a porcha from Banglarbhumi, a
        mutation certificate from the municipality, and often an RTI reply. Dalil keeps them per property, per
        matter, with the date each source showed them.
      </PageIntro>
      <div className="mx-auto max-w-6xl px-5 py-6 md:px-8">
        <Ruled label="Rural plots" title="Mouza, JL number, khatian, dag.">
          <p>
            Add a plot by its mouza and LR or RS dag number. Its register shows each khatian and deed with the
            date recorded, and keeps the old RS dag alongside the LR dag where both are known.
          </p>
        </Ruled>
        <Ruled label="Kolkata flats" title="Ward, premises and assessee number.">
          <p>
            Add a flat by ward and KMC assessee number, or by premises number for NKDA and other
            municipalities. Deeds of conveyance, sale agreements and mutation records sit together under the
            flat and the land below it.
          </p>
        </Ruled>
        <Ruled label="Missing records" title="Ask us to obtain a record.">
          <p>
            If a certified copy or RTI reply is missing, raise a search request with the property or just the
            address and land details. Our records team obtains it through lawful routes only and tells you
            plainly if it was not found at the source as of a date.
          </p>
        </Ruled>
        <Ruled label="Your opinion stays yours" title="We record; you advise.">
          <p>
            Dalil never writes a title opinion and never labels a property as clear. It gives you a dependable
            record of what you looked at, so your opinion is easier to stand behind.
          </p>
          <ButtonLink href="/request-access?segment=law_firm">Request access for your chambers</ButtonLink>
        </Ruled>
      </div>
    </>
  );
}
