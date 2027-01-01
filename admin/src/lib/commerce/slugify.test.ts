import { describe, expect, it } from 'vitest';
import { slugify } from './slugify';

describe('slugify', () => {
  it('returns empty string for empty input', () => {
    expect(slugify('')).toBe('');
  });

  it('transliterates Turkish characters and collapses punctuation', () => {
    expect(slugify('Şekerleme & Çikolata — IĞDIR Ürünü!')).toBe('sekerleme-cikolata-igdir-urunu');
    expect(slugify('Özel İndirim')).toBe('ozel-indirim');
  });

  it('trims leading and trailing hyphens', () => {
    expect(slugify('---Hello World---')).toBe('hello-world');
    expect(slugify('   ***   ')).toBe('');
  });
});
