import { describe, expect, it } from 'vitest';
import type { Collection, Field } from '$lib/api/types';
import { buildAggregateFilterParams } from './aggregateQuery';
import {
  applyFilterRules,
  buildSharedFilterParams,
  canShareCollectionViews,
  formatFilterRuleChip,
  operatorsForField,
  readableFilterableFields,
  readableListableFields,
} from './filterRules';

describe('filterRules', () => {
  it('picks valid operators by field kind', () => {
    expect(operatorsForField({ id: 'amount', label: 'Amount', kind: 'number' })).toEqual([
      'eq',
      'ne',
      'gt',
      'gte',
      'lt',
      'lte',
      'null',
    ]);
    expect(operatorsForField({ id: 'title', label: 'Title', kind: 'text' })).toContain('contains');
    expect(operatorsForField({ id: 'flag', label: 'Flag', kind: 'boolean' })).toEqual(['eq', 'ne', 'null']);
  });

  it('builds compound query params consistently for list and aggregate', () => {
    const params: Record<string, string | number> = {};
    applyFilterRules(params, [
      { field: 'amount', op: 'gt', value: '150' },
      { field: 'amount', op: 'lt', value: '900' },
      { field: 'status', op: 'ne', value: 'cancelled' },
      { field: 'stage', op: 'eq', value: 'won' },
      { field: 'title', op: 'contains', value: 'acme' },
      { field: 'empty', op: 'eq', value: '   ' },
    ]);
    expect(params).toEqual({
      'filter[amount][gt]': '150',
      'filter[amount][lt]': '900',
      'filter[status][ne]': 'cancelled',
      'filter[stage]': 'won',
      'filter[title][contains]': 'acme',
    });

    const agg = buildAggregateFilterParams({
      search: 'inv',
      hasServerSearch: true,
      fieldFilters: { stage: 'lead' },
      filterRules: [
        { field: 'stage', op: 'eq', value: 'won' },
        { field: 'amount', op: 'gte', value: '200' },
      ],
    });
    expect(agg).toEqual({
      search: 'inv',
      'filter[stage]': 'won',
      'filter[amount][gte]': '200',
    });

    const shared = buildSharedFilterParams({
      statusFilter: 'published',
      hasStatus: true,
      filterRules: [{ field: 'amount', op: 'lt', value: '50' }],
    });
    expect(shared).toEqual({
      status: 'published',
      'filter[amount][lt]': '50',
    });
  });

  it('excludes private and unauthorized fields from filterable and listable sets', () => {
    const col: Collection = {
      id: 'deals',
      label: 'Deals',
      fields: [
        { id: 'title', label: 'Title', kind: 'text', filterable: true },
        { id: 'secret', label: 'Secret', kind: 'text', filterable: true, private: true },
        { id: 'margin', label: 'Margin', kind: 'number', filterable: true, read_permission: 'deals.margin' },
        { id: 'notes', label: 'Notes', kind: 'richtext', filterable: true },
      ],
    };
    const filterable = readableFilterableFields(col, (perm) => perm !== 'deals.margin');
    expect(filterable.map((f) => f.id)).toEqual(['title']);

    const listable = readableListableFields(col, (perm) => perm !== 'deals.margin');
    expect(listable.map((f) => f.id)).toEqual(['title', 'notes']);
  });

  it('checks share permission for collection write permissions and content writes', () => {
    const contentCollection = { id: 'deals', label: 'Deals', fields: [] } as unknown as Collection;
    expect(canShareCollectionViews(contentCollection, (p) => p === 'admin.content.write')).toBe(true);
    const custom = {
      id: 'tickets',
      label: 'Tickets',
      fields: [],
      source: 'content_type',
      write_permission: 'support.tickets.write',
    } as unknown as Collection;
    expect(canShareCollectionViews(custom, (p) => p === 'support.tickets.write')).toBe(true);
    expect(canShareCollectionViews(custom, (p) => p === 'admin.content.write')).toBe(false);
    const plain = { id: 'notes', label: 'Notes', fields: [], source: 'collection' } as unknown as Collection;
    expect(canShareCollectionViews(plain, (p) => p === 'admin.content.write')).toBe(true);
    expect(canShareCollectionViews(undefined, () => true)).toBe(false);
  });

  it('keeps method receiver when the caller wraps auth.hasPermission in an arrow function', () => {
    // Regression: passing `auth.hasPermission` directly detached its receiver and threw.
    const auth = {
      user: { id: 'u1' },
      hasPermission(perm: string) {
        return Boolean(this.user) && perm === 'admin.content.write';
      },
    };
    const col = { id: 'deals', label: 'Deals', fields: [] } as unknown as Collection;
    expect(() => canShareCollectionViews(col, auth.hasPermission)).toThrow(TypeError);
    expect(canShareCollectionViews(col, (p) => auth.hasPermission(p))).toBe(true);
  });

  it('formats human-readable chip labels', () => {
    const statusField: Field = {
      id: 'status',
      label: 'Status',
      kind: 'select',
      options: [{ label: 'Draft Invoice', value: 'draft' }],
    };
    expect(formatFilterRuleChip({ field: 'status', op: 'ne', value: 'draft' }, statusField)).toBe(
      'Status ≠ Draft Invoice'
    );
    expect(formatFilterRuleChip({ field: 'amount', op: 'gt', value: '250' }, { id: 'amount', label: 'Amount', kind: 'number' })).toBe(
      'Amount > 250'
    );
  });
});
