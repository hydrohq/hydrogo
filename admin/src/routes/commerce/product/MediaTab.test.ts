// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import MediaTab from './MediaTab.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('Product MediaTab', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads product images and variant colors', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('product_images')) {
        return {
          data: [
            { id: 'img1', kind: 'image', image: '/media/tote.png', is_cover: true, sort_order: 0, variant_color: 'Sand' },
          ],
        } as never;
      }
      return { data: [{ color: 'Sand' }, { color: 'Black' }] } as never;
    });

    render(MediaTab, { props: { product: { id: 'p1', name: 'Tote' } as never } });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
    await waitFor(() => expect(document.body.textContent).toContain('Sand'));
  });
});
