import type { Metadata } from 'next';
import { redirect } from 'next/navigation';
import { getSession } from '@/lib/auth/session';
import { NewPasswordForm } from '@/components/app/new-password-form';
import { setNewPassword } from './actions';

export const metadata: Metadata = { title: 'Choose a new password' };

export default async function ResetPage() {
  const session = await getSession();
  if (!session) redirect('/sign-in?notice=link-expired');
  return (
    <div className="space-y-8">
      <div className="space-y-2">
        <h1 className="font-display text-[2rem] leading-tight font-medium">Choose a new password</h1>
        <p className="text-ink-muted text-sm">
          At least 12 characters. A short sentence is easier to remember.
        </p>
      </div>
      <NewPasswordForm action={setNewPassword} email={session.user.email} />
    </div>
  );
}
