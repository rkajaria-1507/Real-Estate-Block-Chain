import type { Metadata } from 'next';
import { PageIntro, Ruled } from '@/components/site/prose';

export const metadata: Metadata = { title: 'Security and privacy' };

export default function SecurityPage() {
  return (
    <>
      <PageIntro eyebrow="Security and privacy" title="Built to hold other people’s property papers.">
        Deeds and khatians name owners, heirs and addresses. We treat them as personal data under the Digital
        Personal Data Protection Act, 2023, and design so that a mistake or a breach exposes as little as
        possible.
      </PageIntro>
      <div className="mx-auto max-w-6xl px-5 py-6 md:px-8">
        <Ruled label="Personal data" title="Collect less, keep it separate, erase on request.">
          <p>
            We never collect Aadhaar. Names and contact details live in a separate store from property
            records, so a person can be erased without breaking the record trail: the ledger holds only
            fingerprints and ids.
          </p>
          <p>
            Organisations see only what they uploaded or obtained, and records our team sourced from public
            registers when sharing is enabled. A record you may not see answers &ldquo;not found&rdquo;, so
            ids cannot be probed.
          </p>
        </Ruled>
        <Ruled label="Encryption" title="Every file is encrypted with its own key.">
          <p>
            Documents are encrypted with AES-256-GCM using a per-document key, which is itself wrapped by a
            master key held outside the database. Connections use TLS with HSTS. Uploads are checked by their
            bytes, not their names: only PDF, JPEG, PNG and TIFF are accepted, up to 25 MB.
          </p>
        </Ruled>
        <Ruled label="Accounts" title="Invitation only, with two-factor sign-in.">
          <p>
            Nobody can sign up on their own. An invitation is tied to one email address, expires in seven days
            and works once. Organisation admins and our own staff must use an authenticator app as a second
            factor. Removing a member takes effect on their next request, not when their session expires.
          </p>
        </Ruled>
        <Ruled label="Audit" title="Every view, download and decision is logged.">
          <p>
            Who opened which document, when and for what stated purpose is written to an access log your
            admins can read. Review decisions and document unlocks are also ledger entries, so they are
            covered by the same checkpoints as the documents themselves.
          </p>
        </Ruled>
        <Ruled label="Proof without us" title="You do not have to trust our servers.">
          <p>
            The checkpoint witnesses are an independent timestamp authority and a public blockchain. Our
            signing keys are published. A proof bundle can be checked offline with open tools, so the
            guarantee does not depend on Dalil staying online or staying honest.
          </p>
        </Ruled>
        <Ruled label="Reporting" title="Found a problem?">
          <p>
            Write to <span className="text-ink font-mono">security@dalil.app</span>. We will acknowledge
            within two working days and will not take action against good-faith research.
          </p>
        </Ruled>
      </div>
    </>
  );
}
