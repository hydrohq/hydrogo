import { describe, expect, it } from 'vitest';
import { formatExactDecimal } from './formatExactDecimal';

describe('formatExactDecimal', () => {
  it('preserves high-precision *big.Rat decimals without float64 drift', () => {
    expect(formatExactDecimal('9007199254740993.25')).toBe('9,007,199,254,740,993.25');
    expect(formatExactDecimal('0.30')).toBe('0.30');
    expect(formatExactDecimal('-1250.5', { format: 'currency', currency: 'TRY' })).toBe('-₺1,250.50');
    expect(formatExactDecimal('1234.567', { format: 'currency', currency: 'USD', decimals: 2 })).toBe('$1,234.57');
    expect(formatExactDecimal('99.95', { format: 'currency', currency: 'CAD', decimals: 2 })).toBe('99.95 CAD');
    expect(formatExactDecimal('12.5', { format: 'percent', decimals: 1 })).toBe('12.5%');
  });
});
