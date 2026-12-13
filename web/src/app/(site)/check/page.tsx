import type { Metadata } from 'next';
import { PageIntro } from '@/components/site/prose';
import { CliBlock, SevenSteps } from '@/components/proof/seven-steps';
import { Checker } from './checker';

export const metadata: Metadata = { title: 'Check a document' };

export default function CheckPage() {
  return (
    <>
      <PageIntro eyebrow="Check a document" title="Was this exact file recorded in Dalil?">
        Drop a PDF or image someone gave you, or paste its SHA-256 fingerprint. We tell you whether a ledger
        entry records those exact bytes, when, and which outside witnesses stamped it. No account needed.
      </PageIntro>
      <div className="mx-auto grid max-w-6xl gap-12 px-5 py-12 md:px-8 lg:grid-cols-[1.35fr_1fr]">
        <Checker />
        <aside className="space-y-6">
          <div className="space-y-2">
            <h2 className="font-display text-xl">What this check can and cannot say</h2>
            <p className="text-ink-muted text-sm leading-relaxed">
              A match shows the file is byte-for-byte the one recorded, and when. It does not show who owns
              the property, whether the document is genuine at source, or that it is still the latest copy.
            </p>
          </div>
          <div className="space-y-3">
            <h2 className="font-display text-xl">Go further, without us</h2>
            <p className="text-ink-muted text-sm leading-relaxed">
              Holders of a document can download its proof bundle from Dalil. Anyone can then run these seven
              steps offline:
            </p>
            <SevenSteps compact />
            <CliBlock />
          </div>
        </aside>
      </div>
    </>
  );
}
