import { ButtonLink } from '@/components/ui/button';

export default function AppNotFound() {
  return (
    <div className="mx-auto max-w-xl space-y-4 py-16">
      <p className="eyebrow">Not found</p>
      <h1 className="font-display text-3xl font-medium">There is nothing here you can open.</h1>
      <p className="text-ink-muted">
        It may have been removed, or it belongs to another organisation. We answer both the same way so record
        ids cannot be guessed.
      </p>
      <ButtonLink href="/desk" variant="secondary">
        Back to your desk
      </ButtonLink>
    </div>
  );
}
