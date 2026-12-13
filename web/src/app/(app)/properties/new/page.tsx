import type { Metadata } from 'next';
import { PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { AddPropertyForm } from './form';

export const metadata: Metadata = { title: 'Add a property' };

export default async function NewPropertyPage() {
  await requirePermission('property.add');
  const client = await api();
  const [localities, schemes] = await Promise.all([
    load(client.GET('/localities', { params: { query: { limit: 100 } } })),
    load(client.GET('/identifier-schemes', { params: { query: { limit: 100 } } })),
  ]);
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Properties"
        title="Add a property"
        description="Enough to find it in the registers. Documents come next: upload what you have, or ask us to obtain what is missing."
      />
      <div className="grid gap-12 lg:grid-cols-[1fr_17rem]">
        <AddPropertyForm localities={localities.items} schemes={schemes.items} />
        <aside className="text-ink-muted space-y-4 text-sm leading-relaxed">
          <div className="border-ink/70 space-y-1.5 border-t pt-4">
            <h2 className="font-display text-ink text-lg">Where to find the numbers</h2>
            <p>
              <strong className="text-ink font-medium">Flats:</strong> the KMC assessee number is on the
              property tax bill; the premises number is in the deed schedule.
            </p>
            <p>
              <strong className="text-ink font-medium">Plots:</strong> mouza, JL number, khatian and dag are
              on the porcha (record of rights) from Banglarbhumi.
            </p>
          </div>
        </aside>
      </div>
    </div>
  );
}
