// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import type { Field } from '$lib/api/types';
import CompoundFilterBuilder from './CompoundFilterBuilder.svelte';

describe('CompoundFilterBuilder', () => {
  const fields: Field[] = [
    { id: 'amount', label: 'Amount', kind: 'number', filterable: true },
    { id: 'title', label: 'Title', kind: 'text', filterable: true },
    { id: 'status', label: 'Status', kind: 'select', filterable: true, options: ['draft', 'paid'] },
  ];

  it('opens popover, creates a rule, and removes active chips', async () => {
    const onchange = vi.fn();
    const { container, getByTestId, getByLabelText, unmount } = render(CompoundFilterBuilder, {
      props: {
        fields,
        rules: [{ field: 'status', op: 'ne', value: 'draft' }],
        onchange,
      },
    });

    await fireEvent.click(getByTestId('compound-filter-trigger'));
    await fireEvent.change(getByLabelText('Operator'), { target: { value: 'gt' } });
    await fireEvent.input(getByLabelText('Value'), { target: { value: '250' } });
    await fireEvent.click(getByTestId('compound-filter-apply'));

    expect(onchange).toHaveBeenCalledWith([
      { field: 'status', op: 'ne', value: 'draft' },
      { field: 'amount', op: 'gt', value: '250' },
    ]);

    const chipClear = container.querySelector('[data-filter-chip="status:ne"] button') as HTMLButtonElement;
    await fireEvent.click(chipClear);
    expect(onchange).toHaveBeenCalledWith([]);
    unmount();
  });
});
