export type DateBucketKey = 'today' | 'yesterday' | 'this_week' | 'unknown' | string;

export function dateBucketKey(iso: string, now: Date = new Date()): DateBucketKey {
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return 'unknown';

  const startOfToday = new Date(now.getFullYear(), now.getMonth(), now.getDate()).getTime();
  const startOfTarget = new Date(dt.getFullYear(), dt.getMonth(), dt.getDate()).getTime();
  const diffDays = Math.floor((startOfToday - startOfTarget) / 86_400_000);

  if (diffDays <= 0) return 'today';
  if (diffDays === 1) return 'yesterday';
  if (diffDays < 7) return 'this_week';

  const month = String(dt.getMonth() + 1).padStart(2, '0');
  return `${dt.getFullYear()}-${month}`;
}

export function groupByDateBucket<T extends { at: string }>(
  items: T[],
  now: Date = new Date()
): Array<{ key: DateBucketKey; items: T[] }> {
  const order: DateBucketKey[] = [];
  const buckets = new Map<DateBucketKey, T[]>();

  for (const item of items) {
    const key = dateBucketKey(item.at, now);
    const list = buckets.get(key);
    if (list) {
      list.push(item);
    } else {
      order.push(key);
      buckets.set(key, [item]);
    }
  }

  return order.map((key) => ({ key, items: buckets.get(key) ?? [] }));
}

export function matchesTimelineQuery(text: string, query: string): boolean {
  const q = query.trim().toLowerCase();
  if (!q) return true;
  return text.toLowerCase().includes(q);
}
