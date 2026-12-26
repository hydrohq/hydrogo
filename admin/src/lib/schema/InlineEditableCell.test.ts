// @vitest-environment jsdom
import { render, fireEvent } from '@testing-library/svelte';
import { describe, expect, it, vi } from 'vitest';
import InlineEditableCell from './InlineEditableCell.svelte';
import {
  canInlineEditField,
  clampRating,
  formatCurrencyCell,
  formatPercentCell,
  isSafeExternalUrl,
  resolveCurrencyCode,
} from './semanticFormats';
import type { Collection, Field } from '$lib/api/types';

describe('semanticFormats helpers', () => {
  it('validates safe external URLs only', () => {
    expect(isSafeExternalUrl('https://hydrogo.dev/docs')).toBe(true);
    expect(isSafeExternalUrl('http://example.com')).toBe(true);
    expect(isSafeExternalUrl('javascript:alert(1)')).toBe(false);
    expect(isSafeExternalUrl('ftp://example.com')).toBe(false);
    expect(isSafeExternalUrl('https://bad url.com')).toBe(false);
  });

  it('formats currency, percent, and rating safely', () => {
    const f: Field = { id: 'amount', label: 'Amount', kind: 'number', format: 'currency', currency: 'USD', currency_field: 'curr' };
    expect(resolveCurrencyCode(f, { curr: 'eur' })).toBe('EUR');
    expect(resolveCurrencyCode(f, {})).toBe('USD');
    expect(formatCurrencyCell(f, { curr: 'TRY' }, 1250.5)).toBe('1,250.50 TRY');
    expect(formatPercentCell({ id: 'p', label: 'P', kind: 'number', format: 'percent' }, 18.5)).toBe('18.5%');
    expect(clampRating(7)).toBe(5);
    expect(clampRating(-2)).toBe(0);
    expect(clampRating(3.6)).toBe(4);
  });

  it('checks inline edit permissions and server-managed fields', () => {
    const col: Collection = {
      id: 'leads',
      label: 'Leads',
      source: 'content_type',
      state_machine: { field: 'stage', initial: 'new', transitions: [] },
      fields: [],
    };
    expect(canInlineEditField(col, { id: 'email', label: 'Email', kind: 'text', format: 'email' }, () => true)).toBe(true);
    expect(canInlineEditField(col, { id: 'stage', label: 'Stage', kind: 'select' }, () => true)).toBe(false);
    expect(canInlineEditField(col, { id: 'secret', label: 'Secret', kind: 'text', write_permission: 'crm.secret' }, () => false)).toBe(false);
    expect(canInlineEditField(col, { id: 'owner', label: 'Owner', kind: 'relation', relation: { collection: 'users', cardinality: 'one' } }, () => true)).toBe(true);
    expect(canInlineEditField(col, { id: 'tags', label: 'Tags', kind: 'relation', relation: { collection: 'tags', cardinality: 'many' } }, () => true)).toBe(false);
  });
});

describe('InlineEditableCell', () => {
  it('commits text edits on Enter and cancels on Escape', async () => {
    const onCommit = vi.fn();
    const onCancel = vi.fn();
    const { getByRole, rerender } = render(InlineEditableCell, {
      props: {
        item: { id: 'r1', email: 'ada@acme.example', version: 1 },
        field: { id: 'email', label: 'Email', kind: 'text', format: 'email' },
        fieldKey: 'email',
        slugLookup: {},
        editable: true,
        editing: true,
        saving: false,
        onStartEdit: vi.fn(),
        onCommit,
        onCancel,
      },
    });
    const input = getByRole('textbox') as HTMLInputElement;
    await fireEvent.input(input, { target: { value: 'ceo@acme.example' } });
    await fireEvent.keyDown(input, { key: 'Enter' });
    expect(onCommit).toHaveBeenCalledWith('ceo@acme.example', 'down');

    await rerender({ editing: false });
    await rerender({ editing: true });
    const input2 = getByRole('textbox') as HTMLInputElement;
    await fireEvent.keyDown(input2, { key: 'Escape' });
    expect(onCancel).toHaveBeenCalled();
  });
});
