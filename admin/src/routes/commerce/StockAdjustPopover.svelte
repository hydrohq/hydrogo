<script lang="ts">
  import { api, ApiClientError } from '$lib/api/client';
  import { t } from '$lib/i18n/index.svelte';
  import Button from '$lib/components/ui/Button.svelte';
  import Modal from '$lib/components/ui/Modal.svelte';

  export interface StockMovement {
    id: string;
    variant_id: string;
    delta: number;
    available_before: number;
    available_after: number;
    kind: 'restock' | 'return' | 'damage' | 'correction' | 'count';
    note?: string;
    actor_id?: string;
    created_at: string;
  }

  interface Props {
    open: boolean;
    variantId: string;
    variantLabel: string;
    sku?: string | null;
    available: number;
    reserved: number;
    canWrite: boolean;
    onclose: () => void;
    onStockUpdated: (variantId: string, next: { available: number; reserved: number }, markSaved: boolean) => void;
  }

  let {
    open = false,
    variantId,
    variantLabel,
    sku = null,
    available,
    reserved,
    canWrite,
    onclose,
    onStockUpdated,
  }: Props = $props();

  type ActiveTab = 'adjust' | 'count';
  type AdjustKind = 'restock' | 'return' | 'damage' | 'correction';

  function makeIdemKey(): string {
    if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
      return crypto.randomUUID();
    }
    return `stk_${Date.now()}_${Math.random().toString(36).slice(2, 10)}`;
  }

  let activeTab = $state<ActiveTab>('adjust');
  let direction = $state<'add' | 'remove'>('add');
  let amount = $state<number>(1);
  let kind = $state<AdjustKind>('restock');
  let note = $state('');
  let countTarget = $state<number>(0);
  let countNote = $state('');
  let expectedAvailable = $state<number>(0);

  let idemKey = $state<string>(makeIdemKey());
  let submitting = $state(false);
  let formError = $state('');
  let conflictWarning = $state('');

  let movements = $state<StockMovement[]>([]);
  let movementsLoading = $state(false);
  let loadedForVariant = '';

  function resetFormForOpen(vId: string, avail: number) {
    activeTab = 'adjust';
    direction = 'add';
    amount = 1;
    kind = 'restock';
    note = '';
    countTarget = avail;
    countNote = '';
    expectedAvailable = avail;
    idemKey = makeIdemKey();
    formError = '';
    conflictWarning = '';
    void fetchMovements(vId);
  }

  $effect(() => {
    if (open && variantId && loadedForVariant !== variantId) {
      loadedForVariant = variantId;
      resetFormForOpen(variantId, available);
    }
    if (!open) {
      loadedForVariant = '';
    }
  });

  async function fetchMovements(vId: string) {
    movementsLoading = true;
    try {
      const res = await api.get<{ data: StockMovement[] }>(
        `/api/v1/admin/commerce/stock/${encodeURIComponent(vId)}/movements?limit=15`
      );
      movements = res.data ?? [];
    } catch {
      movements = [];
    } finally {
      movementsLoading = false;
    }
  }

  function applyQuickChip(delta: number) {
    direction = delta >= 0 ? 'add' : 'remove';
    amount = Math.abs(delta);
    if (delta < 0 && kind === 'restock') {
      kind = 'damage';
    } else if (delta > 0 && kind === 'damage') {
      kind = 'restock';
    }
    idemKey = makeIdemKey();
  }

  const signedDelta = $derived.by(() => {
    const abs = Math.max(0, Math.floor(Number(amount) || 0));
    return direction === 'add' ? abs : -abs;
  });

  const previewAvailable = $derived(Math.max(0, available + signedDelta));

  async function submitAdjust(e: Event) {
    e.preventDefault();
    if (!canWrite || submitting || signedDelta === 0) return;

    submitting = true;
    formError = '';
    conflictWarning = '';
    try {
      const res = await api.post<{ data: { stock: { available: number; reserved: number }; movement: StockMovement } }>(
        '/api/v1/admin/commerce/stock/adjust',
        {
          variant_id: variantId,
          delta: signedDelta,
          kind,
          note: note.trim() || undefined,
          idempotency_key: idemKey,
        }
      );
      const next = res.data?.stock ?? { available: Math.max(0, available + signedDelta), reserved };
      expectedAvailable = next.available;
      countTarget = next.available;
      onStockUpdated(variantId, { available: next.available, reserved: next.reserved }, true);
      if (res.data?.movement) {
        movements = [res.data.movement, ...movements.filter((m) => m.id !== res.data.movement.id)].slice(0, 15);
      } else {
        void fetchMovements(variantId);
      }
      idemKey = makeIdemKey();
      note = '';
      amount = 1;
    } catch (err) {
      formError = err instanceof ApiClientError ? err.message : t('stock.saveError');
    } finally {
      submitting = false;
    }
  }

  async function submitPhysicalCount(e: Event) {
    e.preventDefault();
    if (!canWrite || submitting) return;

    const target = Math.max(0, Math.floor(Number(countTarget)));
    if (Number.isNaN(target)) return;

    submitting = true;
    formError = '';
    conflictWarning = '';
    try {
      const res = await api.post<{ data: { available: number; reserved: number } }>(
        '/api/v1/admin/commerce/stock',
        {
          variant_id: variantId,
          available: target,
          expected_available: expectedAvailable,
          note: countNote.trim() || undefined,
          idempotency_key: idemKey,
        }
      );
      const next = res.data ?? { available: target, reserved };
      expectedAvailable = next.available;
      countTarget = next.available;
      onStockUpdated(variantId, { available: next.available, reserved: next.reserved }, true);
      idemKey = makeIdemKey();
      countNote = '';
      void fetchMovements(variantId);
    } catch (err) {
      if (err instanceof ApiClientError && err.fields?.code === 'stock_conflict') {
        const liveAvail = Number(err.fields.current_available ?? available);
        const liveRes = Number(err.fields.current_reserved ?? reserved);
        expectedAvailable = liveAvail;
        onStockUpdated(variantId, { available: liveAvail, reserved: liveRes }, false);
        conflictWarning = t('stock.conflict.banner', { available: liveAvail, reserved: liveRes });
        idemKey = makeIdemKey();
      } else {
        formError = err instanceof ApiClientError ? err.message : t('stock.saveError');
      }
    } finally {
      submitting = false;
    }
  }

  function formatKind(k: StockMovement['kind']): string {
    switch (k) {
      case 'restock': return t('stock.kind.restock');
      case 'return': return t('stock.kind.return');
      case 'damage': return t('stock.kind.damage');
      case 'correction': return t('stock.kind.correction');
      case 'count': return t('stock.kind.count');
      default: return k;
    }
  }

  function formatWhen(raw: string): string {
    const dt = new Date(raw);
    if (Number.isNaN(dt.getTime())) return raw;
    return dt.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });
  }
