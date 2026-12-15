<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';

  export interface FilterMenuOption {
    value: string;
    label: string;
  }

  interface Props {
    label: string;
    value: string;
    options: FilterMenuOption[];
    onchange: (nextValue: string) => void;
  }

  let { label, value, options, onchange }: Props = $props();

  let open = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);

  const selectedLabel = $derived(
    value === '' ? '' : (options.find((o) => o.value === value)?.label ?? value)
  );

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) open = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }

  function pick(nextVal: string) {
    open = false;
    onchange(nextVal);
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

<div class="relative inline-flex items-center" bind:this={containerEl}>
  <button
    type="button"
    aria-label={label}
    aria-haspopup="menu"
    aria-expanded={open}
    onclick={() => { open = !open; }}
    class="inline-flex items-center gap-1.5 h-8 px-2.5 rounded-md border text-xs font-medium transition-colors cursor-pointer shadow-xs {value
      ? 'border-primary/40 bg-primary/10 text-foreground pr-7'
      : 'border-input bg-background hover:bg-accent text-muted-foreground hover:text-foreground'}"
  >
    <svg class="size-3.5 text-muted-foreground shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
      <polygon points="22 3 2 3 10 12.46 10 19 14 21 14 12.46 22 3"></polygon>
    </svg>
    <span>{value ? `${label}: ${selectedLabel}` : label}</span>
    {#if !value}
      <svg class="size-3 text-muted-foreground/70 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <path d="m6 9 6 6 6-6"></path>
      </svg>
    {/if}
  </button>

  {#if value}
    <button
      type="button"
      aria-label={t('schema.filter.clear')}
      onclick={(e) => {
        e.stopPropagation();
        pick('');
      }}
      class="absolute right-1.5 size-4 inline-flex items-center justify-center rounded-sm text-muted-foreground hover:text-foreground hover:bg-accent cursor-pointer"
    >
      <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <path d="M18 6 6 18M6 6l12 12"></path>
      </svg>
    </button>
  {/if}

  {#if open}
    <div
      role="menu"
      aria-label={label}
      class="absolute left-0 top-full mt-1.5 z-40 min-w-[11rem] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-1 space-y-0.5"
    >
      <button
        type="button"
        role="menuitemradio"
        aria-checked={value === ''}
        onclick={() => pick('')}
        class="w-full flex items-center justify-between px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer {value === ''
          ? 'font-semibold text-foreground bg-accent/60'
          : 'text-muted-foreground'}"
      >
        <span>{t('schema.filterAll', { label })}</span>
      </button>
      {#each options as opt (opt.value)}
        <button
          type="button"
          role="menuitemradio"
          aria-checked={value === opt.value}
          onclick={() => pick(opt.value)}
          class="w-full flex items-center justify-between gap-2 px-2.5 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer {value === opt.value
            ? 'font-semibold text-foreground bg-accent/60'
            : 'text-foreground'}"
        >
          <span class="truncate">{opt.label}</span>
          {#if value === opt.value}
            <svg class="size-3.5 text-primary shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
              <polyline points="20 6 9 17 4 12"></polyline>
            </svg>
          {/if}
        </button>
      {/each}
    </div>
  {/if}
</div>
