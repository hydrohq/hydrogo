import { describe, expect, it } from 'vitest';
import { isProductManyRelationField, productTabs, resolveProductTabs } from './productTabs';

describe('productTabs', () => {
  it('registers only well-formed tabs (core ships none; deployments add them under ./extensions)', () => {
    expect(Array.isArray(productTabs)).toBe(true);
    for (const tab of productTabs) {
      expect(tab.id).toBeTruthy();
      expect(tab.label).toBeTruthy();
      expect(tab.component).toBeTruthy();
    }
  });

  it('auto-registers schema-driven tabs for products -> products many relation fields', () => {
    const fields = [
      { id: 'name', label: 'Name', kind: 'text' },
      { id: 'category', label: 'Category', kind: 'relation', relation: { collection: 'categories', cardinality: 'one' } },
      { id: 'primary_kit', label: 'Primary Kit', kind: 'relation', relation: { collection: 'products', cardinality: 'one' } },
      { id: 'compatible_buckles', label: 'Uyumlu tokalar', kind: 'relation', relation: { collection: 'products', cardinality: 'many' } },
      { id: 'related_items', label: 'Related Items', kind: 'relation', to: 'products', many: true },
    ];

    expect(isProductManyRelationField(fields[1])).toBe(false);
    expect(isProductManyRelationField(fields[2])).toBe(false);
    expect(isProductManyRelationField(fields[3])).toBe(true);
    expect(isProductManyRelationField(fields[4])).toBe(true);

    const tabs = resolveProductTabs(fields, {
      product: { id: 'p1' },
      isNew: false,
      isInCategory: () => false,
    });
    expect(tabs.map((t) => t.id)).toEqual(['compatible_buckles', 'related_items']);
    expect(tabs[0].fieldId).toBe('compatible_buckles');
    expect(tabs[0].fieldLabel).toBe('Uyumlu tokalar');
  });
});
