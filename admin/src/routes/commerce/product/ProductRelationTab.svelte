<script lang="ts">
  import { onMount } from 'svelte';
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import type { ProductRecord } from '../ProductEditorView.svelte';

  interface Props {
    product: ProductRecord | null;
    fieldId?: string;
    fieldLabel?: string;
    onsaved?: (updatedRecord: ProductRecord) => void;
  }

  let { product, fieldId = 'related_products', fieldLabel = '', onsaved }: Props = $props();

  interface Category {
    id: string;
    name?: string;
    slug?: string;
  }

  interface CandidateProduct {
    id: string;
    name?: string;
    slug?: string;
    category?: string | { id: string; name?: string; slug?: string } | null;
    cover_image?: string | null;
    base_price?: number | string | null;
    currency?: string | null;
    status?: string;
  }

  const displayTitle = $derived(fieldLabel.trim() || t('commerce.productRelation.defaultTitle'));
  const isNew = $derived(!product || product.id === 'new' || !product.id);

  let categories = $state<Category[]>([]);
  let allProducts = $state<CandidateProduct[]>([]);
  // Starts true for an existing product to avoid empty-state flash before fetch resolves.
  // svelte-ignore state_referenced_locally
  let loading = $state(!!product?.id && product.id !== 'new');
  let saving = $state(false);
  let errorMessage = $state('');
  let successMessage = $state('');
  let searchQuery = $state('');
  let categoryFilter = $state('');

  function resolveMediaUrl(cover: unknown): string {
    if (!cover || typeof cover !== 'string') return '';
    const s = cover.trim();
    if (!s) return '';
    return s.startsWith('http://') || s.startsWith('https://') || s.startsWith('/') ? s : `/media/${s}`;
  }

  function formatPrice(amount: number | string | null | undefined, currency: string | null | undefined): string {
    if (amount == null || amount === '') return '—';
    const num = typeof amount === 'number' ? amount : Number(amount);
    if (isNaN(num)) return '—';
    const curr = (currency || 'TRY').toUpperCase();
    try {
      return new Intl.NumberFormat(undefined, {
        style: 'currency',
        currency: curr,
        minimumFractionDigits: 2,
        maximumFractionDigits: 2,
      }).format(num);
    } catch {
      return `${num.toFixed(2)} ${curr}`;
    }
  }

  function getCategoryId(cat: CandidateProduct['category']): string {
    if (!cat) return '';
    if (typeof cat === 'object') return cat.id || '';
    return String(cat);
  }

  function extractSelectedIds(p: ProductRecord | null, key: string): string[] {
    if (!p) return [];
    const raw = (p as Record<string, unknown>)[key];
    if (!Array.isArray(raw)) return [];
    return raw
      .map((item: unknown) =>
        typeof item === 'object' && item !== null && 'id' in item
          ? String((item as { id: unknown }).id)
          : String(item ?? ''),
      )
      .filter(Boolean);
  }

  const filteredCandidates = $derived.by(() => {
    const curId = product?.id ?? '';
    const q = searchQuery.trim().toLowerCase();
    return allProducts.filter((item) => {
      if (item.id === curId) return false;
      if (item.status && item.status !== 'published' && item.status !== 'draft') return false;
      if (categoryFilter && getCategoryId(item.category) !== categoryFilter) return false;
      if (q) {
        const name = (item.name || '').toLowerCase();
        const slug = (item.slug || '').toLowerCase();
        if (!name.includes(q) && !slug.includes(q)) return false;
      }
      return true;
    });
  });

  let selectedIds = $state<string[]>([]);
  let initialSelectedIds = $state<string[]>([]);
  let lastProductKey = $state<string>('');

  $effect(() => {
    const key = `${product?.id ?? ''}:${product?.version ?? ''}:${fieldId}`;
    if (key !== lastProductKey) {
      lastProductKey = key;
      const ids = extractSelectedIds(product, fieldId);
      selectedIds = [...ids];
      initialSelectedIds = [...ids];
    }
  });

  const isDirty = $derived.by(() => {
    if (selectedIds.length !== initialSelectedIds.length) return true;
    const initSet = new Set(initialSelectedIds);
    return selectedIds.some((id) => !initSet.has(id));
  });

  function toggleSelection(targetId: string) {
    errorMessage = '';
    successMessage = '';
    if (selectedIds.includes(targetId)) {
      selectedIds = selectedIds.filter((id) => id !== targetId);
    } else {
      selectedIds = [...selectedIds, targetId];
    }
  }

  async function loadData() {
    if (isNew || !product?.id) return;
    loading = true;
    errorMessage = '';
    try {
      const catRes = await api.get<{ data: Category[] }>('/api/v1/admin/content/categories');
      categories = catRes.data ?? [];

      const prods: CandidateProduct[] = [];
      let offset = 0;
      while (true) {
        const pRes = await api.get<{ data: CandidateProduct[] }>(
          `/api/v1/admin/content/products?limit=100&offset=${offset}`,
        );
        const batch = pRes.data ?? [];
        prods.push(...batch);
        if (batch.length < 100) break;
        offset += 100;
      }
      allProducts = prods;
    } catch (err: unknown) {
      if (err instanceof ApiClientError || err instanceof Error) {
        errorMessage = err.message || t('commerce.productRelation.errorLoad');
      } else {
        errorMessage = t('commerce.productRelation.errorLoad');
      }
    } finally {
      loading = false;
    }
  }

  async function handleSave() {
    if (!product?.id || isNew || !isDirty || saving) return;
    saving = true;
    errorMessage = '';
    successMessage = '';
    try {
      const payload: Record<string, unknown> = {};
      for (const [k, v] of Object.entries(product)) {
        if (['id', 'created_at', 'updated_at', 'status', 'version'].includes(k)) continue;
        payload[k] = v;
      }
      payload[fieldId] = selectedIds;
      if (product.version !== undefined) {
        payload.version = product.version;
      }
      const res = await api.put<{ data: ProductRecord }>(
        `/api/v1/admin/content/products/${product.id}`,
        payload,
      );
      const updated = res.data ?? (res as unknown as ProductRecord);
      initialSelectedIds = [...selectedIds];
      successMessage = t('commerce.productRelation.saved');
      onsaved?.(updated);
    } catch (err: unknown) {
      if (err instanceof ApiClientError || err instanceof Error) {
        errorMessage = err.message || t('commerce.productRelation.errorSave');
      } else {
        errorMessage = t('commerce.productRelation.errorSave');
      }
    } finally {
      saving = false;
    }
  }

  let loadedForId = '';
  $effect(() => {
    const curId = product?.id;
    if (curId && curId !== 'new' && curId !== loadedForId) {
      loadedForId = curId;
      void loadData();
    }
  });

  onMount(() => {
    if (product?.id && product.id !== 'new' && !loadedForId) {
      loadedForId = product.id;
      void loadData();
    }
  });
