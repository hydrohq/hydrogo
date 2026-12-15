import { describe, expect, it } from 'vitest';
import { dateTimeInputStep, formatDateTime, formatFieldCell, toDateTimeLocalValue } from './format';

describe('datetime field formatting', () => {
  it('normalizes ISO values with zones and seconds to datetime-local input values', () => {
    expect(toDateTimeLocalValue('2026-12-20T09:00:00Z')).toBe('2026-12-20T09:00');
    expect(toDateTimeLocalValue('2026-12-20T12:00:30+03:00')).toBe('2026-12-20T09:00:30');
    expect(toDateTimeLocalValue('2026-12-20T09:00:30')).toBe('2026-12-20T09:00:30');
    expect(dateTimeInputStep('2026-12-20T09:00:30')).toBe('1');
    expect(dateTimeInputStep('2026-12-20T09:00')).toBeUndefined();
  });

  it('formats datetime cells for people instead of raw ISO', () => {
    const shown = formatDateTime('2026-12-20T09:00');
    expect(shown).not.toBe('2026-12-20T09:00');
    expect(shown).not.toContain('T');
    expect(shown).toMatch(/2026/);
    expect(formatFieldCell('datetime', undefined, '2026-12-20T09:00')).toBe(shown);
    expect(formatFieldCell('select', undefined, 'active')).toBe('active');
  });
});
