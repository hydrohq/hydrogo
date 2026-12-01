// Extension slot for the product editor: any `*.svelte` file dropped into
// `./extensions/` that exports `tab` from a `<script module>` block (and has a
// default component taking `{ product, onsaved }`) becomes an extra tab.
// Core also auto-registers a schema-driven ProductRelationTab for any
// `products -> products (many: true)` relation field declared on `products`.
import type { Component } from 'svelte';
import type { ProductRecord } from '../ProductEditorView.svelte';
import ProductRelationTab from './ProductRelationTab.svelte';

export interface ProductTabContext {
  product: ProductRecord | null;
  isNew: boolean;
  /** True when the product's category has this slug (resolved from id or object). */
  isInCategory: (slug: string) => boolean;
}

export interface SchemaRelationFieldLike {
  id?: string;
  name?: string;
  label?: string;
  kind?: string;
  type?: string;
  to?: string;
  target?: string;
  many?: boolean;
  relation?: {
    collection?: string;
    cardinality?: string;
    many?: boolean;
  };
}

export interface ProductTabDescriptor {
  id: string;
  label: string | (() => string);
  visible?: (ctx: ProductTabContext) => boolean;
  fieldId?: string;
  fieldLabel?: string;
}

export interface ProductTab extends ProductTabDescriptor {
  component: Component<{
    product: ProductRecord | null;
    fieldId?: string;
    fieldLabel?: string;
    onsaved?: (updated: ProductRecord) => void;
  }>;
}

const modules = import.meta.glob<{ default: ProductTab['component']; tab?: ProductTabDescriptor }>(
  './extensions/*.svelte',
  { eager: true }
);

export const productTabs: ProductTab[] = Object.values(modules)
  .filter((m) => m.tab?.id && m.default)
  .map((m) => ({ ...(m.tab as ProductTabDescriptor), component: m.default }));

export function isProductManyRelationField(field: SchemaRelationFieldLike | null | undefined): boolean {
  if (!field) return false;
  const kind = field.kind || field.type;
  if (kind !== 'relation') return false;
  const target = field.relation?.collection || field.to || field.target;
  if (target !== 'products') return false;
  return Boolean(
    field.relation?.cardinality === 'many' || field.relation?.many || field.many,
  );
}

export function resolveProductTabs(
  fields: SchemaRelationFieldLike[] | undefined,
  ctx: ProductTabContext,
): ProductTab[] {
  const customTabs = productTabs.filter((x) => !x.visible || x.visible(ctx));
  const customIds = new Set(customTabs.map((x) => x.id));
  const relationTabs: ProductTab[] = [];
  for (const field of fields ?? []) {
    if (!isProductManyRelationField(field)) continue;
    const fieldId = (field.id || field.name || '').trim();
    if (!fieldId || customIds.has(fieldId)) continue;
    const fieldLabel = (field.label || fieldId).trim();
    relationTabs.push({
      id: fieldId,
      label: fieldLabel,
      fieldId,
      fieldLabel,
      component: ProductRelationTab as ProductTab['component'],
    });
  }
  return [...customTabs, ...relationTabs];
}
