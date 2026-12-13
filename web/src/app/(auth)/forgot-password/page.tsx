import type { Metadata } from 'next';
import Link from 'next/link';
import { ForgotForm } from './form';

export const metadata: Metadata = { title: 'Reset your password' };

export default function ForgotPage() {
  return (
    <div className="space-y-8">
      <div className="space-y-2">
        <h1 className="font-display text-[2rem] leading-tight font-medium">Reset your password</h1>
        <p className="text-sm text-ink-muted">We will email you a link to choose a new password.</p>
      </div>
      <ForgotForm />
      <p className="text-sm">
        <Link href="/sign-in" className="text-brand underline underline-offset-4">
          Back to sign in
        </Link>
      </p>
    </div>
  );
}
