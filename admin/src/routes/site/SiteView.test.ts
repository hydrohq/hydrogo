import { describe, expect, it } from 'vitest';
import {
  amountInputToCents,
  centsToAmountInput,
  dirtyTranslationValues,
  mapTranslationRows,
  mergeSocialPlatforms,
  normalizeInternalHref,
  normalizeSocialUrl,
} from './siteHelpers';

describe('site settings helpers', () => {
  it('merges empty social profile list against supported platforms without dropping inputs', () => {
    const merged = mergeSocialPlatforms(['instagram', 'twitter_x', 'github'], []);
    expect(merged).toEqual([
      { platform: 'instagram', url: '' },
      { platform: 'twitter_x', url: '' },
      { platform: 'github', url: '' },
    ]);
  });

  it('merges saved social URLs onto platform order', () => {
    const merged = mergeSocialPlatforms(
      ['instagram', 'tiktok', 'twitter_x'],
      [{ platform: 'instagram', url: 'https://www.instagram.com/atelier' }],
    );
    expect(merged).toEqual([
      { platform: 'instagram', url: 'https://www.instagram.com/atelier' },
      { platform: 'tiktok', url: '' },
      { platform: 'twitter_x', url: '' },
    ]);
  });

  it('normalizes social URLs by upgrading http and stripping tracking params', () => {
    expect(normalizeSocialUrl(' http://www.instagram.com/atelier/?igsh=abc#top ')).toBe(
      'https://www.instagram.com/atelier/',
    );
    expect(normalizeSocialUrl('')).toBe('');
  });

  it('maps backend translation rows and extracts only dirty changes', () => {
    const rows = mapTranslationRows([
      { key: 'admin.dashboard', default: 'Dashboard', translation: 'Dashboard', missing: false },
      { key: 'admin.orders', default: 'Orders', translation: '', missing: true },
    ]);
    expect(rows[0].translation).toBe('Dashboard');
    expect(dirtyTranslationValues(rows)).toEqual({});

    rows[1].translation = 'Siparişler';
    expect(dirtyTranslationValues(rows)).toEqual({ 'admin.orders': 'Siparişler' });
  });

  it('normalizes relative navigation hrefs to start with slash', () => {
    expect(normalizeInternalHref('kategori/kemerler')).toBe('/kategori/kemerler');
    expect(normalizeInternalHref('/urunler')).toBe('/urunler');
    expect(normalizeInternalHref('https://example.com')).toBe('https://example.com');
  });

  it('formats cents for UI inputs and parses decimal TL amounts back to cents', () => {
    expect(centsToAmountInput(16000)).toBe('160');
    expect(centsToAmountInput('250000')).toBe('2500');
    expect(centsToAmountInput(16050)).toBe('160.50');
    expect(centsToAmountInput(0)).toBe('0');
    expect(centsToAmountInput('')).toBe('');
    expect(centsToAmountInput(null)).toBe('');

    expect(amountInputToCents('160')).toEqual({ ok: true, value: '16000' });
    expect(amountInputToCents('160,50')).toEqual({ ok: true, value: '16050' });
    expect(amountInputToCents('160.5')).toEqual({ ok: true, value: '16050' });
    expect(amountInputToCents('2500')).toEqual({ ok: true, value: '250000' });
    expect(amountInputToCents('0')).toEqual({ ok: true, value: '0' });
    expect(amountInputToCents('   ')).toEqual({ ok: true, value: '' });
    expect(amountInputToCents('-10')).toEqual({ ok: false });
    expect(amountInputToCents('abc')).toEqual({ ok: false });
    expect(amountInputToCents('12.345')).toEqual({ ok: false });
  });
});
