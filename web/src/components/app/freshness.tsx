import { Badge } from '@/components/ui/badge';
import { formatDate } from '@/lib/format/date';

/** "N updates waiting" (amber) when a newer copy of the same record exists that you have not unlocked. */
export function Freshness({
  updatesWaiting,
  latestAsOf,
}: {
  updatesWaiting: number;
  latestAsOf: string;
  recordAsOf?: string;
}) {
  if (updatesWaiting > 0) {
    return (
      <Badge tone="amber">
        {updatesWaiting === 1 ? '1 update waiting' : `${updatesWaiting} updates waiting`} · newest{' '}
        {formatDate(latestAsOf)}
      </Badge>
    );
  }
  return null;
}
