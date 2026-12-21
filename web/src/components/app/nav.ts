import type { Me, Permission } from '@/lib/api/types';

export type NavItem = {
  href: string;
  label: string;
  icon: IconName;
  permission?: Permission;
  customerOnly?: boolean;
};
export type IconName =
  | 'desk'
  | 'properties'
  | 'documents'
  | 'uploads'
  | 'requests'
  | 'review'
  | 'sourcing'
  | 'ledger'
  | 'organisations'
  | 'access'
  | 'credits';

export const mainNav: NavItem[] = [
  { href: '/desk', label: 'Desk', icon: 'desk' },
  { href: '/properties', label: 'Properties', icon: 'properties' },
  { href: '/documents', label: 'Documents', icon: 'documents' },
  { href: '/uploads', label: 'Uploads', icon: 'uploads', permission: 'submission.create' },
  { href: '/requests', label: 'Requests', icon: 'requests', permission: 'search.create' },
  { href: '/credits', label: 'Credits', icon: 'credits', permission: 'billing.view', customerOnly: true },
];

export const staffNav: NavItem[] = [
  { href: '/review', label: 'Review', icon: 'review', permission: 'review.work' },
  { href: '/sourcing', label: 'Sourcing', icon: 'sourcing', permission: 'search.work' },
  { href: '/ledger', label: 'Ledger', icon: 'ledger', permission: 'ledger.view' },
  { href: '/organisations', label: 'Organisations', icon: 'organisations', permission: 'org.manage' },
  {
    href: '/access-requests',
    label: 'Access requests',
    icon: 'access',
    permission: 'access_requests.manage',
  },
];

export function visible(items: NavItem[], me: Pick<Me, 'permissions'>): NavItem[] {
  return items.filter((i) => !i.permission || me.permissions.includes(i.permission));
}
