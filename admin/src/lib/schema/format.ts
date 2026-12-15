// Display and input helpers for date, datetime and date-like field values.
// The API stores UTC and presents datetime-local style strings without a
// zone ("2026-12-15T09:00"); lists, cards, activity and print links should
// show a readable date instead of that raw ISO spelling.

const DATE_TIME_RE = /^(\d{4}-\d{2}-\d{2})[T ](\d{2}:\d{2})(?::(\d{2}))?/;

/** Normalizes an API/ISO datetime to the value a datetime-local input reads (UTC, no zone). */
export function toDateTimeLocalValue(value: unknown): string {
  if (value === null || value === undefined) return '';
  const text = String(value).trim();
  if (!text) return '';
  const hasZone = /(?:Z|[+-]\d{2}:?\d{2})$/i.test(text);
  const date = new Date(text);
  if (hasZone && !Number.isNaN(date.getTime())) {
    const pad = (n: number) => String(n).padStart(2, '0');
    const base = `${date.getUTCFullYear()}-${pad(date.getUTCMonth() + 1)}-${pad(date.getUTCDate())}T${pad(date.getUTCHours())}:${pad(date.getUTCMinutes())}`;
    return date.getUTCSeconds() || date.getUTCMilliseconds() ? `${base}:${pad(date.getUTCSeconds())}` : base;
  }
  const match = text.match(DATE_TIME_RE);
  if (match) {
    return match[3] && match[3] !== '00' ? `${match[1]}T${match[2]}:${match[3]}` : `${match[1]}T${match[2]}`;
  }
  return text;
}

/** Step for datetime-local: 1 second when the value really has seconds, else the default minute step. */
export function dateTimeInputStep(value: unknown): string | undefined {
  const match = String(value ?? '').match(DATE_TIME_RE);
  return match?.[3] && match[3] !== '00' ? '1' : undefined;
}

/** Human readable datetime for lists, cards and activity diffs. */
export function formatDateTime(value: unknown): string {
  if (value === null || value === undefined || value === '') return '';
  if (typeof value !== 'string') return String(value);
  const text = value.trim();
  const match = text.match(DATE_TIME_RE);
  if (!match) return text;
  const hasZone = /(?:Z|[+-]\d{2}:?\d{2})$/i.test(text);
  const iso = hasZone ? text : `${match[1]}T${match[2]}${match[3] ? `:${match[3]}` : ':00'}Z`;
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return text;
  try {
    return new Intl.DateTimeFormat(undefined, {
      year: 'numeric',
      month: 'short',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      timeZone: hasZone ? undefined : 'UTC',
    }).format(date);
  } catch {
    return text;
  }
}

/** True when a raw value looks like a datetime/date string. */
export function isDateTimeString(value: unknown): boolean {
  return typeof value === 'string' && DATE_TIME_RE.test(value.trim());
}

/** Formats a field value for a table cell or badge, keeping arbitrary values intact. */
export function formatFieldCell(kind: string | undefined, widget: string | undefined, value: unknown): string {
  if (value === null || value === undefined || value === '') return '—';
  if (kind === 'datetime' || widget === 'datetime-local') {
    return formatDateTime(value) || '—';
  }
  if (kind === 'date' && typeof value === 'string' && /^\d{4}-\d{2}-\d{2}/.test(value)) {
    return value.slice(0, 10);
  }
  return String(value);
}
