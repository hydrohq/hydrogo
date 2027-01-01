// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '$lib/api/client';
import { brandingStore } from './branding.svelte';

describe('brandingStore', () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it('loads branding from API and supports set()', async () => {
    vi.spyOn(api, 'get').mockResolvedValueOnce({
      data: {
        name: 'Acme CMS',
        logo_url: '/logo.png',
        color: '#112233',
        favicon_url: '/fav.ico',
        default_locale: 'tr',
        oauth_providers: ['github'],
        theme: { preset: 'soft-app' },
      },
    } as never);

    await brandingStore.load();
    expect(brandingStore.branding?.name).toBe('Acme CMS');
    expect(brandingStore.defaultLocale).toBe('tr');
    expect(brandingStore.oauthProviders).toEqual(['github']);

    brandingStore.set({ name: 'New Brand', logo_url: '', color: '#000', favicon_url: '' });
    expect(brandingStore.branding?.name).toBe('New Brand');
    expect(brandingStore.branding?.theme?.preset).toBe('soft-app');
  });

  it('swallows API errors gracefully', async () => {
    vi.spyOn(api, 'get').mockRejectedValueOnce(new Error('offline'));
    await expect(brandingStore.load()).resolves.toBeUndefined();
  });
});
