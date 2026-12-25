// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/svelte';
import RecordRelationGraph from './RecordRelationGraph.svelte';

describe('RecordRelationGraph', () => {
  it('renders cluster chips, radial nodes, and opens clicked or keyboard-activated records', async () => {
    const onSelectTab = vi.fn();
    const onOpenRecord = vi.fn();
    const tabs = [
      { id: 'invoices', label: 'Invoices', collection: 'invoices', field: 'customer', count: 2 },
      { id: 'quotes', label: 'Quotes', collection: 'quotes', field: 'customer', count: 1 },
    ];
    const rows = [
      { id: 'inv_1', title: 'INV-1001', status: 'paid' },
      { id: 'inv_2', title: 'INV-1002', status: 'draft' },
    ];

    render(RecordRelationGraph, {
      props: {
        centerLabel: 'Acme Corp',
        tabs,
        activeTab: tabs[0],
        rows,
        rowTitle: (r: Record<string, any>) => String(r.title),
        onSelectTab,
        onOpenRecord,
      },
    });

    await fireEvent.click(screen.getByRole('button', { name: /Quotes/ }));
    expect(onSelectTab).toHaveBeenCalledWith('quotes');

    const node = screen.getByRole('button', { name: 'INV-1001' });
    await fireEvent.keyDown(node, { key: 'Enter' });
    expect(onOpenRecord).toHaveBeenCalledWith('invoices', 'inv_1');
  });
});
