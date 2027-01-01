// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import ProductRelationTab from './ProductRelationTab.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('ProductRelationTab', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads categories and candidate products for an existing product', async () => {
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('categories')) return { data: [{ id: 'c1', name: 'Bags' }] } as never;
      return {
        data: [
          { id: 'p1', name: 'Canvas Tote', status: 'published' },
          { id: 'p2', name: 'Leather Wallet', category: 'c1', status: 'published', base_price: 99 },
        ],
      } as never;
    });

    render(ProductRelationTab, {
      props: {
        product: { id: 'p1', name: 'Canvas Tote', related_products: ['p2'] } as never,
      },
    });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
    await waitFor(() => expect(document.body.textContent).toContain('Leather Wallet'));
  });
});
