// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { dateBucketKey, groupByDateBucket, matchesTimelineQuery } from './timelineGroups';

describe('timelineGroups', () => {
  const now = new Date(2026, 11, 25, 14, 0, 0); // Dec 25, 2026

  it('classifies dates into today, yesterday, this_week, YYYY-MM, and unknown', () => {
    expect(dateBucketKey(new Date(2026, 11, 25, 9, 0, 0).toISOString(), now)).toBe('today');
    expect(dateBucketKey(new Date(2026, 11, 24, 18, 0, 0).toISOString(), now)).toBe('yesterday');
    expect(dateBucketKey(new Date(2026, 11, 20, 12, 0, 0).toISOString(), now)).toBe('this_week');
    expect(dateBucketKey(new Date(2026, 10, 10, 12, 0, 0).toISOString(), now)).toBe('2026-11');
    expect(dateBucketKey('not-a-date', now)).toBe('unknown');
  });

  it('groups items while preserving input order', () => {
    const items = [
      { id: '1', at: new Date(2026, 11, 25, 12, 0, 0).toISOString() },
      { id: '2', at: new Date(2026, 11, 25, 8, 0, 0).toISOString() },
      { id: '3', at: new Date(2026, 11, 24, 15, 0, 0).toISOString() },
      { id: '4', at: new Date(2026, 9, 5, 10, 0, 0).toISOString() },
    ];
    const groups = groupByDateBucket(items, now);
    expect(groups.map((g) => [g.key, g.items.map((x) => x.id)])).toEqual([
      ['today', ['1', '2']],
      ['yesterday', ['3']],
      ['2026-10', ['4']],
    ]);
  });

  it('matches timeline queries case-insensitively', () => {
    expect(matchesTimelineQuery('Follow up with Acme', 'acme')).toBe(true);
    expect(matchesTimelineQuery('Follow up with Acme', '   ')).toBe(true);
    expect(matchesTimelineQuery('Follow up with Acme', 'invoice')).toBe(false);
  });
});
