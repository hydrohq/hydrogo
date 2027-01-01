// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { auth } from '$lib/stores/auth.svelte';
import { schema } from '$lib/stores/schema.svelte';
import GenericItemModal from './GenericItemModal.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn(), delete: vi.fn() },
  };
});

describe('GenericItemModal', () => {
  afterEach(() => {
    vi.clearAllMocks();
    auth.user = null;
  });

  it('opens for creating and editing a record', async () => {
    auth.user = { id: 'u1', email: 'admin@example.com', role: 'admin', active: true } as never;
    schema.schema = {
      modules: {},
      resources: [
        {
          id: 'tags',
          label: 'Tags',
          source: 'content_type',
          fields: [
            { id: 'name', label: 'Name', kind: 'text', required: true },
            { id: 'color', label: 'Color', kind: 'text' },
          ],
        },
      ],
    } as never;
    vi.mocked(api.get).mockResolvedValue({ data: { id: 't1', name: 'Featured', color: '#ff0' } } as never);

    render(GenericItemModal, {
      props: {
        open: true,
        type: 'tags',
        itemId: 't1',
        onclose: vi.fn(),
        onsaved: vi.fn(),
      },
    });
    await waitFor(() => expect(api.get).toHaveBeenCalled());
    await waitFor(() => expect(document.body.textContent).toContain('Name'));
  });
});
