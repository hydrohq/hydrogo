export type ExactValueFormat = 'number' | 'currency' | 'percent' | string;

export interface FormatExactOptions {
  format?: ExactValueFormat;
  currency?: string;
  decimals?: number;
}

const CURRENCY_SYMBOLS: Record<string, string> = {
  USD: '$',
  EUR: '€',
  GBP: '£',
  TRY: '₺',
};

function groupThousands(intDigits: string): string {
  const digits = intDigits.replace(/^0+(?=\d)/, '') || '0';
  let out = '';
  for (let i = 0; i < digits.length; i++) {
    const revIdx = digits.length - i;
    if (i > 0 && revIdx % 3 === 0) {
      out += ',';
    }
    out += digits[i];
  }
  return out;
}

function roundDecimalDigits(intDigits: string, fracDigits: string, scale: number): { intDigits: string; fracDigits: string } {
  if (scale <= 0) {
    // Round half-up using first fractional digit if >= 5.
    if (fracDigits.length > 0 && fracDigits[0] >= '5') {
      return { intDigits: incrementDigits(intDigits), fracDigits: '' };
    }
    return { intDigits, fracDigits: '' };
  }
  if (fracDigits.length <= scale) {
    return { intDigits, fracDigits: fracDigits.padEnd(scale, '0') };
  }
  const kept = fracDigits.slice(0, scale);
  const nextDigit = fracDigits[scale];
  if (nextDigit >= '5') {
    const bumped = incrementDigits(intDigits + kept);
    const splitAt = bumped.length - scale;
    return {
      intDigits: bumped.slice(0, splitAt),
      fracDigits: bumped.slice(splitAt),
    };
  }
  return { intDigits, fracDigits: kept };
}

function incrementDigits(digits: string): string {
  const arr = digits.split('').map((c) => Number(c));
  let carry = 1;
  for (let i = arr.length - 1; i >= 0 && carry > 0; i--) {
    const sum = arr[i] + carry;
    arr[i] = sum % 10;
    carry = Math.floor(sum / 10);
  }
  if (carry > 0) {
    arr.unshift(carry);
  }
  return arr.join('');
}

/**
 * Formats an exact decimal string returned by the Go *big.Rat Aggregate API
 * without converting through float64.
 */
export function formatExactDecimal(raw: string | number | null | undefined, options: FormatExactOptions = {}): string {
  if (raw === null || raw === undefined || raw === '') return '0';
  const text = String(raw).trim();
  const match = /^([+-]?)(\d+)(?:\.(\d+))?$/.exec(text);
  if (!match) return text;

  const negative = match[1] === '-';
  let intPart = match[2];
  let fracPart = match[3] || '';
  const fmt = (options.format || 'number').toLowerCase();

  let targetDecimals = options.decimals;
  if (targetDecimals === undefined && fmt === 'currency') {
    targetDecimals = 2;
  }

  if (typeof targetDecimals === 'number' && targetDecimals >= 0) {
    const rounded = roundDecimalDigits(intPart, fracPart, targetDecimals);
    intPart = rounded.intDigits;
    fracPart = rounded.fracDigits;
  }

  const grouped = groupThousands(intPart);
  const sign = negative && (grouped !== '0' || /[1-9]/.test(fracPart)) ? '-' : '';
  const numStr = fracPart ? `${sign}${grouped}.${fracPart}` : `${sign}${grouped}`;

  if (fmt === 'percent') {
    return `${numStr}%`;
  }
  if (fmt === 'currency') {
    const code = (options.currency || '').toUpperCase().trim();
    if (!code) return numStr;
    const sym = CURRENCY_SYMBOLS[code];
    return sym ? `${sign}${sym}${grouped}${fracPart ? '.' + fracPart : ''}` : `${numStr} ${code}`;
  }
  return numStr;
}

/** Converts an exact decimal string safely for relative SVG chart bar heights/angles. */
export function exactToPlotMagnitude(raw: string | number | null | undefined): number {
  if (raw === null || raw === undefined || raw === '') return 0;
  const n = Number(raw);
  return Number.isFinite(n) ? n : 0;
}
