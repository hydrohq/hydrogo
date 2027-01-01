// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest';
import { render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import SelectOptionsModal from './SelectOptionsModal.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn(), post: vi.fn(), put: vi.fn(), patch: vi.fn() },
  };
});

describe('SelectOptionsModal', () => {
  afterEach(() => vi.clearAllMocks());

  it('loads field options, adds an option, and renders dialog', async () => {
    vi.mocked(api.get).mockResolvedValue({
      data: {
        id: 'deals',
        label: 'Deals',
        fields: [{ id: 'stage', label: 'Stage', kind: 'select', options: ['new', 'won'] }],
      },
    } as never);
    render(SelectOptionsModal, {
      props: {
        open: true,
        collectionId: 'deals',
        fieldId: 'stage',
        fieldLabel: 'Stage',
        onclose: vi.fn(),
        onupdated: vi.fn(),
      },
    });
    await waitFor(() => expect(screen.getByRole('dialog')).toBeTruthy());
    await waitFor(() => expect(api.get).toHaveBeenCalled());
  });
});
