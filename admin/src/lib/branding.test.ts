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

describe('app.css dark mode & theme preset specificity', async () => {
  const fsModuleId: string = 'node:fs';
  const fs = await import(/* @vite-ignore */ fsModuleId);
  const cssPath = fs.existsSync('src/app.css') ? 'src/app.css' : 'admin/src/app.css';
  const css: string = fs.readFileSync(cssPath, 'utf8');

  it('binds Tailwind dark: variant to .dark class and sets color-scheme tokens', () => {
    expect(css).toContain('@custom-variant dark (&:where(.dark, .dark *));');
    expect(css).toContain(':root.dark {');
    expect(css).toContain('color-scheme: dark;');
  });

  it('scopes light preset palette rules with :not(.dark) so .dark tokens are never overridden', () => {
    expect(css).toContain(':root:not(.dark)[data-admin-theme="soft-app"]');
    expect(css).toContain(':root.dark[data-admin-theme="soft-app"]');
    expect(css).toContain(':root:not(.dark)[data-admin-theme="minimal-rail"]');
    expect(css).toContain(':root.dark[data-admin-theme="minimal-rail"]');

    for (const preset of ['soft-app', 'minimal-rail']) {
      const unscopedRe = new RegExp(`:root\\[data-admin-theme="${preset}"\\]\\s*\\{([^}]*)\\}`, 'g');
      const matches = [...css.matchAll(unscopedRe)];
      expect(matches.length).toBeGreaterThan(0);
      for (const m of matches) {
        const body = m[1];
        for (const token of ['--foreground', '--background', '--card', '--muted', '--accent', '--sidebar-foreground']) {
          expect(body).not.toContain(token);
        }
      }
    }
  });
});
