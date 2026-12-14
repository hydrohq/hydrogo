// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { render, screen, fireEvent, waitFor } from '@testing-library/svelte';
import { t } from '$lib/i18n/index.svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import StockView from './StockView.svelte';

vi.mock('$lib/api/client', () => ({
  api: {
    get: vi.fn(),
    post: vi.fn().mockResolvedValue({}),
  },
  ApiClientError: class ApiClientError extends Error {
    requestId = '';
    code = '';
    fields?: Record<string, string>;
    status = 400;
    constructor(msg = 'API error', fields?: Record<string, string>, status = 409) {
      super(msg);
      this.fields = fields;
      this.status = status;
    }
  },
}));

import { ApiClientError } from '$lib/api/client';

describe('StockView', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    auth.user = { role: 'admin' } as any;
    auth.permissions = ['admin.commerce.write'];

    (api.get as any).mockImplementation((url: string) => {
      if (url.includes('/api/v1/admin/content/products')) {
        return Promise.resolve({
          data: [{ id: 'p1', name: 'Silk Shirt', slug: 'silk-shirt' }],
          metadata: { limit: 10, offset: 0, total: 1, has_more: false },
        });
      }
      if (url.includes('/api/v1/admin/content/variants')) {
        return Promise.resolve({
          data: [
            { id: 'v1', product: 'p1', sku: 'SS-BLK-S', color: 'Black', size: 'S' },
            { id: 'v2', product: 'p1', sku: 'SS-BLK-M', color: 'Black', size: 'M' },
            { id: 'v3', product: 'p1', sku: 'SS-RED-S', color: 'Red', size: 'S' },
          ],
        });
      }
      if (url.includes('/api/v1/admin/commerce/stock/v1/movements')) {
        return Promise.resolve({
          data: [
            {
              id: 'smv_1',
              variant_id: 'v1',
              delta: 5,
              available_before: 0,
              available_after: 5,
              kind: 'restock',
              note: 'Opening batch',
              created_at: '2026-12-12T10:00:00Z',
            },
          ],
        });
      }
      if (url.includes('/api/v1/admin/commerce/stock')) {
        return Promise.resolve({
          data: [
            { variant_id: 'v1', available: 5, reserved: 2 },
            { variant_id: 'v2', available: 0, reserved: 0 },
            { variant_id: 'v3', available: 2, reserved: 1 },
          ],
        });
      }
      return Promise.resolve({ data: [] });
    });

    (api.post as any).mockResolvedValue({ data: { success: true } });
  });

  afterEach(() => {
    schema.schema = null as any;
    auth.user = null;
    auth.permissions = [];
  });

  it('renders matrix from mocked responses', async () => {
    render(StockView);

    expect(await screen.findByText('Silk Shirt')).toBeTruthy();
    expect(screen.getByText('Black')).toBeTruthy();
    expect(screen.getByText('Red')).toBeTruthy();
    expect(screen.getByText('S')).toBeTruthy();
    expect(screen.getByText('M')).toBeTruthy();

    // v1: Black S has 5 available and 2 reserved
    const cellV1 = screen.getByLabelText('Silk Shirt Black S') as HTMLButtonElement;
    expect(cellV1.textContent?.trim()).toBe('5');
    expect(screen.getByText(t('stock.reserved', { count: 2 }))).toBeTruthy();

    // Red M combination has no variant, renders dash
    expect(screen.getByText('-')).toBeTruthy();
  });

  it('requests the first page with limit 10, offset 0, and filters variants and stock by visible products', async () => {
    render(StockView);
    expect(await screen.findByText('Silk Shirt')).toBeTruthy();

    const urls = (api.get as any).mock.calls.map((c: any[]) => String(c[0]));
    expect(
      urls.some(
        (u: string) =>
          u.includes('/api/v1/admin/content/products') &&
          u.includes('limit=10') &&
          u.includes('offset=0') &&
          u.includes('sort=name')
      )
    ).toBe(true);

    const variantUrl = urls.find((u: string) => u.includes('/content/variants'));
    expect(variantUrl).toContain('filter[product][in]=p1');

    const stockUrl = urls.find((u: string) => u.includes('/commerce/stock'));
    expect(stockUrl).toContain('variant_ids=');
    expect(decodeURIComponent(stockUrl!)).toContain('v1,v2,v3');
  });

  it('sends the search term to the server (debounced) and resets to page 0', async () => {
    render(StockView);
    expect(await screen.findByText('Silk Shirt')).toBeTruthy();

    await fireEvent.input(screen.getByRole('searchbox'), { target: { value: 'shirt' } });

    await waitFor(
      () => {
        const urls = (api.get as any).mock.calls.map((c: any[]) => String(c[0]));
        expect(
          urls.some(
            (u: string) =>
              u.includes('/products?') &&
              u.includes('search=shirt') &&
              u.includes('offset=0') &&
              u.includes('sort=name')
          )
        ).toBe(true);
      },
      { timeout: 2000 }
    );
  });

  it('goes to the next page with offset 10 when more products exist', async () => {
    const base = (api.get as any).getMockImplementation();
    (api.get as any).mockImplementation((url: string) => {
      if (url.includes('/api/v1/admin/content/products')) {
        return base(url).then((res: any) => ({ ...res, metadata: { has_more: true } }));
      }
      return base(url);
    });

    render(StockView);
    expect(await screen.findByText('Silk Shirt')).toBeTruthy();

    const next = screen.getByRole('button', { name: t('stock.pagination.next') });
    expect((next as HTMLButtonElement).disabled).toBe(false);
    await fireEvent.click(next);

    await waitFor(() => {
      const urls = (api.get as any).mock.calls.map((c: any[]) => String(c[0]));
      expect(
        urls.some(
          (u: string) =>
            u.includes('/products?') &&
            u.includes('limit=10') &&
            u.includes('offset=10') &&
            u.includes('sort=name')
        )
      ).toBe(true);
    });
  });

  it('opens delta adjuster by default, submits +N delta with idempotency_key, and renders movement history', async () => {
    (api.post as any).mockResolvedValueOnce({
      data: {
        stock: { variant_id: 'v1', available: 15, reserved: 2 },
        movement: {
          id: 'smv_2',
          variant_id: 'v1',
          delta: 10,
          available_before: 5,
          available_after: 15,
          kind: 'restock',
          note: 'Shelf box',
          created_at: '2026-12-12T11:00:00Z',
        },
        duplicate: false,
      },
    });

    render(StockView);

    const cellV1 = (await screen.findByLabelText('Silk Shirt Black S')) as HTMLButtonElement;
    await fireEvent.click(cellV1);

    expect(await screen.findByText('Opening batch', { exact: false })).toBeTruthy();

    await fireEvent.click(screen.getByRole('button', { name: '+10' }));
    const noteInput = screen.getByPlaceholderText(t('stock.adjust.notePlaceholder'));
    await fireEvent.input(noteInput, { target: { value: 'Shelf box' } });
    await fireEvent.click(screen.getByRole('button', { name: t('stock.adjust.submit') }));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/commerce/stock/adjust',
        expect.objectContaining({
          variant_id: 'v1',
          delta: 10,
          kind: 'restock',
          note: 'Shelf box',
          idempotency_key: expect.any(String),
        })
      );
    });
    expect(cellV1.textContent?.trim()).toBe('15');
  });

  it('handles 409 stock_conflict in Physical Count mode and updates live count', async () => {
    (api.post as any).mockRejectedValueOnce(
      new (ApiClientError as any)('conflict', {
        code: 'stock_conflict',
        current_available: '3',
        current_reserved: '4',
      }, 409)
    );

    render(StockView);

    const cellV1 = (await screen.findByLabelText('Silk Shirt Black S')) as HTMLButtonElement;
    await fireEvent.click(cellV1);

    await fireEvent.click(screen.getByRole('button', { name: t('stock.tab.count') }));
    const countInput = screen.getByLabelText(t('stock.count.target')) as HTMLInputElement;
    await fireEvent.input(countInput, { target: { value: '12' } });
    await fireEvent.click(screen.getByRole('button', { name: t('stock.count.submit') }));

    expect(
      await screen.findByText(t('stock.conflict.banner', { available: 3, reserved: 4 }))
    ).toBeTruthy();
    expect(api.post).toHaveBeenCalledWith(
      '/api/v1/admin/commerce/stock',
      expect.objectContaining({
        variant_id: 'v1',
        available: 12,
        expected_available: 5,
        idempotency_key: expect.any(String),
      })
    );
    expect(cellV1.textContent?.trim()).toBe('3');
  });

  it('applies 0-stock styling for out-of-stock variants', async () => {
    render(StockView);

    const cellV2 = (await screen.findByLabelText('Silk Shirt Black M')) as HTMLButtonElement;
    expect(cellV2.textContent?.trim()).toBe('0');
    expect(cellV2.className).toContain('bg-red');
  });

  it('disables adjustment controls when user has no write permission', async () => {
    auth.user = { role: 'viewer' } as any;
    auth.permissions = [];

    render(StockView);

    const cellV1 = (await screen.findByLabelText('Silk Shirt Black S')) as HTMLButtonElement;
    await fireEvent.click(cellV1);

    const submitBtn = (await screen.findByRole('button', { name: t('stock.adjust.submit') })) as HTMLButtonElement;
    expect(submitBtn.disabled).toBe(true);
  });

  it('shows empty state with no error alert when products collection returns 404 or is absent in schema', async () => {
    (api.get as any).mockRejectedValueOnce(new (ApiClientError as any)('not found', undefined, 404));

    const { unmount } = render(StockView);
    expect(await screen.findByText(t('stock.empty'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    unmount();

    vi.clearAllMocks();
    schema.schema = {
      modules: { commerce: true },
      resources: [{ id: 'invoices', label: 'Invoices', source: 'content_type' }],
    } as any;
    render(StockView);
    expect(await screen.findByText(t('stock.empty'))).toBeTruthy();
    expect(screen.queryByRole('alert')).toBeNull();
    expect(api.get).not.toHaveBeenCalled();
  });
});
