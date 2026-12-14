'use server';

import { api, unwrap } from '@/lib/api/server';

export type PropertyHit = { id: string; label: string; locality: string | null; identifier: string | null };

/** Property search for the command palette (top 8). */
export async function searchProperties(q: string): Promise<PropertyHit[]> {
  const query = q.trim().slice(0, 100);
  if (!query) return [];
  try {
    const client = await api();
    const page = unwrap(await client.GET('/properties', { params: { query: { q: query, limit: 8 } } }));
    return page.items.map((p) => {
      const id = p.identifiers.find((i) => !i.validTo) ?? p.identifiers[0];
      return {
        id: p.id,
        label: p.label,
        locality: p.locality ?? null,
        identifier: id ? `${id.schemeLabel} ${id.value}` : null,
      };
    });
  } catch {
    return [];
  }
}
