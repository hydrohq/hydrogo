// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach } from 'vitest';
import { fireEvent, render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import ViewTabsBar from './ViewTabsBar.svelte';
import { applyTabFilter } from './views';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      ...actual.api,
      get: vi.fn(),
    },
  };
});

describe('applyTabFilter', () => {
  it('merges resolved_filter conditions without overwriting pagination', () => {
    const out = applyTabFilter({ limit: 25, offset: 0 }, 'owner=ada%40example.com&status=open&limit=999');
    expect(out).toEqual({
      limit: 25,
      offset: 0,
      owner: 'ada@example.com',
      status: 'open',
    });
  });
});

describe('ViewTabsBar', () => {
  beforeEach(() => {
    vi.mocked(api.get).mockReset();
  });

  it('loads tab counts and triggers onSelect on click', async () => {
    vi.mocked(api.get).mockResolvedValue({ data: { tabs: [{ id: 'mine', count: 4 }] } });
    const onSelect = vi.fn();
    const tabs = [{ id: 'mine', label: 'Mine', filter: 'owner=@auth.id', resolved_filter: 'owner=u1' }];

    const { container, getByText } = render(ViewTabsBar, {
      props: {
        endpoint: '/api/v1/admin/content/tickets',
        tabs,
        activeTabId: null,
        onSelect,
      },
    });

    await waitFor(() => {
      expect(container.querySelector('[data-tab-count="mine"]')?.textContent?.trim()).toBe('4');
    });

    await fireEvent.click(getByText('Mine'));
    expect(onSelect).toHaveBeenCalledWith(tabs[0]);
  });
});
