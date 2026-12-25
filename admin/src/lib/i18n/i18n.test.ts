/// <reference types="vite/client" />
import { describe, expect, it, vi } from 'vitest';
import { en } from './en';
import { tr } from './tr';
import { LOCALES, SUPPORTED_LOCALES, i18n, interpolate, isLocale, isRTLLocale, pickUserChoice, registerMessages, resolveLocale, tKey } from './index.svelte';
import { registerAdminExtension, resetRuntimeExtensionsForTest } from '$lib/extensions/registry';

describe('admin i18n', () => {
  it('has the same keys in every catalog', () => {
    const expectedKeys = Object.keys(en).sort();
    expect(Object.keys(tr).sort()).toEqual(expectedKeys);

    const localeFiles = import.meta.glob('./locales/*.json', { eager: true }) as Record<string, { default: Record<string, string> }>;
    for (const loc of SUPPORTED_LOCALES) {
      if (loc === 'en' || loc === 'tr') continue;
      const mod = localeFiles[`./locales/${loc}.json`];
      expect(mod, `missing locale file ./locales/${loc}.json`).toBeDefined();
      expect(Object.keys(mod.default).sort(), `keys mismatch for ${loc}`).toEqual(expectedKeys);
    }
  });

  it('fills the site lock banner count in every language', () => {
    const localeFiles = import.meta.glob('./locales/*.json', { eager: true }) as Record<string, { default: Record<string, string> }>;
    const catalogs: Record<string, string>[] = [en, tr];
    for (const loc of SUPPORTED_LOCALES) {
      if (loc === 'en' || loc === 'tr') continue;
      catalogs.push(localeFiles[`./locales/${loc}.json`].default);
    }
    for (const catalog of catalogs) {
      const text = interpolate(catalog['site.lock.banner'], { count: 2 });
      expect(text).not.toContain('{count}');
      expect(text).toContain('2');
    }
  });

  it('defines every key in exactly one area file', () => {
    const areas = import.meta.glob('./messages/*.ts', { eager: true }) as Record<string, { en: object }>;
    const seen = new Set<string>();
    for (const [file, mod] of Object.entries(areas)) {
      for (const key of Object.keys(mod.en)) {
        expect(seen.has(key), `${key} duplicated in ${file}`).toBe(false);
        seen.add(key);
      }
    }
    expect(seen.size).toBe(Object.keys(en).length);
  });

  it('keeps placeholders identical across all 13 languages', () => {
    const placeholders = (text: string) => (text.match(/\{\w+\}/g) ?? []).sort();
    const localeFiles = import.meta.glob('./locales/*.json', { eager: true }) as Record<string, { default: Record<string, string> }>;

    for (const key of Object.keys(en) as (keyof typeof en)[]) {
      const expected = placeholders(en[key]);
      expect(placeholders(tr[key]), `tr:${key}`).toEqual(expected);
      for (const loc of SUPPORTED_LOCALES) {
        if (loc === 'en' || loc === 'tr') continue;
        const catalog = localeFiles[`./locales/${loc}.json`].default;
        expect(catalog[key]?.trim().length, `empty value ${loc}:${key}`).toBeGreaterThan(0);
        expect(placeholders(catalog[key]), `${loc}:${key}`).toEqual(expected);
      }
    }
  });

  it('prefers the user choice, then the project default', () => {
    expect(resolveLocale('tr', 'en')).toBe('tr');
    expect(resolveLocale(null, 'tr')).toBe('tr');
    expect(resolveLocale('xx', 'tr')).toBe('tr');
    vi.stubGlobal('navigator', { language: 'en-US' });
    expect(resolveLocale(null, 'xx')).toBe('en');
    vi.stubGlobal('navigator', { language: 'tr-TR' });
    expect(resolveLocale(null, 'xx')).toBe('tr');
    vi.stubGlobal('navigator', { language: 'de-DE' });
    expect(resolveLocale(null, 'xx')).toBe('de');
    vi.stubGlobal('navigator', { language: 'ar-SA' });
    expect(resolveLocale(null, 'xx')).toBe('ar');
    vi.stubGlobal('navigator', { language: 'pt-BR' });
    expect(resolveLocale(null, 'xx')).toBe('pt');
    vi.unstubAllGlobals();
  });

  it('prefers the server-saved language over the browser copy', () => {
    expect(pickUserChoice('tr', 'en')).toBe('tr');
    expect(pickUserChoice(null, 'en')).toBe('en');
    expect(pickUserChoice(undefined, 'tr')).toBe('tr');
    expect(pickUserChoice('xx', 'tr')).toBe('tr');
    expect(pickUserChoice(null, null)).toBeNull();
    expect(resolveLocale(pickUserChoice(null, null), 'tr')).toBe('tr');
  });

  it('interpolates named parameters and leaves unknown ones', () => {
    expect(interpolate('Active ({count})', { count: 3 })).toBe('Active (3)');
    expect(interpolate('Hi {name}', {})).toBe('Hi {name}');
  });

  it('validates locale codes and RTL metadata', () => {
    expect(LOCALES).toHaveLength(13);
    expect(isLocale('en')).toBe(true);
    expect(isLocale('de')).toBe(true);
    expect(isLocale('ar')).toBe(true);
    expect(isLocale('xx')).toBe(false);
    expect(isRTLLocale('ar')).toBe(true);
    expect(isRTLLocale('en')).toBe(false);
  });

  it('registers custom extension messages without overriding core keys', () => {
    resetRuntimeExtensionsForTest();
    const prev = i18n.locale;
    i18n.locale = 'tr';
    registerMessages('en', { 'ext.greeting': 'Hello {name}', 'nav.dashboard': 'Override Attempt' });
    registerMessages('tr', { 'ext.greeting': 'Merhaba {name}' });

    expect(tKey('ext.greeting', { name: 'Arda' })).toBe('Merhaba Arda');
    expect(tKey('nav.dashboard')).toBe('Panel');

    registerAdminExtension({
      id: 'billing_ext',
      messages: {
        en: { 'billing.title': 'Billing Hub' },
      },
    });
    // Falls back to extension's en catalog when tr is missing.
    expect(tKey('billing.title')).toBe('Billing Hub');
    expect(tKey('billing.unknown')).toBe('billing.unknown');

    i18n.locale = prev;
    resetRuntimeExtensionsForTest();
  });
});
