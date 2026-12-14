import type { AdminThemeConfig } from '$lib/api/types';

export interface Branding {
  name: string;
  logo_url: string;
  color: string;
  favicon_url?: string;
  theme?: AdminThemeConfig;
}

/** Converts #rrggbb to HSL components and light flag. */
function hexToHslComponents(hex: string): { triple: string; light: boolean; h: number; s: number; l: number } | null {
  const m = /^#([0-9a-f]{6})$/i.exec((hex || '').trim());
  if (!m) return null;
  const n = parseInt(m[1], 16);
  const r = ((n >> 16) & 255) / 255;
  const g = ((n >> 8) & 255) / 255;
  const b = (n & 255) / 255;
  const max = Math.max(r, g, b);
  const min = Math.min(r, g, b);
  const l = (max + min) / 2;
  const d = max - min;
  let h = 0;
  let s = 0;
  if (d !== 0) {
    s = d / (1 - Math.abs(2 * l - 1));
    if (max === r) h = ((g - b) / d) % 6;
    else if (max === g) h = (b - r) / d + 2;
    else h = (r - g) / d + 4;
    h = (h * 60 + 360) % 360;
  }
  const hDeg = Math.round(h);
  const sPct = Math.round(s * 100);
  const lPct = Math.round(l * 100);
  return { triple: `${hDeg} ${sPct}% ${lPct}%`, light: l > 0.6, h: hDeg, s: sPct, l: lPct };
}

/** Converts #rrggbb to the "h s% l%" triple the theme variables use. */
export function hexToHslTriple(hex: string): { triple: string; light: boolean } | null {
  const parsed = hexToHslComponents(hex);
  if (!parsed) return null;
  return { triple: parsed.triple, light: parsed.light };
}

/** Applies the accent colour to the theme, or restores the defaults. */
export function applyBrandColor(color: string | undefined, root: HTMLElement = document.documentElement) {
  const parsed = color ? hexToHslTriple(color) : null;
  if (!parsed) {
    root.style.removeProperty('--primary');
    root.style.removeProperty('--primary-foreground');
    return;
  }
  root.style.setProperty('--primary', parsed.triple);
  root.style.setProperty('--primary-foreground', parsed.light ? '240 6% 10%' : '0 0% 98%');
}

const BASE_PREFIX = (import.meta.env.BASE_URL || '/admin/').replace(/\/+$/, '') || '/admin';
const DEFAULT_ADMIN_FAVICON = `${BASE_PREFIX}/favicon.svg`;

/** Applies the storefront/custom favicon to the admin document, or restores the default. */
export function applyBrandFavicon(faviconUrl: string | undefined, doc: Document = document) {
  const href = (faviconUrl || '').trim() || DEFAULT_ADMIN_FAVICON;
  const cleanPath = href.split('?')[0].split('#')[0].toLowerCase();
  const mime = cleanPath.endsWith('.svg')
    ? 'image/svg+xml'
    : cleanPath.endsWith('.png')
      ? 'image/png'
      : cleanPath.endsWith('.ico')
        ? 'image/x-icon'
        : '';

  let link = doc.querySelector<HTMLLinkElement>('link[rel="icon"]');
  if (!link) {
    link = doc.createElement('link');
    link.rel = 'icon';
    doc.head.appendChild(link);
  }
  if (mime) {
    link.type = mime;
  } else {
    link.removeAttribute('type');
  }
  link.href = href;
}

const SAFE_RADIUS_RE = /^[0-9]+(\.[0-9]+)?(px|rem|em)$/;

function shiftLightness(parsed: { h: number; s: number; l: number }, delta: number): string {
  const nextL = Math.max(0, Math.min(100, parsed.l + delta));
  return `${parsed.h} ${parsed.s}% ${nextL}%`;
}

