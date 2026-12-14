export function formatBytes(n: number): string {
  if (!Number.isFinite(n) || n < 0) return '—';
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(n < 10 * 1024 ? 1 : 0)} KB`;
  return `${(n / (1024 * 1024)).toFixed(1)} MB`;
}

export function formatCount(n: number, one: string, many: string): string {
  return `${new Intl.NumberFormat('en-IN').format(n)} ${n === 1 ? one : many}`;
}

export function formatInteger(n: number): string {
  return new Intl.NumberFormat('en-IN').format(n);
}

/** Paise to "₹1,250" ("Included" when zero). */
export function formatPrice(minor: number, unit: string | null | undefined): string {
  if (minor === 0) return 'Included';
  if (unit === 'inr_paise') {
    return new Intl.NumberFormat('en-IN', {
      style: 'currency',
      currency: 'INR',
      maximumFractionDigits: 2,
    }).format(minor / 100);
  }
  if (unit === 'credit') return formatCount(minor, 'credit', 'credits');
  return String(minor);
}

const ROLE_LABELS: Record<string, string> = {
  customer_admin: 'Admin',
  customer_member: 'Member',
  platform_admin: 'Platform admin',
  platform_reviewer: 'Reviewer',
  platform_sourcer: 'Records sourcer',
};
export function roleLabel(role: string): string {
  return ROLE_LABELS[role] ?? role;
}

const ORG_KIND_LABELS: Record<string, string> = {
  platform: 'Platform',
  lender: 'Lender',
  law_firm: 'Law firm',
  broker: 'Broker',
  government: 'Government',
  developer: 'Developer',
  individual: 'Individual',
  other: 'Other',
};
export function orgKindLabel(kind: string): string {
  return ORG_KIND_LABELS[kind] ?? kind;
}

const SUBMISSION_STATUS: Record<string, string> = {
  draft: 'Draft',
  submitted: 'Waiting for review',
  in_review: 'In review',
  needs_info: 'Returned to you',
  accepted: 'Accepted',
  rejected: 'Not accepted',
  withdrawn: 'Withdrawn',
};
export function submissionStatusLabel(s: string): string {
  return SUBMISSION_STATUS[s] ?? s;
}

const SEARCH_STATUS: Record<string, string> = {
  open: 'Open',
  sourcing: 'Being sourced',
  fulfilled: 'Fulfilled',
  not_found: 'Not found at source',
  cancelled: 'Cancelled',
};
export function searchStatusLabel(s: string): string {
  return SEARCH_STATUS[s] ?? s;
}

const RETRIEVAL: Record<string, string> = {
  customer_upload: 'Uploaded by a customer',
  certified_copy: 'Certified copy',
  rti: 'RTI reply',
  public_portal_by_customer: 'Public portal, saved by customer',
  customer_obtained: 'Obtained by customer',
  api: 'Source API',
};
export function retrievalLabel(s: string): string {
  return RETRIEVAL[s] ?? s;
}

const PROPERTY_KIND: Record<string, string> = {
  flat: 'Flat',
  plot: 'Plot',
  independent_house: 'Independent house',
  building: 'Building',
  commercial_unit: 'Commercial unit',
};
export function propertyKindLabel(s: string): string {
  return PROPERTY_KIND[s] ?? s;
}

/** Simple id for idempotency keys. */
export function newKey(): string {
  return crypto.randomUUID();
}
