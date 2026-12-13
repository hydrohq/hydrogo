// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { schema } from '$lib/stores/schema.svelte';
import { router } from '$lib/router.svelte';
import { i18n } from '$lib/i18n/index.svelte';
import RecordRelatedPanel from './RecordRelatedPanel.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { get: vi.fn() },
  };
});

vi.mock('$lib/router.svelte', () => ({
  router: { navigate: vi.fn() },
}));

describe('RecordRelatedPanel', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
    schema.schema = {
      version: 1,
      resources: [
        { id: 'invoices', label: 'Invoices', title_field: 'number', fields: [{ id: 'number', label: 'Number', kind: 'text' }] },
        { id: 'notes', label: 'Notes', title_field: 'title', fields: [{ id: 'title', label: 'Title', kind: 'text' }] },
      ],
      modules: {},
      locales: { enabled: false, default: 'en', all: ['en'] },
    } as any;
  });

  afterEach(() => {
    schema.schema = null;
  });

  it('renders related tabs, switches tabs, and navigates on row click', async () => {
    (api.get as any).mockImplementation((url: string) => {
      if (url.endsWith('/related')) {
        return Promise.resolve({
          data: [
            { id: 'invoices', label: 'Invoices', collection: 'invoices', field: 'customer', count: 1 },
            { id: 'notes', label: 'Notes', collection: 'notes', field: 'customer', count: 1 },
          ],
        });
      }
      if (url.endsWith('/related/invoices')) {
        return Promise.resolve({ data: [{ id: 'inv-1', number: 'INV-001', status: 'paid' }] });
      }
      if (url.endsWith('/related/notes')) {
        return Promise.resolve({ data: [{ id: 'note-1', title: 'Follow-up call' }] });
      }
      return Promise.resolve({ data: [] });
    });

    render(RecordRelatedPanel, {
      props: { endpoint: '/api/v1/admin/content/customers', recordId: 'cust-1' },
    });

    await waitFor(() => {
      expect(screen.getByText('INV-001')).toBeTruthy();
    });

    await fireEvent.click(screen.getByText('Notes'));
    await waitFor(() => {
      expect(screen.getByText('Follow-up call')).toBeTruthy();
    });

    await fireEvent.click(screen.getByText('Follow-up call'));
    expect(router.navigate).toHaveBeenCalledWith('/content/notes/note-1');
  });
});