</script>

<Modal
  {open}
  size="lg"
  title={`${t('stock.modal.title')}: ${variantLabel}`}
  description={sku ? `${sku} · ${t('stock.modal.current', { available, reserved })}` : t('stock.modal.current', { available, reserved })}
  {onclose}
>
  <div class="space-y-5">
    <!-- Mode Tabs -->
    <div class="flex gap-1 rounded-lg bg-muted p-1">
      <button
        type="button"
        class="flex-1 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer {activeTab === 'adjust' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
        onclick={() => { activeTab = 'adjust'; formError = ''; conflictWarning = ''; idemKey = makeIdemKey(); }}
      >
        {t('stock.tab.adjust')}
      </button>
      <button
        type="button"
        class="flex-1 rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer {activeTab === 'count' ? 'bg-background text-foreground shadow-xs' : 'text-muted-foreground hover:text-foreground'}"
        onclick={() => { activeTab = 'count'; countTarget = available; expectedAvailable = available; formError = ''; conflictWarning = ''; idemKey = makeIdemKey(); }}
      >
        {t('stock.tab.count')}
      </button>
    </div>

    {#if conflictWarning}
      <div class="rounded-lg border border-amber-500/40 bg-amber-500/10 p-3 text-xs text-amber-900 dark:text-amber-200" role="alert">
        {conflictWarning}
      </div>
    {/if}

    {#if formError}
      <div class="rounded-lg border border-destructive/30 bg-destructive/10 p-3 text-xs text-destructive" role="alert">
        {formError}
      </div>
    {/if}

    {#if activeTab === 'adjust'}
      <form onsubmit={submitAdjust} class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="inline-flex rounded-md border border-input p-0.5">
            <button
              type="button"
              class="rounded px-3 py-1 text-xs font-medium cursor-pointer {direction === 'add' ? 'bg-emerald-600 text-white' : 'text-muted-foreground hover:text-foreground'}"
              onclick={() => { direction = 'add'; if (kind === 'damage') kind = 'restock'; idemKey = makeIdemKey(); }}
            >
              {t('stock.adjust.modeAdd')}
            </button>
            <button
              type="button"
              class="rounded px-3 py-1 text-xs font-medium cursor-pointer {direction === 'remove' ? 'bg-destructive text-destructive-foreground' : 'text-muted-foreground hover:text-foreground'}"
              onclick={() => { direction = 'remove'; if (kind === 'restock') kind = 'damage'; idemKey = makeIdemKey(); }}
            >
              {t('stock.adjust.modeRemove')}
            </button>
          </div>

          <div class="flex items-center gap-1.5">
            {#each [1, 5, 10, -1] as chip}
              <button
                type="button"
                class="h-7 rounded border border-input bg-background px-2 font-mono text-xs hover:bg-accent cursor-pointer"
                onclick={() => applyQuickChip(chip)}
              >
                {chip > 0 ? `+${chip}` : chip}
              </button>
            {/each}
          </div>
        </div>

        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-xs font-medium text-foreground">{t('stock.adjust.amount')}</span>
            <input
              type="number"
              min="1"
              step="1"
              bind:value={amount}
              disabled={!canWrite || submitting}
              class="h-9 w-full rounded-md border border-input bg-background px-3 font-mono text-sm text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </label>

          <label class="block space-y-1">
            <span class="text-xs font-medium text-foreground">{t('stock.adjust.reason')}</span>
            <select
              bind:value={kind}
              disabled={!canWrite || submitting}
              class="h-9 w-full rounded-md border border-input bg-background px-2.5 text-xs text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            >
              <option value="restock">{t('stock.kind.restock')}</option>
              <option value="return">{t('stock.kind.return')}</option>
              <option value="damage">{t('stock.kind.damage')}</option>
              <option value="correction">{t('stock.kind.correction')}</option>
            </select>
          </label>
        </div>

        <label class="block space-y-1">
          <span class="text-xs font-medium text-foreground">{t('stock.adjust.note')}</span>
          <input
            type="text"
            maxlength="500"
            placeholder={t('stock.adjust.notePlaceholder')}
            bind:value={note}
            disabled={!canWrite || submitting}
            class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
          />
        </label>

        <div class="flex items-center justify-between pt-1">
          <span class="font-mono text-xs text-muted-foreground">
            {t('stock.adjust.preview', { next: previewAvailable })}
          </span>
          <Button type="submit" size="sm" disabled={!canWrite || submitting || signedDelta === 0}>
            {t('stock.adjust.submit')}
          </Button>
        </div>
      </form>
    {:else}
      <form onsubmit={submitPhysicalCount} class="space-y-4">
        <p class="text-xs text-muted-foreground">{t('stock.count.hint')}</p>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block space-y-1">
            <span class="text-xs font-medium text-foreground">{t('stock.count.target')}</span>
            <input
              type="number"
              min="0"
              step="1"
              bind:value={countTarget}
              disabled={!canWrite || submitting}
              class="h-9 w-full rounded-md border border-input bg-background px-3 font-mono text-sm text-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </label>

          <label class="block space-y-1">
            <span class="text-xs font-medium text-foreground">{t('stock.adjust.note')}</span>
            <input
              type="text"
              maxlength="500"
              placeholder={t('stock.adjust.notePlaceholder')}
              bind:value={countNote}
              disabled={!canWrite || submitting}
              class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring"
            />
          </label>
        </div>

        <div class="flex justify-end pt-1">
          <Button type="submit" size="sm" disabled={!canWrite || submitting}>
            {t('stock.count.submit')}
          </Button>
        </div>
      </form>
    {/if}

    <!-- Recent Movements Ledger -->
    <div class="border-t border-border pt-4">
      <h3 class="mb-2.5 text-xs font-semibold uppercase tracking-wide text-muted-foreground">
        {t('stock.movements.title')}
      </h3>

      {#if movementsLoading}
        <p class="text-xs text-muted-foreground">{t('stock.movements.loading')}</p>
      {:else if movements.length === 0}
        <p class="text-xs text-muted-foreground">{t('stock.movements.empty')}</p>
      {:else}
        <ul class="max-h-48 space-y-1.5 overflow-y-auto pr-1">
          {#each movements as mov (mov.id)}
            <li class="flex items-center justify-between gap-2 rounded-md border border-border/60 bg-muted/30 px-2.5 py-1.5 text-xs">
              <div class="min-w-0 flex items-center gap-2">
                <span class="font-mono font-semibold {mov.delta >= 0 ? 'text-emerald-600 dark:text-emerald-400' : 'text-destructive'}">
                  {mov.delta > 0 ? `+${mov.delta}` : mov.delta}
                </span>
                <span class="rounded bg-secondary px-1.5 py-0.5 text-[10px] font-medium text-secondary-foreground">
                  {formatKind(mov.kind)}
                </span>
                <span class="font-mono text-[11px] text-muted-foreground">
                  {mov.available_before} → {mov.available_after}
                </span>
                {#if mov.note}
                  <span class="truncate text-muted-foreground" title={mov.note}>· {mov.note}</span>
                {/if}
              </div>
              <span class="shrink-0 text-[11px] text-muted-foreground">{formatWhen(mov.created_at)}</span>
            </li>
          {/each}
        </ul>
      {/if}
    </div>
  </div>
</Modal>
