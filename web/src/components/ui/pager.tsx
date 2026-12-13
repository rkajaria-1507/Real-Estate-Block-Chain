import Link from 'next/link';
import { buttonClass } from './button';

/** Cursor pagination: "Next page" carries the API's nextCursor; "First page" drops it. */
export function Pager({
  basePath,
  params,
  nextCursor,
  hasCursor,
}: {
  basePath: string;
  params?: Record<string, string | undefined>;
  nextCursor: string | null | undefined;
  hasCursor: boolean;
}) {
  if (!nextCursor && !hasCursor) return null;
  const qs = (cursor?: string) => {
    const sp = new URLSearchParams();
    for (const [k, v] of Object.entries(params ?? {})) if (v) sp.set(k, v);
    if (cursor) sp.set('cursor', cursor);
    const s = sp.toString();
    return s ? `${basePath}?${s}` : basePath;
  };
  return (
    <nav aria-label="Pages" className="flex items-center justify-between gap-2 pt-4">
      {hasCursor ? (
        <Link href={qs()} className={buttonClass('ghost', 'sm')}>
          ← First page
        </Link>
      ) : (
        <span />
      )}
      {nextCursor ? (
        <Link href={qs(nextCursor)} className={buttonClass('secondary', 'sm')}>
          Next page →
        </Link>
      ) : null}
    </nav>
  );
}