/** Applies admin_theme presets, surface/token overrides, force-light flag, and custom CSS link. */
export function applyAdminTheme(
  themeCfg: AdminThemeConfig | undefined | null,
  root: HTMLElement = document.documentElement,
  doc: Document = document,
) {
  const preset = (themeCfg?.preset || '').trim().toLowerCase();
  if (preset && preset !== 'default') {
    root.setAttribute('data-admin-theme', preset);
  } else {
    root.removeAttribute('data-admin-theme');
  }

  if (themeCfg?.force_light) {
    root.setAttribute('data-admin-force-light', 'true');
  } else {
    root.removeAttribute('data-admin-force-light');
  }

  const sidebarParsed = themeCfg?.sidebar_bg ? hexToHslComponents(themeCfg.sidebar_bg) : null;
  if (sidebarParsed) {
    root.style.setProperty('--sidebar-background', sidebarParsed.triple);
    root.style.setProperty('--sidebar-foreground', sidebarParsed.light ? '240 6% 14%' : '0 0% 94%');
    root.style.setProperty('--sidebar-accent', shiftLightness(sidebarParsed, sidebarParsed.light ? -5 : 7));
    root.style.setProperty('--sidebar-accent-foreground', sidebarParsed.light ? '240 6% 10%' : '0 0% 98%');
    root.style.setProperty('--sidebar-border', shiftLightness(sidebarParsed, sidebarParsed.light ? -8 : 10));
  } else {
    for (const prop of ['--sidebar-background', '--sidebar-foreground', '--sidebar-accent', '--sidebar-accent-foreground', '--sidebar-border']) {
      root.style.removeProperty(prop);
    }
  }

  const pageParsed = themeCfg?.page_bg ? hexToHslComponents(themeCfg.page_bg) : null;
  if (pageParsed) {
    root.style.setProperty('--background', pageParsed.triple);
    root.style.setProperty('--foreground', pageParsed.light ? '240 6% 10%' : '0 0% 94%');
    root.style.setProperty('--muted', shiftLightness(pageParsed, pageParsed.light ? -3 : 6));
    root.style.setProperty('--muted-foreground', pageParsed.light ? '240 4% 44%' : '240 4% 62%');
    root.style.setProperty('--border', shiftLightness(pageParsed, pageParsed.light ? -8 : 10));
  } else {
    for (const prop of ['--background', '--foreground', '--muted', '--muted-foreground', '--border']) {
      root.style.removeProperty(prop);
    }
  }

  const cardParsed = themeCfg?.card_bg ? hexToHslComponents(themeCfg.card_bg) : null;
  if (cardParsed) {
    root.style.setProperty('--card', cardParsed.triple);
    root.style.setProperty('--card-foreground', cardParsed.light ? '240 6% 10%' : '0 0% 94%');
    root.style.setProperty('--popover', cardParsed.triple);
    root.style.setProperty('--popover-foreground', cardParsed.light ? '240 6% 10%' : '0 0% 94%');
  } else {
    for (const prop of ['--card', '--card-foreground', '--popover', '--popover-foreground']) {
      root.style.removeProperty(prop);
    }
  }

  const radius = (themeCfg?.radius || '').trim();
  if (radius && SAFE_RADIUS_RE.test(radius)) {
    root.style.setProperty('--radius', radius);
  } else {
    root.style.removeProperty('--radius');
  }

  const font = (themeCfg?.font_family || '').trim();
  if (font && font.length <= 200 && !/[;{}<>"\r\n]/.test(font) && !/url\(|expression\(/i.test(font)) {
    root.style.setProperty('--admin-font-sans', font);
  } else {
    root.style.removeProperty('--admin-font-sans');
  }

  const customCSS = (themeCfg?.custom_css_url || '').trim();
  const safeCustomCSS =
    customCSS.startsWith('/admin/') && !/[\r\n"<>]/.test(customCSS) ? customCSS : '';
  const existing = doc.querySelector<HTMLLinkElement>('link[data-hydro-custom-css="true"]');
  if (safeCustomCSS) {
    if (existing) {
      if (existing.getAttribute('href') !== safeCustomCSS) {
        existing.setAttribute('href', safeCustomCSS);
      }
    } else if (doc.head) {
      const link = doc.createElement('link');
      link.rel = 'stylesheet';
      link.setAttribute('data-hydro-custom-css', 'true');
      link.setAttribute('href', safeCustomCSS);
      doc.head.appendChild(link);
    }
  } else if (existing) {
    existing.remove();
  }
}
