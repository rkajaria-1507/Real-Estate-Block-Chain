import type { Metadata } from 'next';
import { ButtonLink } from '@/components/ui/button';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { NewUploadForm } from './form';

export const metadata: Metadata = { title: 'New upload' };

export default async function NewUploadPage({
  searchParams,
}: {
  searchParams: Promise<{ property?: string }>;
}) {
  await requirePermission('submission.create');
  const sp = await searchParams;
  const client = await api();
  const props = await load(client.GET('/properties', { params: { query: { limit: 100 } } }));
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Uploads"
        title="Upload documents"
        description="First the property, then the files. Nothing is sent to a reviewer until you say so."
      />
      {props.items.length ? (
        <NewUploadForm
          properties={props.items.map((p) => ({ id: p.id, label: p.label }))}
          selected={sp.property}
        />
      ) : (
        <EmptyState
          title="Add the property first."
          action={<ButtonLink href="/properties/new">Add a property</ButtonLink>}
        >
          Every upload belongs to a property, so reviewers know which register it joins.
        </EmptyState>
      )}
    </div>
  );
}
