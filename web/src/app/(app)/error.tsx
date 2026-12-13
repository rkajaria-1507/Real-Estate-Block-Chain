'use client';

import { Button } from '@/components/ui/button';

export default function AppError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <div role="alert" className="mx-auto max-w-xl space-y-4 py-16">
      <p className="eyebrow">Could not load</p>
      <h1 className="font-display text-3xl font-medium">This page did not load.</h1>
      <p className="text-ink-muted">
        The records service did not answer as expected. Nothing you entered has been lost. Try again; if it
        keeps happening, send us the reference below.
      </p>
      {error.digest ? <p className="text-ink-muted font-mono text-xs">Reference {error.digest}</p> : null}
      <Button onClick={reset}>Try again</Button>
    </div>
  );
}
