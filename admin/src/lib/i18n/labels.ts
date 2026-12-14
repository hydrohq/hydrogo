import { i18n, t, type MessageKey } from './index.svelte';

// Known enum values map to catalog keys; anything else (custom roles, new
// statuses from the API) is shown as received.
const STATUS_KEYS: Record<string, MessageKey> = {
  published: 'common.published',
  draft: 'common.draft',
  scheduled: 'common.scheduled',
  retracted: 'common.retracted',
};

const ROLE_KEYS: Record<string, MessageKey> = {
  admin: 'enum.role.admin',
  editor: 'enum.role.editor',
  author: 'enum.role.author',
  viewer: 'enum.role.viewer',
};

const KIND_KEYS: Record<string, MessageKey> = {
  category: 'enum.kind.category',
  tag: 'enum.kind.tag',
};

const COLLECTION_I18N: Record<string, { tr: string; en: string }> = {
  products: { tr: 'Ürünler', en: 'Products' },
  orders: { tr: 'Siparişler', en: 'Orders' },
  store_settings: { tr: 'Mağaza Ayarları', en: 'Store Settings' },
  categories: { tr: 'Kategoriler', en: 'Categories' },
  variants: { tr: 'Ürün Varyantları', en: 'Variants' },
  product_images: { tr: 'Ürün Galerisi', en: 'Product Gallery' },
  reviews: { tr: 'Yorumlar & Değerlendirmeler', en: 'Reviews & Ratings' },
  stock_alerts: { tr: 'Stok Bildirimleri', en: 'Stock Alerts' },
  return_requests: { tr: 'İade & İptal Talepleri', en: 'Return Requests' },
  leads: { tr: 'Bülten & Aboneler', en: 'Newsletter & Leads' },
  blog_posts: { tr: 'Blog & Rehber Yazıları', en: 'Blog posts' },
  social_proofs: { tr: 'Müşteri Alıntıları', en: 'Social Proof' },
  invoice_details: { tr: 'Fatura Bilgileri', en: 'Invoice Details' },
  order_notes: { tr: 'Sipariş İç Notları', en: 'Order Notes' },
};

const GROUP_I18N: Record<string, { tr: string; en: string }> = {
  'store management': { tr: 'Mağaza Yönetimi', en: 'Store Management' },
  commerce: { tr: 'Mağaza', en: 'Store' },
  content: { tr: 'İçerik', en: 'Content' },
  advanced: { tr: 'Gelişmiş', en: 'Advanced' },
  katalog: { tr: 'Katalog', en: 'Catalog' },
  'müşteri hizmetleri': { tr: 'Müşteri Hizmetleri', en: 'Customer Service' },
};

function label(map: Record<string, MessageKey>, value: string): string {
  const key = Object.hasOwn(map, value) ? map[value] : undefined;
  return key ? t(key) : value;
}

export const statusLabel = (value: string) => label(STATUS_KEYS, value);
export const roleLabel = (value: string) => label(ROLE_KEYS, value);
export const kindLabel = (value: string) => label(KIND_KEYS, value);

export function collectionLabel(
  id: string,
  fallback: string,
  labels?: Record<string, string>,
): string {
  const localized = labels?.[i18n.locale];
  if (typeof localized === 'string' && localized.trim()) {
    return localized;
  }
  const entry = COLLECTION_I18N[id];
  if (!entry) return fallback;
  return i18n.locale === 'tr' ? entry.tr : entry.en;
}

export function groupLabel(name: string): string {
  const entry = GROUP_I18N[name.trim().toLowerCase()];
  if (!entry) return name;
  return i18n.locale === 'tr' ? entry.tr : entry.en;
}
