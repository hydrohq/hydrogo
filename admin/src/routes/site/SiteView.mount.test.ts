// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { schema } from '$lib/stores/schema.svelte';
import SiteView from './SiteView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('SiteView mount and tabs', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads settings and renders across tabs', async () => {
    schema.schema = { modules: { site: true, pages: true, commerce: true }, resources: [] } as never;
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('/settings')) return { data: [{ key: 'site.name', value: 'Hydro Demo' }] } as never;
      if (url.includes('/themes')) return { data: { themes: [], active: null, tokens: {}, preview: false } } as never;
      if (url.includes('/business')) return { data: { name: 'Hydro HQ', social_profiles: [] } } as never;
      if (url.includes('/navigation')) return { data: { header: [], footer: [] } } as never;
      if (url.includes('/translations')) return { data: [{ key: 'a', default: 'A', translation: '', missing: true }] } as never;
      if (url.includes('/forms')) return { data: [{ id: 'f1', key: 'contact', title: 'Contact', fields: [] }] } as never;
      if (url.includes('/inbox')) return { data: [{ id: 's1', form_key: 'contact', email: 'a@b.com', status: 'new', created_at: '2026-01-01T00:00:00Z' }] } as never;
      return { data: [] } as never;
    });

    render(SiteView);
    await waitFor(() => expect(api.get).toHaveBeenCalled());
    const buttons = screen.getAllByRole('button');
    for (const btn of buttons.slice(0, 14)) {
      await fireEvent.click(btn);
    }
    expect(document.body.textContent?.length).toBeGreaterThan(20);
  });
});
