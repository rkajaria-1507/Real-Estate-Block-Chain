const TZ = 'Asia/Kolkata';
const LOCALE = 'en-IN';

const dateFmt = new Intl.DateTimeFormat(LOCALE, {
  timeZone: TZ,
  day: 'numeric',
  month: 'short',
  year: 'numeric',
});
const dateTimeFmt = new Intl.DateTimeFormat(LOCALE, {
  timeZone: TZ,
  day: 'numeric',
  month: 'short',
  year: 'numeric',
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
});
const timeFmt = new Intl.DateTimeFormat(LOCALE, {
  timeZone: TZ,
  hour: '2-digit',
  minute: '2-digit',
  hour12: false,
});

function parse(value: string | Date): Date | null {
  if (value instanceof Date) return Number.isNaN(value.getTime()) ? null : value;
  // A plain record date (YYYY-MM-DD) is a calendar date, not an instant: pin it to noon IST.
  const d = /^\d{4}-\d{2}-\d{2}$/.test(value) ? new Date(`${value}T12:00:00+05:30`) : new Date(value);
  return Number.isNaN(d.getTime()) ? null : d;
}

/** "7 Jan 2027" in Kolkata time. */
export function formatDate(value: string | Date | null | undefined): string {
  if (!value) return '—';
  const d = parse(value);
  return d ? dateFmt.format(d) : '—';
}

/** "7 Jan 2027, 14:05 IST". */
export function formatDateTime(value: string | Date | null | undefined): string {
  if (!value) return '—';
  const d = parse(value);
  return d ? `${dateTimeFmt.format(d)} IST` : '—';
}

export function formatTime(value: string | Date): string {
  const d = parse(value);
  return d ? timeFmt.format(d) : '—';
}

/** "3 days ago", "in 2 days", "just now". */
export function formatRelative(value: string | Date | null | undefined, now: Date = new Date()): string {
  if (!value) return '—';
  const d = parse(value);
  if (!d) return '—';
  const diff = d.getTime() - now.getTime();
  const abs = Math.abs(diff);
  const rtf = new Intl.RelativeTimeFormat(LOCALE, { numeric: 'auto' });
  const min = 60_000;
  const hour = 60 * min;
  const day = 24 * hour;
  if (abs < min) return 'just now';
  if (abs < hour) return rtf.format(Math.round(diff / min), 'minute');
  if (abs < day) return rtf.format(Math.round(diff / hour), 'hour');
  if (abs < 30 * day) return rtf.format(Math.round(diff / day), 'day');
  return formatDate(d);
}

/** Today's date in Kolkata as YYYY-MM-DD (for date inputs). */
export function todayIso(now: Date = new Date()): string {
  const parts = new Intl.DateTimeFormat('en-CA', {
    timeZone: TZ,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  }).format(now);
  return parts;
}
