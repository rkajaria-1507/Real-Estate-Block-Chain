import type { Metadata } from 'next';
import { PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { SearchRequestForm } from './form';

export const metadata: Metadata = { title: 'New search request' };

export default async function NewRequestPage({
  searchParams,
}: {
  searchParams: Promise<{ property?: string }>;
}) {
  await requirePermission('search.create');
  const sp = await searchParams;
  const client = await api();
  const props = await load(client.GET('/properties', { params: { query: { limit: 100 } } }));
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Requests"
        title="Ask us to find a record"
        description="Our records team obtains certified copies and RTI replies through lawful routes only. If a record is not at the source, we tell you where we looked and as of when."
      />
      <SearchRequestForm
        properties={props.items.map((p) => ({ id: p.id, label: p.label }))}
        selected={sp.property}
      />
    </div>
  );
}
