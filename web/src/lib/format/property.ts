import type { TitlePart } from '@/components/ui/title-block';

type Ident = { scheme: string; schemeLabel: string; value: string; validTo?: string | null };
type PropLike = { kind: string; locality?: string | null; identifiers: Ident[] };

const SHORT: Record<string, string> = {
  wb_lr_dag: 'LR Dag',
  wb_rs_dag: 'RS Dag',
  wb_lr_khatian: 'Khatian',
  wb_khatian: 'Khatian',
  wb_jl_no: 'JL No',
  kmc_assessee_no: 'Assessee',
  kmc_premises_no: 'Premises',
  kmc_holding_no: 'Holding',
  nkda_holding_no: 'Holding',
  flat_no: 'Flat',
};

function shortLabel(i: Ident): string {
  return (
    SHORT[i.scheme] ??
    i.schemeLabel
      .replace(/\s*\(.*?\)\s*/g, ' ')
      .replace(/\s+no$/i, '')
      .trim()
  );
}

/**
 * The register-style identity of a property: Mouza · Khatian · Dag for land,
 * Ward · Premises · Assessee for a flat. Superseded identifiers (an RS dag
 * replaced by an LR dag) are marked "old".
 */
export function titleParts(p: PropLike): TitlePart[] {
  const isLand = p.kind === 'plot';
  const parts: TitlePart[] = [];
  if (p.locality)
    parts.push({
      label: isLand ? 'Mouza' : 'Ward',
      value: p.locality.replace(/\s*\((fictional|sample)\)/i, '').replace(/^Ward\s+/i, ''),
    });
  const order = (i: Ident) => (i.validTo ? 1 : 0);
  for (const i of [...p.identifiers].sort((a, b) => order(a) - order(b))) {
    parts.push({ label: i.validTo ? `${shortLabel(i)} (old)` : shortLabel(i), value: i.value });
  }
  return parts;
}
