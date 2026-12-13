import type { Metadata } from 'next';
import { ButtonLink } from '@/components/ui/button';
import { PageIntro, Ruled } from '@/components/site/prose';
import { TrailDiagram } from '@/components/site/diagram';
import { Trail } from '@/components/site/trail';
import { CliBlock, SevenSteps } from '@/components/proof/seven-steps';

export const metadata: Metadata = { title: 'How it works' };

export default function HowItWorks() {
  return (
    <>
      <PageIntro eyebrow="How it works" title="A ledger, a checkpoint, two witnesses.">
        Dalil does not decide whether a title is good. It keeps an exact record of which documents were
        obtained, from where, as of which date, and makes that record impossible to rewrite quietly, including
        by us.
      </PageIntro>
      <div className="mx-auto max-w-6xl space-y-14 px-5 py-14 md:px-8">
        <Trail />
        <TrailDiagram />
        <div>
          <Ruled label="1 · Recorded" title="Every document gets a fingerprint and a line in the ledger.">
            <p>
              A <strong>SHA-256 fingerprint</strong> is a 64-character code computed from the exact bytes of a
              file. Change one pixel of a scanned deed and the fingerprint changes completely. When a
              certified copy, an RTI reply or an owner&apos;s upload is accepted, we write its fingerprint,
              the source it came from and the date the source showed into an{' '}
              <strong>append-only ledger</strong>.
            </p>
            <p>
              Each ledger entry also contains the hash of the entry before it. Editing an old entry would
              change its hash, which would no longer match the next entry, and so on to the end. The database
              itself refuses updates and deletes on ledger rows.
            </p>
          </Ruled>
          <Ruled label="2 · Checkpointed" title="Batches are sealed into signed checkpoints.">
            <p>
              Every few minutes, new entries are arranged in a <strong>Merkle tree</strong> (RFC 6962). Its
              single root hash summarises all of them. We put that root, the range of entries and the previous
              checkpoint&apos;s hash into a <strong>checkpoint</strong>, and sign it with a key whose public
              half we publish.
            </p>
            <p>
              For any one document we can later hand over a short &ldquo;audit path&rdquo;: a few hashes that
              prove its entry is inside that checkpoint, without revealing any other entry.
            </p>
          </Ruled>
          <Ruled label="3 · Witnessed" title="Two outsiders stamp each checkpoint.">
            <p>
              An <strong>RFC 3161 timestamp authority</strong> signs the checkpoint hash with the time it saw
              it. In production this is a timestamp authority licensed under India&apos;s Controller of
              Certifying Authorities.
            </p>
            <p>
              The same hash is written to the <strong>Base</strong> public blockchain through a small contract
              that cannot be upgraded. Anyone can look up the transaction on a block explorer. Nothing
              personal is ever written there: only the checkpoint hash.
            </p>
          </Ruled>
          <Ruled label="What it proves" title="This exact file existed, unchanged, by that time.">
            <p>
              A proof shows that a file was recorded no later than the witnesses&apos; time and has not
              changed since. It does not show that what the document says is true, that a title is clear, or
              that a record is still current. A later withdrawal or a newer copy of the record is a later
              ledger entry; the document page in Dalil shows that status.
            </p>
          </Ruled>
          <Ruled label="Check it yourself" title="Seven steps, no account needed.">
            <p>
              Customers can download a proof bundle for any document they hold. With the file, the bundle, our
              published keys and any public Base node, these steps can be run by anyone:
            </p>
            <SevenSteps />
            <CliBlock />
          </Ruled>
        </div>
        <div className="flex flex-wrap gap-3">
          <ButtonLink href="/check">Check a document now</ButtonLink>
          <ButtonLink href="/security" variant="secondary">
            Security and privacy
          </ButtonLink>
        </div>
      </div>
    </>
  );
}
