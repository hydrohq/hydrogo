// @vitest-environment jsdom
import { render, fireEvent } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import type { Field } from '$lib/api/types';
import LinesField from './LinesField.svelte';
import { canAddLineRow, canRemoveLineRow, sanitizeLinesRows } from './lines';

const invoiceLinesField: Field = {
  id: 'lines',
  label: 'Line Items',
  kind: 'array',
  widget: 'lines',
  min_rows: 1,
  max_rows: 2,
  total_field: 'line_total',
  quantity_field: 'quantity',
  unit_price_field: 'unit_price',
  rollup_field: 'total',
  fields: [
    { id: 'description', label: 'Description', kind: 'text', required: true },
    { id: 'quantity', label: 'Qty', kind: 'number', required: true },
    { id: 'unit_price', label: 'Unit Price', kind: 'number', required: true },
    { id: 'line_total', label: 'Line Total', kind: 'number', read_only: true },
  ],
};

describe('lines helpers', () => {
  it('enforces min_rows and max_rows bounds', () => {
    expect(canAddLineRow(1, invoiceLinesField)).toBe(true);
    expect(canAddLineRow(2, invoiceLinesField)).toBe(false);
    expect(canAddLineRow(1, invoiceLinesField, true)).toBe(false);

    expect(canRemoveLineRow(1, invoiceLinesField)).toBe(false);
    expect(canRemoveLineRow(2, invoiceLinesField)).toBe(true);
    expect(canRemoveLineRow(2, invoiceLinesField, true)).toBe(false);
  });

  it('sanitizes rows without stringifying and strips computed total_field', () => {
    const clean = sanitizeLinesRows(
      [{ description: 'Consulting', quantity: '2', unit_price: '150.5', line_total: 999 }],
      invoiceLinesField
    );
    expect(clean).toEqual([{ description: 'Consulting', quantity: 2, unit_price: 150.5 }]);
  });
});

describe('LinesField', () => {
  it('renders columns, marks total_field read-only, and adds rows up to max_rows', async () => {
    const { getByText, container } = render(LinesField, {
      props: {
        field: invoiceLinesField,
        value: [{ description: 'Item A', quantity: 2, unit_price: 10, line_total: 20 }],
      },
    });

    expect(getByText('Description')).toBeTruthy();
    expect(container.querySelector('[data-lines-readonly-cell="line_total"]')?.textContent?.trim()).toBe('20');
    const firstInput = container.querySelector('tbody tr input[type="text"]') as HTMLInputElement;
    expect(firstInput.value).toBe('Item A');

    const addBtn = getByText(/\+ .*row/i);
    await fireEvent.click(addBtn);
    expect(container.querySelectorAll('tbody tr')).toHaveLength(2);
    expect((addBtn as HTMLButtonElement).disabled).toBe(true);
  });

  it('treats net_total_field and tax_total_field as read-only server-computed cells', () => {
    const taxField: Field = {
      ...invoiceLinesField,
      net_total_field: 'net_total',
      tax_total_field: 'tax_total',
      fields: [
        ...(invoiceLinesField.fields ?? []),
        { id: 'net_total', label: 'Net', kind: 'number' },
        { id: 'tax_total', label: 'VAT', kind: 'number' },
      ],
    };
    const cleaned = sanitizeLinesRows(
      [{ description: 'S', quantity: 1, unit_price: 100, net_total: 999, tax_total: 888, line_total: 777 }],
      taxField
    );
    expect(cleaned).toEqual([{ description: 'S', quantity: 1, unit_price: 100 }]);

    const { container } = render(LinesField, {
      props: {
        field: taxField,
        value: [{ description: 'S', quantity: 1, unit_price: 100, net_total: 100, tax_total: 20, line_total: 120 }],
      },
    });
    expect(container.querySelector('[data-lines-readonly-cell="net_total"]')?.textContent?.trim()).toBe('100');
    expect(container.querySelector('[data-lines-readonly-cell="tax_total"]')?.textContent?.trim()).toBe('20');
  });
});
