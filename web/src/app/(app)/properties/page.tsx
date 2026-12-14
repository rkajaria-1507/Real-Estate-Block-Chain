import type { Metadata } from 'next';
import Link from 'next/link';
import { Search } from 'lucide-react';
import { Button, ButtonLink } from '@/components/ui/button';
import { Input } from '@/components/ui/field';
import { EmptyState, PageHeader } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { TitleBlock } from '@/components/ui/title-block';
import { Badge } from '@/components/ui/badge';
import { can, getMe } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import { formatDate } from '@/lib/format/date';
import { titleParts } from '@/lib/format/property';
import { formatInteger, propertyKindLabel } from '@/lib/format/text';

export const metadata: Metadata = { title: 'Properties' };

export default async function PropertiesPage({
  searchParams,
}: {
  searchParams: Promise<{ q?: string; cursor?: string }>;
}) {
  const sp = await searchParams;
  const q = sp.q?.trim().slice(0, 100) || undefined;
  const [me, client] = await Promise.all([getMe(), api()]);
  const page = await load(
    client.GET('/properties', { params: { query: { q, cursor: sp.cursor, limit: 25 } } }),
  );
  const canAdd = can(me, 'property.add');
  return (
    <div className="space-y-8">
      <PageHeader
        eyebrow="Register"
        title="Properties"
        description={
          me.isStaff ? 'Every property on Dalil.' : `Properties ${me.organisation.name} is working on.`
        }
        actions={canAdd ? <ButtonLink href="/properties/new">Add a property</ButtonLink> : null}
      />
      <form role="search" className="flex max-w-xl gap-2" action="/properties">
        <label htmlFor="property-q" className="sr-only">
          Search properties
        </label>
        <Input
          id="property-q"
          name="q"
          defaultValue={q}
          placeholder="Name, address, dag, khatian or assessee number"
        />
        <Button type="submit" variant="secondary">
          <Search size={15} aria-hidden /> Search
        </Button>
      </form>
      {page.items.length === 0 ? (
        q ? (
          <EmptyState
            title={`No property matches “${q}”.`}
            action={
              <ButtonLink href="/properties" variant="secondary">
                Clear search
              </ButtonLink>
            }
          >
            Try the dag or assessee number on its own, without spaces or the word “dag”.
          </EmptyState>
        ) : (
          <EmptyState
            title="Your register is empty."
            action={
              canAdd ? <ButtonLink href="/properties/new">Add your first property</ButtonLink> : undefined
            }
          >
            Add a Kolkata flat by ward and assessee number, or a rural plot by mouza and dag. If the property
            is already on Dalil, we link it instead of creating a duplicate.
          </EmptyState>
        )
      ) : (
        <>
          <div className="border-rule bg-card hidden overflow-hidden rounded-lg border md:block">
            <table className="w-full text-sm">
              <caption className="sr-only">Properties{q ? ` matching ${q}` : ''}</caption>
              <thead className="bg-card-2 sticky top-14 z-10 text-left">
                <tr className="border-rule text-ink-muted border-b text-[0.75rem]">
                  <th scope="col" className="px-5 py-2.5 font-medium">
                    Property
                  </th>
                  <th scope="col" className="px-3 py-2.5 font-medium">
                    Identity
                  </th>
                  <th scope="col" className="px-3 py-2.5 text-right font-medium">
                    Documents
                  </th>
                  <th scope="col" className="px-5 py-2.5 text-right font-medium">
                    Added
                  </th>
                </tr>
              </thead>
              <tbody className="divide-rule divide-y">
                {page.items.map((p) => (
                  <tr key={p.id} className="hover:bg-card-2">
                    <td className="px-5 py-3.5 align-top">
                      <Link
                        href={`/properties/${p.id}`}
                        className="text-ink hover:text-brand font-medium hover:underline"
                      >
                        {p.label}
                      </Link>
                      <div className="text-ink-muted mt-1 flex items-center gap-2 text-[0.8125rem]">
                        <span>{propertyKindLabel(p.kind)}</span>
                        {p.provenance === 'platform_curated' ? (
                          <Badge tone="brand">Curated by Dalil</Badge>
                        ) : null}
                      </div>
                    </td>
                    <td className="px-3 py-3.5 align-top">
                      <TitleBlock compact parts={titleParts(p).slice(0, 3)} />
                    </td>
                    <td className="tabular px-3 py-3.5 text-right align-top font-mono">
                      {formatInteger(p.documentCount)}
                    </td>
                    <td className="text-ink-muted px-5 py-3.5 text-right align-top whitespace-nowrap">
                      {formatDate(p.createdAt)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <ul className="space-y-3 md:hidden">
            {page.items.map((p) => (
              <li key={p.id} className="border-rule bg-card rounded-lg border p-4">
                <Link href={`/properties/${p.id}`} className="block space-y-2">
                  <span className="text-ink block font-medium">{p.label}</span>
                  <span className="text-ink-muted block text-[0.8125rem]">
                    {propertyKindLabel(p.kind)} · {formatInteger(p.documentCount)} documents
                  </span>
                  <TitleBlock compact parts={titleParts(p).slice(0, 3)} className="max-w-full" />
                </Link>
              </li>
            ))}
          </ul>
          <Pager
            basePath="/properties"
            params={{ q }}
            nextCursor={page.nextCursor}
            hasCursor={Boolean(sp.cursor)}
          />
        </>
      )}
    </div>
  );
}
