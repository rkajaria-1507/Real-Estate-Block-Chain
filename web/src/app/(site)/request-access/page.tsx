import type { Metadata } from 'next';
import { PageIntro } from '@/components/site/prose';
import { RequestAccessForm } from './form';

export const metadata: Metadata = { title: 'Request access' };

export default async function RequestAccessPage({
  searchParams,
}: {
  searchParams: Promise<{ segment?: string }>;
}) {
  const { segment } = await searchParams;
  return (
    <>
      <PageIntro eyebrow="Request access" title="Dalil is invitation-only while we launch.">
        Tell us who you are and what you need. We are onboarding a small number of law firms and lenders in
        West Bengal, and reply to every request.
      </PageIntro>
      <div className="mx-auto grid max-w-6xl gap-12 px-5 py-12 md:px-8 lg:grid-cols-[1.4fr_1fr]">
        <RequestAccessForm segment={segment} />
        <aside className="text-ink-muted space-y-6 text-sm leading-relaxed">
          <div className="border-ink/70 space-y-2 border-t pt-4">
            <h2 className="font-display text-ink text-lg">What happens next</h2>
            <ol className="list-decimal space-y-1.5 pl-5">
              <li>We reply by email within two working days.</li>
              <li>A short call to understand your files.</li>
              <li>We create your organisation and invite your first admin.</li>
              <li>Your admin invites colleagues and sets their roles.</li>
            </ol>
          </div>
          <div className="border-rule space-y-2 border-t pt-4">
            <h2 className="font-display text-ink text-lg">Already invited?</h2>
            <p>Open the link in your invitation email. It brings you to a page to create your account.</p>
          </div>
        </aside>
      </div>
    </>
  );
}
