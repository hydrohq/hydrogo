// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import CollectionTrashModal from './CollectionTrashModal.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), delete: vi.fn() },
  };
});

describe('CollectionTrashModal', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads trashed items for a collection', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: [
        {
          id: 'tr1',
          collection_id: 'deals',
          label: 'Old Deal',
          version: 1,
          created_at: '2026-01-01T00:00:00Z',
          deleted_at: '2026-01-02T00:00:00Z',
        },
      ],
    } as never);
    render(CollectionTrashModal, {
      props: { open: true, collectionId: 'deals', label: 'Deals', onclose: vi.fn(), onrestored: vi.fn() },
    });
    await waitFor(() => expect(screen.getByText('Old Deal')).toBeTruthy());
  });
});
