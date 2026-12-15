// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api, ApiClientError } from '$lib/api/client';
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

  it('drops a slow response for a tab the user already left', async () => {
    let resolveInvoices: (value: unknown) => void = () => {};
    const slowInvoices = new Promise((resolve) => {
      resolveInvoices = resolve;
    });

    (api.get as any).mockImplementation((url: string) => {
      if (url.endsWith('/related')) {
        return Promise.resolve({
          data: [
            { id: 'invoices', label: 'Invoices', collection: 'invoices', field: 'customer', count: 1 },
            { id: 'notes', label: 'Notes', collection: 'notes', field: 'customer', count: 1 },
          ],
        });
      }
      if (url.endsWith('/related/invoices')) return slowInvoices;
      if (url.endsWith('/related/notes')) {
        return Promise.resolve({ data: [{ id: 'note-1', title: 'Follow-up call' }] });
      }
      return Promise.resolve({ data: [] });
    });

    render(RecordRelatedPanel, {
      props: { endpoint: '/api/v1/admin/content/customers', recordId: 'cust-1' },
    });

    await waitFor(() => expect(screen.getByText('Invoices')).toBeTruthy());
    await fireEvent.click(screen.getByText('Notes'));
    await waitFor(() => expect(screen.getByText('Follow-up call')).toBeTruthy());

    resolveInvoices({ data: [{ id: 'inv-1', number: 'INV-001', status: 'paid' }] });
    await new Promise((resolve) => setTimeout(resolve, 0));

    expect(screen.queryByText('INV-001')).toBeNull();
    expect(screen.getByText('Follow-up call')).toBeTruthy();
  });

  it('pages through related records with the has_more flag', async () => {
    const firstPage = Array.from({ length: 10 }, (_, i) => ({ id: `inv-${i + 1}`, number: `INV-${i + 1}` }));

    (api.get as any).mockImplementation((url: string, options?: { params?: Record<string, unknown> }) => {
      if (url.endsWith('/related')) {
        return Promise.resolve({
          data: [{ id: 'invoices', label: 'Invoices', collection: 'invoices', field: 'customer', count: 12 }],
        });
      }
      if (url.endsWith('/related/invoices')) {
        const offset = Number(options?.params?.offset ?? 0);
        if (offset === 0) {
          return Promise.resolve({ data: firstPage, metadata: { has_more: true } });
        }
        return Promise.resolve({
          data: [
            { id: 'inv-11', number: 'INV-11' },
            { id: 'inv-12', number: 'INV-12' },
          ],
          metadata: { has_more: false },
        });
      }
      return Promise.resolve({ data: [] });
    });

    render(RecordRelatedPanel, {
      props: { endpoint: '/api/v1/admin/content/customers', recordId: 'cust-1' },
    });

    await waitFor(() => expect(screen.getByText('INV-1')).toBeTruthy());
    expect(screen.queryByText('INV-11')).toBeNull();

    await fireEvent.click(screen.getByRole('button', { name: 'Load more' }));

    await waitFor(() => expect(screen.getByText('INV-11')).toBeTruthy());
    expect(screen.getByText('INV-12')).toBeTruthy();
    expect(screen.getByText('INV-1')).toBeTruthy();
    expect(screen.queryByRole('button', { name: 'Load more' })).toBeNull();
  });

  it('shows a load error even when no tabs loaded', async () => {
    (api.get as any).mockRejectedValue(
      new ApiClientError({ code: 'internal', message: 'related broke', request_id: 'req-1' }, 500)
    );

    render(RecordRelatedPanel, {
      props: { endpoint: '/api/v1/admin/content/customers', recordId: 'cust-1' },
    });

    await waitFor(() => expect(screen.getByText('related broke')).toBeTruthy());
  });
});

describe('RecordRelatedPanel empty tab message', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
    schema.schema = {
      version: 1,
      resources: [
        { id: 'activities', label: 'Activities', title_field: 'title', fields: [{ id: 'title', label: 'Title', kind: 'text' }] },
        { id: 'deals', label: 'Deals', title_field: 'name', fields: [{ id: 'name', label: 'Name', kind: 'text' }] },
      ],
      modules: {},
      locales: { enabled: false, default: 'en', all: ['en'] },
    } as any;
  });

  it('names the empty tab instead of saying no related records at all', async () => {
    (api.get as any).mockImplementation((url: string) => {
      if (url.endsWith('/related')) {
        return Promise.resolve({
          data: [
            { id: 'activities', label: 'Activities', collection: 'activities', field: 'company', count: 0 },
            { id: 'deals', label: 'Deals', collection: 'deals', field: 'company', count: 1 },
          ],
        });
      }
      if (url.endsWith('/related/activities')) return Promise.resolve({ data: [] });
      if (url.endsWith('/related/deals')) return Promise.resolve({ data: [{ id: 'd1', name: 'Acme rollout' }] });
      return Promise.resolve({ data: [] });
    });
    render(RecordRelatedPanel, {
      props: { endpoint: '/api/v1/admin/content/companies', recordId: 'c1' },
    });
    await waitFor(() => expect(screen.getByText('No Activities records.')).toBeTruthy());
    await fireEvent.click(screen.getByText('Deals'));
    await waitFor(() => expect(screen.getByText('Acme rollout')).toBeTruthy());
  });
});
