// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import PagesListView from './PagesListView.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('PagesListView', () => {
  afterEach(() => vi.clearAllMocks());

  it('lists pages and filters by search', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: [
        { id: 'p1', slug: 'home', title: 'Home Page', locale: 'en', status: 'published', version: 2, updated_at: '2026-01-01T00:00:00Z' },
        { id: 'p2', slug: 'about', title: 'About Us', locale: 'en', status: 'draft', version: 1, updated_at: '2026-01-02T00:00:00Z' },
      ],
      metadata: { total: 2 },
    } as never);

    render(PagesListView);
    await waitFor(() => expect(screen.getByText('Home Page')).toBeTruthy());
    expect(screen.getByText('About Us')).toBeTruthy();

    const search = screen.getByRole('searchbox');
    await fireEvent.input(search, { target: { value: 'About' } });
    expect(screen.queryByText('Home Page')).toBeNull();
  });
});
