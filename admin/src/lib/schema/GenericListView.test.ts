// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import GenericListView from './GenericListView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('GenericListView', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('loads records for a collection schema and renders table rows', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    schema.schema = {
      modules: {},
      resources: [
        {
          id: 'deals',
          label: 'Deals',
          source: 'content_type',
          fields: [
            { id: 'title', label: 'Title', kind: 'text', list: true, searchable: true },
            { id: 'amount', label: 'Amount', kind: 'number', list: true },
          ],
        },
      ],
    } as never;
    vi.mocked(api.get).mockImplementation(async (url: string) => {
      if (url.includes('/saved-views')) return { data: [] } as never;
      if (url.includes('/favorites')) return { data: [] } as never;
      return {
        data: [{ id: 'd1', title: 'Enterprise Plan', amount: 1200, created_at: '2026-01-01T00:00:00Z' }],
        metadata: { total: 1 },
      } as never;
    });

    render(GenericListView, { props: { type: 'deals' } });
    await waitFor(() => expect(screen.getByText('Enterprise Plan')).toBeTruthy());
  });
});
