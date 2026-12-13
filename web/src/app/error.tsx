'use client';

import { Button } from '@/components/ui/button';

export default function RootError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  return (
    <main id="main" className="mx-auto flex min-h-[60vh] max-w-xl flex-col justify-center gap-4 px-6 py-16">
      <p className="eyebrow">Something went wrong</p>
      <h1 className="font-display text-3xl font-medium">This page could not be loaded.</h1>
      <p className="text-ink-muted">
        It has been logged. Try again; if it keeps happening, write to us and quote the reference below.
      </p>
      {error.digest ? <p className="text-ink-muted font-mono text-xs">Reference {error.digest}</p> : null}
      <div>
        <Button onClick={reset}>Try again</Button>
      </div>
    </main>
  );
}
