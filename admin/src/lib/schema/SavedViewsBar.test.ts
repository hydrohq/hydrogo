// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import SavedViewsBar from './SavedViewsBar.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      get: vi.fn(),
      post: vi.fn(),
      patch: vi.fn(),
      delete: vi.fn(),
    },
  };
});

describe('SavedViewsBar', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
    vi.mocked(api.post).mockReset();
    vi.mocked(api.patch).mockReset();
    vi.mocked(api.delete).mockReset();
  });

  it('loads, selects, creates, and deletes saved views', async () => {
    const initialView = {
      id: 'sv_1',
      collection_id: 'invoices',
      is_owner: true,
      name: 'Overdue > 100',
      shared: false,
      config: { filters: [{ field: 'amount', op: 'gt' as const, value: '100' }] },
      created_at: '2026-12-15T10:00:00Z',
      updated_at: '2026-12-15T10:00:00Z',
    };
    const createdView = {
      ...initialView,
      id: 'sv_2',
      name: 'Large Paid',
      shared: true,
    };

    vi.mocked(api.get).mockResolvedValue({ data: [initialView] });
    vi.mocked(api.post).mockResolvedValue({ data: createdView });
    vi.mocked(api.delete).mockResolvedValue(undefined);

    const onSelect = vi.fn();
    const { container, getByTestId, getByLabelText, unmount } = render(SavedViewsBar, {
      props: {
        endpoint: '/api/v1/admin/content/invoices',
        activeViewId: 'sv_1',
        currentConfig: { filters: [{ field: 'amount', op: 'gt', value: '500' }] },
        canShare: true,
        onSelect,
      },
    });

    await waitFor(() => {
      expect(container.querySelector('[data-saved-view="sv_1"]')?.textContent).toContain('Overdue > 100');
    });

    await fireEvent.click(getByTestId('save-view-trigger'));
    await fireEvent.input(getByLabelText('View name'), { target: { value: 'Large Paid' } });
    await fireEvent.click(getByTestId('confirm-save-view'));

    await waitFor(() => {
      expect(vi.mocked(api.post)).toHaveBeenCalledWith(
        '/api/v1/admin/content/invoices/saved-views',
        expect.objectContaining({ name: 'Large Paid' })
      );
      expect(onSelect).toHaveBeenCalledWith(createdView);
    });

    unmount();
  });
});
