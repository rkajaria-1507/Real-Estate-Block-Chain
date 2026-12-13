import type { Metadata } from 'next';
import { PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { NewOrganisationForm } from './form';

export const metadata: Metadata = { title: 'New organisation' };

export default async function NewOrganisationPage() {
  await requirePermission('org.manage');
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Organisations"
        title="Onboard an organisation"
        description="Create the organisation, then invite its first admin. They invite everyone else."
      />
      <NewOrganisationForm />
    </div>
  );
}
