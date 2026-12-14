import { ButtonLink } from '@/components/ui/button';

export default function AppForbidden() {
  return (
    <div className="mx-auto max-w-xl space-y-4 py-16">
      <p className="eyebrow">Not permitted</p>
      <h1 className="font-display text-3xl font-medium">Your role does not include this.</h1>
      <p className="text-ink-muted">
        An admin of your organisation can change your role under Organisation settings. Staff areas are only
        for the Dalil team.
      </p>
      <ButtonLink href="/desk" variant="secondary">
        Back to your desk
      </ButtonLink>
    </div>
  );
}
