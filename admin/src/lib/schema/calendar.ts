import type { CalendarView, Collection, ContentItem } from '$lib/api/types';

export type CalendarSpan = 'day' | 'week' | 'month';

export function makeIdempotencyKey(): string {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID();
  }
  return `hydro-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

/** Returns start of day (UTC) for a Date. */
export function startOfDay(date: Date): Date {
  return new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth(), date.getUTCDate()));
}

/** Computes [from, to) UTC range + ordered day columns for a calendar span. */
export function calendarRange(anchor: Date, span: CalendarSpan): { from: Date; to: Date; days: Date[] } {
  const base = startOfDay(anchor);
  if (span === 'day') {
    const to = new Date(base.getTime() + 86400_000);
    return { from: base, to, days: [base] };
  }
  if (span === 'week') {
    const weekday = (base.getUTCDay() + 6) % 7; // Monday = 0
    const from = new Date(base.getTime() - weekday * 86400_000);
    const days = Array.from({ length: 7 }, (_, i) => new Date(from.getTime() + i * 86400_000));
    const to = new Date(from.getTime() + 7 * 86400_000);
    return { from, to, days };
  }
  const from = new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth(), 1));
  const to = new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + 1, 1));
  const count = Math.round((to.getTime() - from.getTime()) / 86400_000);
  const days = Array.from({ length: count }, (_, i) => new Date(from.getTime() + i * 86400_000));
  return { from, to, days };
}

export function stepAnchor(anchor: Date, span: CalendarSpan, delta: -1 | 1): Date {
  const base = startOfDay(anchor);
  if (span === 'day') return new Date(base.getTime() + delta * 86400_000);
  if (span === 'week') return new Date(base.getTime() + delta * 7 * 86400_000);
  return new Date(Date.UTC(base.getUTCFullYear(), base.getUTCMonth() + delta, 1));
}

export function dayKey(date: Date): string {
  return date.toISOString().slice(0, 10);
}

/**
 * Computes shifted `[starts_at, ends_at]` preserving event duration when moving
 * an event onto `targetDay` (`YYYY-MM-DD`).
 */
export function moveEventToDay(
  item: ContentItem,
  cal: CalendarView,
  targetDay: string
): { startsAt: string; endsAt: string } | null {
  const rawStart = item[cal.starts_at];
  const rawEnd = item[cal.ends_at];
  if (!rawStart || !rawEnd) return null;
  const start = new Date(String(rawStart));
  const end = new Date(String(rawEnd));
  if (Number.isNaN(start.getTime()) || Number.isNaN(end.getTime())) return null;

  const duration = Math.max(end.getTime() - start.getTime(), 15 * 60_000);
  const [y, m, d] = targetDay.split('-').map(Number);
  if (!y || !m || !d) return null;
  const nextStart = new Date(
    Date.UTC(y, m - 1, d, start.getUTCHours(), start.getUTCMinutes(), start.getUTCSeconds())
  );
  const nextEnd = new Date(nextStart.getTime() + duration);
  return { startsAt: nextStart.toISOString(), endsAt: nextEnd.toISOString() };
}

export function calendarEventTitle(
  item: ContentItem,
  cal: CalendarView,
  collection?: Collection
): string {
  const key = cal.title_field || collection?.title_field;
  if (key && item[key] !== undefined && item[key] !== null && item[key] !== '') {
    return String(item[key]);
  }
  return String(item.title || item.name || item.slug || item.id || '');
}
