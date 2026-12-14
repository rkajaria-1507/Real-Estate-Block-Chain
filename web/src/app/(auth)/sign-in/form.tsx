'use client';

import Link from 'next/link';
import { Tabs } from 'radix-ui';
import { useActionState } from 'react';
import { Field, Input } from '@/components/ui/field';
import { FormMessage, SubmitButton } from '@/components/ui/form';
import { idleState } from '@/lib/action-state';
import { sendSignInLink, signInWithPassword } from './actions';

const tabClass =
  'flex-1 border-b-2 border-transparent px-3 pb-2.5 text-sm text-ink-muted transition-colors data-[state=active]:border-ink data-[state=active]:font-medium data-[state=active]:text-ink hover:text-ink';

export function SignInForms({ next, email }: { next: string; email?: string }) {
  const [pw, pwAction] = useActionState(signInWithPassword, idleState);
  const [link, linkAction] = useActionState(sendSignInLink, idleState);
  return (
    <Tabs.Root defaultValue="password" className="space-y-6">
      <Tabs.List aria-label="How to sign in" className="border-rule flex border-b">
        <Tabs.Trigger value="password" className={tabClass}>
          Password
        </Tabs.Trigger>
        <Tabs.Trigger value="link" className={tabClass}>
          Email me a link
        </Tabs.Trigger>
      </Tabs.List>
      <Tabs.Content value="password">
        <form action={pwAction} className="space-y-5" noValidate>
          <input type="hidden" name="next" value={next} />
          <Field label="Email" name="email" error={pw.fields?.email}>
            {(p) => (
              <Input
                {...p}
                type="email"
                autoComplete="username"
                defaultValue={pw.values?.email ?? email}
                required
              />
            )}
          </Field>
          <Field label="Password" name="password" error={pw.fields?.password}>
            {(p) => <Input {...p} type="password" autoComplete="current-password" required />}
          </Field>
          <FormMessage state={pw} />
          <SubmitButton className="w-full" size="lg" pendingLabel="Signing in…">
            Sign in
          </SubmitButton>
          <p className="text-center text-sm">
            <Link href="/forgot-password" className="text-brand underline underline-offset-4">
              Forgot your password?
            </Link>
          </p>
        </form>
      </Tabs.Content>
      <Tabs.Content value="link">
        <form action={linkAction} className="space-y-5" noValidate>
          <input type="hidden" name="next" value={next} />
          <Field
            label="Email"
            name="email"
            error={link.fields?.email}
            hint="We email you a one-time link. No password needed."
          >
            {(p) => (
              <Input
                {...p}
                type="email"
                autoComplete="email"
                defaultValue={link.values?.email ?? email}
                required
              />
            )}
          </Field>
          <FormMessage state={link} />
          <SubmitButton className="w-full" size="lg" pendingLabel="Sending…">
            Email me a sign-in link
          </SubmitButton>
        </form>
      </Tabs.Content>
    </Tabs.Root>
  );
}
