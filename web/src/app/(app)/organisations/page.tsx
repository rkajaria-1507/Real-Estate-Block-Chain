import type { Metadata } from 'next';
import Link from 'next/link';
import { Search } from 'lucide-react';
import { Badge } from '@/components/ui/badge';
import { Button, ButtonLink } from '@/components/ui/button';
import { Input } from '@/components/ui/field';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { formatInteger, orgKindLabel } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Organisations' };

export default async function OrganisationsPage({
  searchParams,
}: {
  searchParams: Promise<{ q?: string; cursor?: string }>;
}) {
  await requirePermission('org.manage');
  const sp = await searchParams;
  const q = sp.q?.trim().slice(0, 100) || undefined;
  const client = await api();
  const page = await load(
    client.GET('/organisations', { params: { query: { q, cursor: sp.cursor, limit: 25 } } }),
  );
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Staff"
        title="Organisations"
        description="Every customer organisation, newest first."
        actions={<ButtonLink href="/organisations/new">Onboard an organisation</ButtonLink>}
      />
      <form role="search" className="flex max-w-lg gap-2" action="/organisations">
        <label htmlFor="org-q" className="sr-only">
          Search organisations
        </label>
        <Input id="org-q" name="q" defaultValue={q} placeholder="Name or short code" />
        <Button type="submit" variant="secondary">
          <Search size={15} aria-hidden /> Search
        </Button>
      </form>
      {page.items.length === 0 ? (
        <EmptyState
          title={q ? `No organisation matches “${q}”.` : 'No organisations yet.'}
          action={<ButtonLink href="/organisations/new">Onboard the first one</ButtonLink>}
        />
      ) : (
        <>
          <ul className="divide-rule border-rule bg-card divide-y rounded-lg border">
            {page.items.map((o) => (
              <li key={o.id}>
                <Link
                  href={`/organisations/${o.id}`}
                  className="hover:bg-card-2 grid gap-2 px-5 py-4 md:grid-cols-[1fr_8rem_8rem_8rem] md:items-center"
                >
                  <span className="min-w-0">
                    <span className="block truncate font-medium">{o.legalName}</span>
                    <span className="text-ink-muted font-mono text-[0.75rem]">{o.shortCode}</span>
                  </span>
                  <span className="text-ink-muted text-sm">{orgKindLabel(o.kind)}</span>
                  <span className="text-ink-muted text-sm">{formatInteger(o.memberCount)} members</span>
                  <span className="flex items-center justify-between gap-2 md:justify-end">
                    <span className="text-ink-muted text-[0.8125rem]">{formatDate(o.createdAt)}</span>
                    {!o.isActive ? <Badge tone="danger">Inactive</Badge> : null}
                  </span>
                </Link>
              </li>
            ))}
          </ul>
          <Pager
            basePath="/organisations"
            params={{ q }}
            nextCursor={page.nextCursor}
            hasCursor={Boolean(sp.cursor)}
          />
        </>
      )}
    </div>
  );
}