</script>

<div class="rounded-xl border border-border bg-card p-6 shadow-xs space-y-5" data-testid="product-relation-tab">
  {#if isNew}
    <div class="flex flex-col items-center justify-center text-center p-8 space-y-2">
      <h3 class="text-sm font-medium text-foreground">{t('products.editor.saveFirstNotice')}</h3>
      <p class="text-xs text-muted-foreground max-w-sm">
        {t('commerce.productRelation.saveFirst', { field: displayTitle })}
      </p>
    </div>
  {:else}
    <div class="flex flex-col sm:flex-row sm:items-center justify-between gap-4 border-b border-border pb-4">
      <div class="space-y-1">
        <div class="flex items-center gap-2">
          <h2 class="text-sm font-semibold tracking-tight text-foreground">{displayTitle}</h2>
          <span class="inline-flex items-center px-2 py-0.5 rounded-full text-xs font-medium bg-muted text-muted-foreground">
            {t('commerce.productRelation.selectedCount', { count: selectedIds.length })}
          </span>
        </div>
        <p class="text-xs text-muted-foreground">
          {t('commerce.productRelation.description', { field: displayTitle })}
        </p>
      </div>
      <Button variant="primary" size="sm" disabled={!isDirty || saving} loading={saving} onclick={handleSave}>
        {saving ? t('commerce.productRelation.saving') : t('commerce.productRelation.save')}
      </Button>
    </div>

    <div class="flex flex-col sm:flex-row gap-2">
      <input
        type="search"
        bind:value={searchQuery}
        placeholder={t('commerce.productRelation.search')}
        class="h-9 flex-1 rounded-md border border-input bg-background px-3 text-xs text-foreground placeholder:text-muted-foreground"
      />
      {#if categories.length > 0}
        <select
          bind:value={categoryFilter}
          class="h-9 rounded-md border border-input bg-background px-2.5 text-xs text-foreground"
        >
          <option value="">{t('commerce.productRelation.allCategories')}</option>
          {#each categories as cat (cat.id)}
            <option value={cat.id}>{cat.name || cat.slug || cat.id}</option>
          {/each}
        </select>
      {/if}
    </div>

    {#if errorMessage}
      <div class="p-3 rounded-lg bg-destructive/10 border border-destructive/20 text-destructive text-xs" role="alert">
        {errorMessage}
      </div>
    {/if}
    {#if successMessage}
      <div class="p-3 rounded-lg bg-emerald-500/10 border border-emerald-500/20 text-emerald-600 dark:text-emerald-400 text-xs">
        {successMessage}
      </div>
    {/if}

    {#if loading && allProducts.length === 0}
      <PageSpinner compact />
    {:else if filteredCandidates.length === 0}
      <div class="p-12 text-center text-xs text-muted-foreground">{t('commerce.productRelation.empty')}</div>
    {:else}
      <div class="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 lg:grid-cols-5 gap-3.5">
        {#each filteredCandidates as item (item.id)}
          {@const isSelected = selectedIds.includes(item.id)}
          <button
            type="button"
            aria-pressed={isSelected}
            onclick={() => toggleSelection(item.id)}
            class="relative flex flex-col text-left rounded-xl border p-2.5 transition-all cursor-pointer focus:outline-none focus:ring-2 focus:ring-ring select-none {isSelected ? 'border-primary bg-primary/5 ring-1 ring-primary shadow-xs' : 'border-border bg-card hover:border-muted-foreground/40 shadow-xs'}"
          >
            <div
              class="absolute top-2 right-2 size-5 rounded-full flex items-center justify-center transition-colors z-10 {isSelected ? 'bg-primary text-primary-foreground shadow-xs' : 'border border-border bg-background/90 text-transparent'}"
              aria-hidden="true"
            >
              <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round">
                <polyline points="20 6 9 17 4 12"></polyline>
              </svg>
            </div>
            <div class="aspect-square w-full rounded-lg overflow-hidden bg-muted mb-2 flex items-center justify-center">
              {#if item.cover_image}
                <img src={resolveMediaUrl(item.cover_image)} alt={item.name || ''} class="size-full object-cover" />
              {:else}
                <svg class="size-7 text-muted-foreground/40" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.5">
                  <rect width="18" height="18" x="3" y="3" rx="2" ry="2"></rect>
                  <circle cx="9" cy="9" r="2"></circle>
                  <path d="m21 15-3.086-3.086a2 2 0 0 0-2.828 0L6 21"></path>
                </svg>
              {/if}
            </div>
            <div class="space-y-0.5 w-full min-w-0 pr-4">
              <div class="text-xs font-medium text-foreground truncate" title={item.name}>{item.name || '—'}</div>
              <div class="text-xs text-muted-foreground font-medium">{formatPrice(item.base_price, item.currency)}</div>
            </div>
          </button>
        {/each}
      </div>
    {/if}
  {/if}
</div>
