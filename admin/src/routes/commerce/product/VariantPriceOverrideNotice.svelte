<script lang="ts">
  import { api } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';

  let { productId, active, onOpenVariants }: {
    productId?: string;
    active: boolean;
    onOpenVariants: () => void;
  } = $props();

  let count = $state(0);

  $effect(() => {
    if (!productId || !active) {
      if (!productId) count = 0;
      return;
    }
    let cancelled = false;
    void api.get<{ data?: Array<{ price_override?: number | string | null }> }>(
      `/api/v1/admin/content/variants?limit=100&filter[product]=${encodeURIComponent(productId)}`
    ).then((res) => {
      if (cancelled) return;
      const list = res?.data ?? [];
      count = list.filter((v) => {
        const n = Number(v.price_override);
        return Number.isFinite(n) && n > 0;
      }).length;
    }).catch(() => {
      if (!cancelled) count = 0;
    });
    return () => { cancelled = true; };
  });
</script>

{#if count > 0}
  <div
    class="rounded-md border border-amber-300/80 bg-amber-50 px-2.5 py-2 text-[11px] leading-relaxed text-amber-950 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-200"
    data-testid="variant-price-override-notice"
  >
    <p>{t('products.editor.variantPriceOverrideNotice', { count })}</p>
    <button
      type="button"
      class="mt-1 font-medium underline underline-offset-2 hover:opacity-80 cursor-pointer"
      onclick={onOpenVariants}
    >
      {t('products.editor.editVariantPrices')}
    </button>
  </div>
{/if}
