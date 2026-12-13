import 'server-only';
import { cache } from 'react';
import { forbidden } from 'next/navigation';
import { api, load } from './server';
import type { Me, Permission } from './types';

/** The caller, once per request. Redirects for sign-in, MFA and missing membership. */
export const getMe = cache(async (): Promise<Me> => {
  const client = await api();
  return load(client.GET('/me'));
});

export function can(me: Me, p: Permission): boolean {
  return me.permissions.includes(p);
}

/** For staff-only pages: 403 page unless the caller holds the permission. */
export async function requirePermission(p: Permission): Promise<Me> {
  const me = await getMe();
  if (!can(me, p)) forbidden();
  return me;
}
