<script lang="ts">
  import type { Snippet } from 'svelte';
  import type { CardHeight, CardWidth, DashboardCardInstance } from '$lib/stores/dashboardLayout.svelte';
  import type { CardSizeOption } from './cardCatalog';
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    card: DashboardCardInstance;
    index: number;
    totalCards: number;
    editMode: boolean;
    allowedSizes: CardSizeOption[];
    isDraggingOver?: boolean;
    onResize: (w: CardWidth, h: CardHeight) => void;
    onDuplicate: () => void;
    onRemove: () => void;
    onMoveStep: (delta: number) => void;
    onDragStart: () => void;
    onDragEnter: () => void;
    onDrop: () => void;
    onDragEnd: () => void;
    children: Snippet;
  }

  let {
    card,
    index,
    totalCards,
    editMode,
    allowedSizes,
    isDraggingOver = false,
    onResize,
    onDuplicate,
    onRemove,
    onMoveStep,
    onDragStart,
    onDragEnter,
    onDrop,
    onDragEnd,
    children,
  }: Props = $props();

  let sizeOpen = $state(false);
  let menuEl = $state<HTMLDivElement | null>(null);

  const widthClass = $derived.by(() => {
    switch (card.w) {
      case 12:
        return 'col-span-12';
      case 8:
        return 'col-span-12 lg:col-span-8';
      case 6:
        return 'col-span-12 md:col-span-6';
      case 4:
        return 'col-span-12 md:col-span-6 lg:col-span-4';
      case 3:
      default:
        return 'col-span-12 sm:col-span-6 lg:col-span-3';
    }
  });

  const heightClass = $derived(
    card.h === 6 ? 'min-h-[380px]' : card.h === 4 ? 'min-h-[296px]' : 'min-h-[136px]'
  );

  function handleWindowClick(e: MouseEvent) {
    if (sizeOpen && menuEl && !menuEl.contains(e.target as Node)) {
      sizeOpen = false;
    }
  }
</script>

<svelte:window onclick={handleWindowClick} />

<div
  role="group"
  draggable={editMode}
  ondragstart={() => onDragStart()}
  ondragover={(e) => {
    if (!editMode) return;
    e.preventDefault();
  }}
  ondragenter={() => { if (editMode) onDragEnter(); }}
  ondrop={(e) => {
    if (!editMode) return;
    e.preventDefault();
    onDrop();
  }}
  ondragend={() => onDragEnd()}
  data-dashboard-card={card.cardId}
  class="relative flex flex-col {widthClass} {heightClass} {editMode
    ? 'rounded-lg outline-1 outline-dashed ' + (isDraggingOver ? 'outline-primary ring-2 ring-primary/30' : 'outline-muted-foreground/50')
    : ''}"
>
  <div class="flex h-full flex-1 flex-col {editMode ? 'opacity-90' : ''}">
    {@render children()}
  </div>

  {#if editMode}
    <div
      bind:this={menuEl}
      class="absolute right-2 top-2 z-20 flex items-center gap-0.5 rounded-md border border-border bg-background/95 p-0.5 text-xs shadow-sm backdrop-blur-xs"
    >
      <span
        class="inline-flex size-6 items-center justify-center rounded text-muted-foreground cursor-grab hover:bg-accent hover:text-foreground"
        title={t('dashboard.studio.moveCard')}
        aria-label={t('dashboard.studio.moveCard')}
      >
        <svg class="size-3.5" viewBox="0 0 24 24" fill="currentColor">
          <circle cx="9" cy="6" r="1.5" /><circle cx="15" cy="6" r="1.5" />
          <circle cx="9" cy="12" r="1.5" /><circle cx="15" cy="12" r="1.5" />
          <circle cx="9" cy="18" r="1.5" /><circle cx="15" cy="18" r="1.5" />
        </svg>
      </span>

      {#if index > 0}
        <button
          type="button"
          onclick={() => onMoveStep(-1)}
          title={t('dashboard.studio.moveEarlier')}
          aria-label={t('dashboard.studio.moveEarlier')}
          class="inline-flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
        >
          ←
        </button>
      {/if}
      {#if index < totalCards - 1}
        <button
          type="button"
          onclick={() => onMoveStep(1)}
          title={t('dashboard.studio.moveLater')}
          aria-label={t('dashboard.studio.moveLater')}
          class="inline-flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
        >
          →
        </button>
      {/if}

      <div class="relative">
        <button
          type="button"
          data-testid="card-size-trigger"
          onclick={() => { sizeOpen = !sizeOpen; }}
          class="inline-flex h-6 items-center gap-1 rounded px-1.5 text-[11px] font-mono text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
        >
          <span>{card.w}×{card.h}</span>
          <svg class="size-2.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="m6 9 6 6 6-6" />
          </svg>
        </button>

        {#if sizeOpen}
          <div class="absolute right-0 top-full z-30 mt-1 w-36 rounded-lg border border-border bg-popover p-1 shadow-lg">
            <div class="px-2 py-1 text-[10px] font-medium uppercase tracking-wider text-muted-foreground">
              {t('dashboard.studio.sizeMenu')}
            </div>
            {#each allowedSizes as sz (`${sz.w}x${sz.h}`)}
              {@const selected = sz.w === card.w && sz.h === card.h}
              <button
                type="button"
                data-size-option={`${sz.w}x${sz.h}`}
                onclick={() => {
                  sizeOpen = false;
                  onResize(sz.w, sz.h);
                }}
                class="flex w-full items-center justify-between rounded-md px-2 py-1 text-xs font-mono cursor-pointer {selected
                  ? 'bg-accent font-medium text-foreground'
                  : 'text-foreground/85 hover:bg-accent/60'}"
              >
                <span>{sz.w}×{sz.h}</span>
                {#if selected}
                  <span class="text-primary">✓</span>
                {/if}
              </button>
            {/each}
          </div>
        {/if}
      </div>

      <button
        type="button"
        onclick={onDuplicate}
        title={t('dashboard.studio.duplicateCard')}
        aria-label={t('dashboard.studio.duplicateCard')}
        class="inline-flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-accent hover:text-foreground cursor-pointer"
      >
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75">
          <rect x="9" y="9" width="13" height="13" rx="2" />
          <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
        </svg>
      </button>

      <button
        type="button"
        data-testid="remove-card-btn"
        onclick={onRemove}
        title={t('dashboard.studio.removeCard')}
        aria-label={t('dashboard.studio.removeCard')}
        class="inline-flex size-6 items-center justify-center rounded text-muted-foreground hover:bg-destructive/15 hover:text-destructive cursor-pointer"
      >
        <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75">
          <path d="M3 6h18" />
          <path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6" />
          <path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2" />
        </svg>
      </button>
    </div>

    <div class="pointer-events-none absolute inset-x-0 bottom-0 flex justify-center">
      <span class="mb-1 h-1 w-8 rounded-full bg-muted-foreground/30"></span>
    </div>
  {/if}
</div>
