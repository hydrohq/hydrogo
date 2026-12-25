// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { api } from '$lib/api/client';
import { i18n } from '$lib/i18n/index.svelte';
import ListBulkToolbar from './ListBulkToolbar.svelte';

vi.mock('$lib/api/client', async () => {
  const actual = await vi.importActual<typeof import('$lib/api/client')>('$lib/api/client');
  return {
    ...actual,
    api: { post: vi.fn() },
  };
});

describe('ListBulkToolbar', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    i18n.locale = 'en';
  });

  const fields = [
    { id: 'name', label: 'Name', kind: 'text' as const },
    { id: 'tier', label: 'Tier', kind: 'select' as const, options: ['lead', 'vip'] },
  ];

  const items = [
    { id: 'c1', version: 2, name: 'Acme Inc', tier: 'vip' },
    { id: 'c2', version: 1, name: 'Acme Dup', tier: 'lead' },
  ];

  it('opens BulkEditModal and posts /_bulk-update', async () => {
    (api.post as any).mockResolvedValue({ data: [] });
    const onmutated = vi.fn();

    render(ListBulkToolbar, {
      props: {
        selectedIds: ['c1', 'c2'],
        items,
        fields,
        endpoint: '/api/v1/admin/content/customers',
        onclear: vi.fn(),
        ondelete: vi.fn(),
        onmutated,
      },
    });

    await fireEvent.click(screen.getByText('Edit field'));
    const select = screen.getByLabelText('Field');
    await fireEvent.change(select, { target: { value: 'tier' } });
    const valSelect = screen.getByLabelText('New value');
    await fireEvent.change(valSelect, { target: { value: 'vip' } });
    await fireEvent.click(screen.getByText('Apply to all'));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/customers/_bulk-update',
        { ids: ['c1', 'c2'], fields: { tier: 'vip' }, versions: { c1: 2, c2: 1 } }
      );
      expect(onmutated).toHaveBeenCalled();
    });
  });

  it('shows Merge button when 2 records are selected and posts /_merge', async () => {
    (api.post as any).mockResolvedValue({ data: { id: 'c1' } });
    const onmutated = vi.fn();

    render(ListBulkToolbar, {
      props: {
        selectedIds: ['c1', 'c2'],
        items,
        fields,
        endpoint: '/api/v1/admin/content/customers',
        onclear: vi.fn(),
        ondelete: vi.fn(),
        onmutated,
      },
    });

    await fireEvent.click(screen.getByText('Merge'));
    await fireEvent.click(screen.getByText('Merge records'));

    await waitFor(() => {
      expect(api.post).toHaveBeenCalledWith(
        '/api/v1/admin/content/customers/_merge',
        { primary_id: 'c1', secondary_ids: ['c2'], primary_version: 2, fields: {} }
      );
      expect(onmutated).toHaveBeenCalled();
    });
  });
});
