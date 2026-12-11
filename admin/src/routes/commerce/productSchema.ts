import type { Collection } from '$lib/api/types';

export const HANDLED_PRODUCT_FIELDS = new Set([
  'id',
  'created_at',
  'updated_at',
  'published_at',
  'status',
  'version',
  'locale',
  'expanded',
  'name',
  'title',
  'slug',
  'category',
  'description',
  'cover_image',
  'image_url',
  'base_price',
  'price',
  'currency',
  'compare_at_price',
  'genuine_leather',
  'sku',
  'seo_title',
  'seo_description',
]);

export function isBoutiqueProductSchema(collection: Collection | undefined): boolean {
  return Boolean(
    collection?.fields?.some((f) => (f.id || f.name) === 'title') &&
      !collection?.fields?.some((f) => (f.id || f.name) === 'name')
  );
}

export interface ProductFormValues {
  name: string;
  slug: string;
  category: string;
  description: string;
  cover_image: string;
  base_price: string | number;
  currency: string;
  compare_at_price: string | number;
  sku: string;
  seo_title: string;
  seo_description: string;
}

export function buildProductSavePayload(
  formData: ProductFormValues,
  extraData: Record<string, unknown>,
  boutique: boolean
): Record<string, unknown> {
  const compareAt =
    formData.compare_at_price !== '' &&
    formData.compare_at_price != null &&
    !isNaN(Number(formData.compare_at_price))
      ? Number(formData.compare_at_price)
      : null;

  if (boutique) {
    return {
      ...extraData,
      title: formData.name.trim(),
      slug: formData.slug.trim(),
      category: formData.category || '',
      description: formData.description || '',
      image_url: formData.cover_image || '',
      cover_image: formData.cover_image || null,
      price: Number(formData.base_price),
      compare_at_price: compareAt,
      in_stock: extraData.in_stock !== undefined ? Boolean(extraData.in_stock) : true,
    };
  }

  return {
    ...extraData,
    name: formData.name.trim(),
    slug: formData.slug.trim(),
    category: formData.category || null,
    description: formData.description || '',
    cover_image: formData.cover_image || null,
    base_price: Number(formData.base_price),
    currency: formData.currency || 'TRY',
    compare_at_price: compareAt,
    sku: formData.sku.trim() || null,
    seo_title: formData.seo_title.trim() || null,
    seo_description: formData.seo_description.trim() || null,
  };
}
