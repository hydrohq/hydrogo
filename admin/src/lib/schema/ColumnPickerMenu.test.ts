// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest';
import { fireEvent, render } from '@testing-library/svelte';
import type { Field } from '$lib/api/types';
import ColumnPickerMenu from './ColumnPickerMenu.svelte';

describe('ColumnPickerMenu', () => {
  const fields: Field[] = [
    { id: 'title', label: 'Title', kind: 'text' },
    { id: 'amount', label: 'Amount', kind: 'number' },
    { id: 'status', label: 'Status', kind: 'select' },
  ];

  it('toggles column visibility while preventing removing the last column', async () => {
    const onchange = vi.fn();
    const { getByTestId, container, unmount } = render(ColumnPickerMenu, {
      props: {
        allFields: fields,
        visibleKeys: ['title', 'amount'],
        hasCustomColumns: false,
        onchange,
      },
    });

    await fireEvent.click(getByTestId('columns-picker-trigger'));
    const statusOpt = container.querySelector('[data-column-option="status"]') as HTMLButtonElement;
    await fireEvent.click(statusOpt);
    expect(onchange).toHaveBeenCalledWith(['title', 'amount', 'status']);
    unmount();

    const onchangeSingle = vi.fn();
    const single = render(ColumnPickerMenu, {
      props: {
        allFields: fields,
        visibleKeys: ['title'],
        hasCustomColumns: true,
        onchange: onchangeSingle,
      },
    });
    await fireEvent.click(single.getByTestId('columns-picker-trigger'));
    const titleOpt = single.container.querySelector('[data-column-option="title"]') as HTMLButtonElement;
    expect(titleOpt.disabled).toBe(true);
    await fireEvent.click(single.getByText('Reset'));
    expect(onchangeSingle).toHaveBeenCalledWith(null);
    single.unmount();
  });
});
