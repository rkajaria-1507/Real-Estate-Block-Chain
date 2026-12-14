import { ButtonLink } from '@/components/ui/button';

export default function Forbidden() {
  return (
    <main id="main" className="mx-auto flex min-h-[60vh] max-w-xl flex-col justify-center gap-4 px-6 py-16">
      <p className="eyebrow">403 · Not permitted</p>
      <h1 className="font-display text-3xl font-medium">Your role does not include this.</h1>
      <p className="text-ink-muted">
        You are signed in, but this part of Dalil needs a different role. An admin of your organisation can
        change roles under Organisation settings.
      </p>
      <div>
        <ButtonLink href="/desk" variant="secondary">
          Back to your desk
        </ButtonLink>
      </div>
    </main>
  );
}
