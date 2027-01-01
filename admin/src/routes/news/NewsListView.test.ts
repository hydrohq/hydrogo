// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import NewsListView from './NewsListView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('NewsListView', () => {
  afterEach(() => vi.clearAllMocks());

  it('lists news articles and supports search filtering', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: [
        { id: 'n1', slug: 'launch', title: 'Launch Announcement', status: 'published', created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z' },
        { id: 'n2', slug: 'draft-post', title: 'Draft Update', status: 'draft', created_at: '2026-01-02T00:00:00Z', updated_at: '2026-01-02T00:00:00Z' },
      ],
      metadata: { total: 2 },
    } as never);

    render(NewsListView);
    await waitFor(() => expect(screen.getByText('Launch Announcement')).toBeTruthy());
    expect(screen.getByText('Draft Update')).toBeTruthy();

    const search = screen.getByRole('searchbox');
    await fireEvent.input(search, { target: { value: 'Launch' } });
    expect(screen.queryByText('Draft Update')).toBeNull();
  });
});
