import { api } from '$lib/api/client';
import type { AdminBranding, AdminThemeConfig, ApiResponse } from '$lib/api/types';

function readServerBrandingMeta(): { branding: AdminBranding | null; locale: string | null } {
  if (typeof document === 'undefined') {
    return { branding: null, locale: null };
  }
  const get = (name: string) =>
    document.querySelector<HTMLMetaElement>(`meta[name="${name}"]`)?.content?.trim() || '';
  const name = get('hydro-brand-name');
  const logo_url = get('hydro-brand-logo');
  const color = get('hydro-brand-color');
  const favicon_url = get('hydro-brand-favicon');
  const preset = get('hydro-theme-preset');
  const forceLight = get('hydro-theme-force-light') === 'true';
  const locale = get('hydro-default-locale') || null;
  const customCssEl = document.querySelector<HTMLLinkElement>('link[data-hydro-custom-css="true"]');
  const customCssUrl = customCssEl?.getAttribute('href')?.trim() || '';

  const theme: AdminThemeConfig | undefined =
    preset || forceLight || customCssUrl
      ? {
          ...(preset ? { preset } : {}),
          ...(forceLight ? { force_light: true } : {}),
          ...(customCssUrl ? { custom_css_url: customCssUrl } : {}),
        }
      : undefined;

  if (!name && !logo_url && !color && !favicon_url && !theme) {
    return { branding: null, locale };
  }
  return {
    branding: { name, logo_url, color, favicon_url, theme },
    locale,
  };
}

/** The project's admin name, logo, accent colour, and theme. Seeded from SSR meta tags and refreshed via API. */
class BrandingState {
  branding = $state<AdminBranding | null>(null);
  defaultLocale = $state<string | null>(null);
  oauthProviders = $state<string[]>([]);

  constructor() {
    const initial = readServerBrandingMeta();
    if (initial.branding) {
      this.branding = initial.branding;
    }
    if (initial.locale) {
      this.defaultLocale = initial.locale;
    }
  }

  async load(): Promise<void> {
    try {
      const res = await api.get<ApiResponse<AdminBranding & { default_locale?: string; oauth_providers?: string[] }>>('/api/v1/admin/branding');
      if (res?.data) {
        this.branding = {
          name: res.data.name,
          logo_url: res.data.logo_url,
          color: res.data.color,
          favicon_url: res.data.favicon_url || '',
          theme: res.data.theme,
        };
        this.defaultLocale = res.data.default_locale || null;
        this.oauthProviders = Array.isArray(res.data.oauth_providers) ? res.data.oauth_providers : [];
      }
    } catch {
      // Branding is cosmetic: the HydroGo defaults apply when it cannot load.
    }
  }

  /** Called after Site settings are saved so the panel updates without a reload. */
  set(branding: AdminBranding) {
    this.branding = {
      ...branding,
      theme: branding.theme ?? this.branding?.theme,
    };
  }
}

export const brandingStore = new BrandingState();
