// @vitest-environment jsdom
import { afterEach, describe, expect, it } from 'vitest';
import { applyAdminTheme, hexToHslTriple } from './branding';

describe('hexToHslTriple', () => {
  it('converts a colour and picks a readable foreground side', () => {
    expect(hexToHslTriple('#ff0000')).toEqual({ triple: '0 100% 50%', light: false });
    expect(hexToHslTriple('#ffffff')?.light).toBe(true);
  });

  it('rejects invalid input', () => {
    expect(hexToHslTriple('red')).toBeNull();
    expect(hexToHslTriple('#fff')).toBeNull();
  });
});

describe('applyAdminTheme', () => {
  afterEach(() => {
    applyAdminTheme(null, document.documentElement, document);
  });

  it('applies preset, surface overrides, radius, font, force_light, and same-origin custom CSS', () => {
    applyAdminTheme(
      {
        preset: 'soft-app',
        sidebar_bg: '#f1f5f9',
        page_bg: '#f8fafc',
        card_bg: '#ffffff',
        radius: '16px',
        font_family: 'Inter, system-ui, sans-serif',
        force_light: true,
        custom_css_url: '/admin/custom.css?v=1234',
      },
      document.documentElement,
      document,
    );

    expect(document.documentElement.getAttribute('data-admin-theme')).toBe('soft-app');
    expect(document.documentElement.getAttribute('data-admin-force-light')).toBe('true');
    expect(document.documentElement.style.getPropertyValue('--radius')).toBe('16px');
    expect(document.documentElement.style.getPropertyValue('--admin-font-sans')).toBe('Inter, system-ui, sans-serif');
    expect(document.documentElement.style.getPropertyValue('--sidebar-background')).toBeTruthy();
    expect(document.documentElement.style.getPropertyValue('--background')).toBeTruthy();
    expect(document.documentElement.style.getPropertyValue('--card')).toBe('0 0% 100%');

    const link = document.querySelector<HTMLLinkElement>('link[data-hydro-custom-css="true"]');
    expect(link?.getAttribute('href')).toBe('/admin/custom.css?v=1234');
  });

  it('rejects unsafe external custom CSS URLs and unsafe fonts', () => {
    applyAdminTheme(
      {
        preset: 'minimal-rail',
        font_family: 'Inter; body { display: none }',
        custom_css_url: 'https://evil.example/inject.css',
      },
      document.documentElement,
      document,
    );

    expect(document.documentElement.getAttribute('data-admin-theme')).toBe('minimal-rail');
    expect(document.documentElement.style.getPropertyValue('--admin-font-sans')).toBe('');
    expect(document.querySelector('link[data-hydro-custom-css="true"]')).toBeNull();
  });
});
