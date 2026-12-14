import { Badge, type Tone } from '@/components/ui/badge';
import { searchStatusLabel, submissionStatusLabel } from '@/lib/format/text';

const SUB_TONE: Record<string, Tone> = {
  draft: 'outline',
  submitted: 'neutral',
  in_review: 'brand',
  needs_info: 'amber',
  accepted: 'success',
  rejected: 'danger',
  withdrawn: 'neutral',
};
const SEARCH_TONE: Record<string, Tone> = {
  open: 'neutral',
  sourcing: 'brand',
  fulfilled: 'success',
  not_found: 'amber',
  cancelled: 'neutral',
};

export function SubmissionStatusBadge({ status }: { status: string }) {
  return <Badge tone={SUB_TONE[status] ?? 'neutral'}>{submissionStatusLabel(status)}</Badge>;
}

export function SearchStatusBadge({ status }: { status: string }) {
  return <Badge tone={SEARCH_TONE[status] ?? 'neutral'}>{searchStatusLabel(status)}</Badge>;
}
