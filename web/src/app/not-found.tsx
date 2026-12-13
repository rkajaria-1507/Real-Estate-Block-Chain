import { ButtonLink } from '@/components/ui/button';
import { Seal } from '@/components/ui/seal';

export default function NotFound() {
  return (
    <main
      id="main"
      className="mx-auto flex min-h-[70vh] max-w-xl flex-col items-start justify-center gap-5 px-6 py-16"
    >
      <Seal size={44} muted />
      <p className="eyebrow">Not in the register</p>
      <h1 className="font-display text-4xl font-medium">We could not find that page.</h1>
      <p className="text-ink-muted">
        The link may be mistyped, or the record may belong to an organisation you are not a member of. We show
        both the same way so that record ids cannot be guessed.
      </p>
      <div className="flex gap-2">
        <ButtonLink href="/">Go to the home page</ButtonLink>
        <ButtonLink href="/desk" variant="secondary">
          Open your desk
        </ButtonLink>
      </div>
    </main>
  );
}
