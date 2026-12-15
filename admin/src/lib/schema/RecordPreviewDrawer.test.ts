// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import type { Collection } from '$lib/api/types';
import RecordPreviewDrawer from './RecordPreviewDrawer.svelte';

const collection: Collection = {
  id: 'invoices',
  label: 'Invoices',
  singular: 'Invoice',
  title_field: 'code',
  source: 'content_type',
  fields: [
    { id: 'code', label: 'Code', kind: 'text' },
    { id: 'amount', label: 'Amount', kind: 'number', decimals: 2 } as any,
    { id: 'status', label: 'Status', kind: 'select', options: ['draft', 'paid'] },
    { id: 'secret_note', label: 'Secret', kind: 'text', private: true },
  ],
};

describe('RecordPreviewDrawer', () => {
  it('renders formatted record fields, omits private fields, and wires actions cleanly', async () => {
    const onclose = vi.fn();
    const onOpenFull = vi.fn();
    const onDelete = vi.fn();

    const { getByTestId, getByText, queryByText } = render(RecordPreviewDrawer, {
      props: {
        open: true,
        collection,
        item: { id: 'inv_1', code: 'INV-1001', amount: '400.4', status: 'paid', secret_note: 'hidden' },
        slugLookup: {},
        onclose,
        onOpenFull,
        onDelete,
      },
    });

    expect(getByTestId('record-preview-drawer')).toBeTruthy();
    expect(getByText('400.40')).toBeTruthy();
    expect(queryByText('Secret')).toBeNull();
    expect(queryByText('hidden')).toBeNull();

    await fireEvent.click(getByTestId('drawer-open-full'));
    expect(onOpenFull).toHaveBeenCalledWith('inv_1');

    await fireEvent.keyDown(window, { key: 'Escape' });
    expect(onclose).toHaveBeenCalledOnce();
  });
});
