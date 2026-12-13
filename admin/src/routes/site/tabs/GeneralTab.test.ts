// @vitest-environment jsdom
import { render, screen } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';

vi.mock('$lib/api/client', () => ({ api: { get: vi.fn().mockResolvedValue({ data: [] }), post: vi.fn() } }));
vi.mock('$lib/stores/schema.svelte', () => ({ schema: { modules: {}, externalStorefront: false } }));

import GeneralTab from './GeneralTab.svelte';

function renderTab(locks: Record<string, string>) {
  return render(GeneralTab, {
    props: {
      settings: {
        'site.name': 'Acme',
        'site.title': 'Acme title',
        'site.description': '',
        'site.home_path': '/',
        'appearance.logo_url': '',
        'appearance.favicon_url': '',
        'appearance.social_image_url': '',
        'admin.brand_name': 'Acme Admin',
        'admin.brand_logo_url': '',
        'admin.brand_color': ''
      },
      locks,
      saving: false,
      onsubmit: (e: SubmitEvent) => e.preventDefault()
    }
  });
}

describe('GeneralTab config locks', () => {
  it('shows the locked value read-only, with a badge naming the tier', () => {
    renderTab({ 'site.name': 'config.yaml' });

    const name = screen.getByLabelText(/Site name/) as HTMLInputElement;
    expect(name.value).toBe('Acme');
    expect(name.disabled).toBe(true);
    expect(screen.getByTitle(/config.yaml or HYDRO_SITE_SETTINGS/).textContent).toContain('config.yaml');

    // An unlocked field next to it stays editable.
    const title = screen.getByLabelText(/Default meta title/) as HTMLInputElement;
    expect(title.disabled).toBe(false);
  });

  it('names the environment tier when HYDRO_SITE_SETTINGS pinned the value', () => {
    renderTab({ 'site.name': 'env' });
    expect(screen.getByTitle(/config.yaml or HYDRO_SITE_SETTINGS/).textContent).toContain('HYDRO_SITE_SETTINGS');
  });

  it('leaves every field editable when nothing is pinned', () => {
    renderTab({});
    const name = screen.getByLabelText(/Site name/) as HTMLInputElement;
    expect(name.disabled).toBe(false);
    expect(screen.queryByTitle(/config.yaml or HYDRO_SITE_SETTINGS/)).toBeNull();
  });
});
