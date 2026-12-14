import { Skeleton } from '@/components/ui/misc';

export default function Loading() {
  return (
    <div role="status" aria-label="Loading" className="space-y-8">
      <div className="border-rule space-y-3 border-b pb-6">
        <Skeleton className="h-3 w-32" />
        <Skeleton className="h-9 w-72" />
        <Skeleton className="h-4 w-96 max-w-full" />
      </div>
      <div className="space-y-3">
        {Array.from({ length: 6 }, (_, i) => (
          <Skeleton key={i} className="h-14 w-full" />
        ))}
      </div>
      <span className="sr-only">Loading…</span>
    </div>
  );
}
