// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import ContentImportModal from './ContentImportModal.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: {
      upload: vi.fn(),
      post: vi.fn(),
    },
  };
});

describe('ContentImportModal', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  it('blocks commit when dry-run reports row errors', async () => {
    (api.upload as any).mockResolvedValue({
      data: {
        dry_run: true,
        valid: false,
        rows: 2,
        valid_rows: 1,
        invalid_rows: 1,
        created: 0,
        errors: [{ row: 2, line: 3, field: 'email', code: 'required', severity: 'error', message: 'email is required' }],
        warnings: [],
      },
    });

    render(ContentImportModal, {
      props: {
        open: true,
        base: '/api/v1/admin/content/contacts',
        label: 'Contacts',
        onclose: vi.fn(),
        onimported: vi.fn(),
      },
    });

    const input = screen.getByLabelText('Choose CSV or XLSX file') as HTMLInputElement;
    const file = new File(['email\n'], 'contacts.csv', { type: 'text/csv' });
    await fireEvent.change(input, { target: { files: [file] } });
    await fireEvent.click(screen.getByText('Run dry-run check'));

    await waitFor(() => {
      expect(screen.getByText('email is required')).toBeTruthy();
    });
    expect(screen.queryByText(/Commit/)).toBeNull();
  });

  it('commits a valid dry-run token and calls onimported', async () => {
    (api.upload as any).mockResolvedValue({
      data: {
        dry_run: true,
        valid: true,
        rows: 2,
        valid_rows: 2,
        invalid_rows: 0,
        created: 0,
        errors: [],
        warnings: [{ row: 1, line: 2, field: 'phone', code: 'empty', severity: 'warning', message: 'phone omitted' }],
        dry_run_token: 'tok-123',
      },
    });
    (api.post as any).mockResolvedValue({ data: { created: 2 } });

    const onimported = vi.fn();
    render(ContentImportModal, {
      props: {
        open: true,
        base: '/api/v1/admin/content/contacts',
        label: 'Contacts',
        onclose: vi.fn(),
        onimported,
      },
    });

    const input = screen.getByLabelText('Choose CSV or XLSX file') as HTMLInputElement;
    const file = new File(['name\nAlice\nBob\n'], 'contacts.csv', { type: 'text/csv' });
    await fireEvent.change(input, { target: { files: [file] } });
    await fireEvent.click(screen.getByText('Run dry-run check'));

    await waitFor(() => {
      expect(screen.getByText('Commit 2 records')).toBeTruthy();
    });

    await fireEvent.click(screen.getByText('Commit 2 records'));
    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith('/api/v1/admin/content/contacts/_import/commit', {
        dry_run_token: 'tok-123',
      });
      expect(onimported).toHaveBeenCalledWith(2);
    });
  });
});

describe('ContentImportModal template downloads', () => {
  it('fetches templates through the authenticated client instead of a plain link', async () => {
    i18n.locale = 'en';
    const blob = new Blob(['code,qty\n'], { type: 'text/csv' });
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      headers: new Headers({ 'Content-Disposition': 'attachment; filename="orders.csv"' }),
      blob: async () => blob,
    });
    globalThis.fetch = fetchMock as unknown as typeof fetch;
    const createObjectURL = vi.fn(() => 'blob:template');
    window.URL.createObjectURL = createObjectURL;
    window.URL.revokeObjectURL = vi.fn();

    render(ContentImportModal, {
      props: {
        open: true,
        base: '/api/v1/admin/content/orders',
        label: 'Orders',
        onclose: vi.fn(),
        onimported: vi.fn(),
      },
    });

    expect(document.querySelectorAll('a[href*="_template"]')).toHaveLength(0);
    await fireEvent.click(screen.getByText('CSV (with examples)'));

    await waitFor(() => expect(fetchMock).toHaveBeenCalled());
    const [url, options] = fetchMock.mock.calls[0];
    expect(String(url)).toContain('/_template?format=csv&examples=1');
    expect(options.credentials).toBe('include');
    expect(createObjectURL).toHaveBeenCalledWith(blob);
  });
});
