import type { Metadata } from 'next';
import { Badge, type Tone } from '@/components/ui/badge';
import { DataList, EmptyState, Notice, PageHeader, Section } from '@/components/ui/misc';
import { Pager } from '@/components/ui/pager';
import { can, requirePermission } from '@/lib/api/me';
import { api, load } from '@/lib/api/server';
import type { components } from '@/lib/api/schema';
import { formatDateTime } from '@/lib/format/date';
import { formatCount } from '@/lib/format/text';
import { BuyPack } from './buy';

export const metadata: Metadata = { title: 'Credits' };

type Purchase = components['schemas']['CreditPurchase'];
const STATUS_TONE: Record<Purchase['status'], Tone> = {
  created: 'amber',
  paid: 'success',
  failed: 'neutral',
};
const KIND_LABEL: Record<string, string> = {
  grant: 'Added by Dalil',
  purchase: 'Bought',
  unlock: 'Spent on a document',
  refund: 'Returned',
  expiry: 'Expired',
  adjustment: 'Correction',
};

const rupees = (paise: number) =>
  new Intl.NumberFormat('en-IN', { style: 'currency', currency: 'INR', maximumFractionDigits: 0 }).format(
    paise / 100,
  );

export default async function CreditsPage({ searchParams }: { searchParams: Promise<{ cursor?: string }> }) {
  const me = await requirePermission('billing.view');
  const sp = await searchParams;
  const org = me.organisation.id;
  const client = await api();
  const [account, entries, packs, purchases] = await Promise.all([
    load(client.GET('/organisations/{orgId}/credits', { params: { path: { orgId: org } } })),
    load(
      client.GET('/organisations/{orgId}/credits/entries', {
        params: { path: { orgId: org }, query: { limit: 20, cursor: sp.cursor } },
      }),
    ),
    load(client.GET('/billing/packs')),
    load(
      client.GET('/organisations/{orgId}/credits/purchases', {
        params: { path: { orgId: org }, query: { limit: 5 } },
      }),
    ),
  ]);
  const canBuy = can(me, 'billing.purchase');

  return (
    <div className="space-y-10">
      <PageHeader
        eyebrow="Credits"
        title={formatCount(account.balance, 'credit', 'credits')}
        description={`Shared by everyone in ${me.organisation.name}. Opening a document spends credits once; after that it stays open to your organisation.`}
      />
      {account.activePolicy !== 'credits' ? (
        <Notice>
          Documents are free to open during the pilot, so credits are not being spent yet. Any credits you
          hold will be used once pricing starts.
        </Notice>
      ) : null}

      <Section title="Buy credits" description="Credits are added once the payment is confirmed.">
        {!account.paymentsEnabled ? (
          <EmptyState title="Buying credits is not open yet.">
            Dalil adds credits to your organisation directly during the pilot.
          </EmptyState>
        ) : packs.items.length === 0 ? (
          <EmptyState title="No credit packs are on sale right now." />
        ) : (
          <ul className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
            {packs.items.map((p) => (
              <li key={p.code} className="border-rule bg-card space-y-3 rounded-lg border p-5">
                <p className="font-medium">{p.label}</p>
                <p className="text-sm">
                  {formatCount(p.credits, 'credit', 'credits')} for {rupees(p.pricePaise)}
                </p>
                {canBuy ? (
                  <BuyPack orgId={org} code={p.code} label={p.label} />
                ) : (
                  <p className="text-ink-muted text-[0.8125rem]">Ask an admin of your organisation to buy.</p>
                )}
              </li>
            ))}
          </ul>
        )}
        {purchases.items.length > 0 ? (
          <DataList
            items={purchases.items.map((p) => ({
              label: `${formatDateTime(p.createdAt)} · ${formatCount(p.credits, 'credit', 'credits')}`,
              value: (
                <span className="flex items-center gap-2">
                  {rupees(p.amountPaise)} <Badge tone={STATUS_TONE[p.status]}>{p.status}</Badge>
                </span>
              ),
            }))}
          />
        ) : null}
      </Section>

      <Section title="History">
        {entries.items.length === 0 ? (
          <EmptyState title="No credit activity yet." />
        ) : (
          <>
            <div className="border-rule overflow-x-auto rounded-lg border">
              <table className="w-full text-left text-sm">
                <caption className="sr-only">Credit history, newest first</caption>
                <thead className="bg-paper-deep text-ink-muted text-xs">
                  <tr>
                    <th scope="col" className="px-4 py-2 font-medium">
                      When
                    </th>
                    <th scope="col" className="px-4 py-2 font-medium">
                      What
                    </th>
                    <th scope="col" className="px-4 py-2 text-right font-medium">
                      Credits
                    </th>
                    <th scope="col" className="px-4 py-2 text-right font-medium">
                      Balance
                    </th>
                  </tr>
                </thead>
                <tbody className="divide-rule divide-y">
                  {entries.items.map((e) => (
                    <tr key={e.id}>
                      <td className="px-4 py-2 whitespace-nowrap">{formatDateTime(e.createdAt)}</td>
                      <td className="px-4 py-2">{KIND_LABEL[e.kind] ?? e.kind}</td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums">
                        {e.amount > 0 ? `+${e.amount}` : e.amount}
                      </td>
                      <td className="px-4 py-2 text-right font-mono tabular-nums">{e.balanceAfter}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pager basePath="/credits" nextCursor={entries.nextCursor} hasCursor={Boolean(sp.cursor)} />
          </>
        )}
      </Section>
    </div>
  );
}
