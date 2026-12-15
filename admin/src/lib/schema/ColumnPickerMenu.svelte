<script lang="ts">
  import type { Field } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import { fieldKeyOf } from './filterRules';

  interface Props {
    allFields: Field[];
    visibleKeys: string[];
    hasCustomColumns: boolean;
    onchange: (nextKeys: string[] | null) => void;
  }

  let { allFields, visibleKeys, hasCustomColumns, onchange }: Props = $props();

  let open = $state(false);
  let containerEl = $state<HTMLDivElement | null>(null);

  function handleWindowClick(e: MouseEvent) {
    if (!open || !containerEl) return;
    if (!containerEl.contains(e.target as Node)) open = false;
  }

  function handleWindowKey(e: KeyboardEvent) {
    if (open && e.key === 'Escape') open = false;
  }

  function toggleColumn(key: string) {
    const isVisible = visibleKeys.includes(key);
    if (isVisible) {
      if (visibleKeys.length <= 1) return;
      onchange(visibleKeys.filter((k) => k !== key));
      return;
    }
    const orderSet = new Set([...visibleKeys, key]);
    const ordered = allFields.map(fieldKeyOf).filter((k) => orderSet.has(k));
    onchange(ordered);
  }
</script>

<svelte:window onclick={handleWindowClick} onkeydown={handleWindowKey} />

{#if allFields.length > 0}
  <div class="relative inline-flex items-center" bind:this={containerEl}>
    <button
      type="button"
      data-testid="columns-picker-trigger"
      aria-haspopup="menu"
      aria-expanded={open}
      onclick={() => { open = !open; }}
      class="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border text-xs font-medium transition-colors cursor-pointer {hasCustomColumns
        ? 'border-border bg-muted text-foreground'
        : 'border-border/70 sm:border-transparent hover:border-border bg-transparent hover:bg-muted/70 text-muted-foreground hover:text-foreground'}"
    >
      <svg class="size-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
        <rect x="3" y="3" width="18" height="18" rx="2"></rect>
        <line x1="9" y1="3" x2="9" y2="21"></line>
        <line x1="15" y1="3" x2="15" y2="21"></line>
      </svg>
      <span>{t('schema.columns.button')}</span>
      <span class="text-[11px] font-mono tabular-nums text-muted-foreground">
        {visibleKeys.length}/{allFields.length}
      </span>
    </button>

    {#if open}
      <div
        role="menu"
        aria-label={t('schema.columns.title')}
        class="absolute left-0 sm:left-auto sm:right-0 top-full mt-1.5 z-40 w-56 max-w-[calc(100vw-2rem)] rounded-xl border border-border bg-popover text-popover-foreground shadow-lg p-1.5 space-y-1"
      >
        <div class="flex items-center justify-between px-2 py-1 border-b border-border/60">
          <span class="text-[11px] font-semibold text-muted-foreground">{t('schema.columns.title')}</span>
          {#if hasCustomColumns}
            <button
              type="button"
              onclick={() => {
                onchange(null);
                open = false;
              }}
              class="text-[11px] font-medium text-primary hover:underline cursor-pointer"
            >{t('schema.columns.reset')}</button>
          {/if}
        </div>
        <div class="max-h-64 overflow-y-auto space-y-0.5 py-0.5">
          {#each allFields as field (fieldKeyOf(field))}
            {@const key = fieldKeyOf(field)}
            {@const checked = visibleKeys.includes(key)}
            {@const disabled = checked && visibleKeys.length <= 1}
            <button
              type="button"
              role="menuitemcheckbox"
              aria-checked={checked}
              {disabled}
              data-column-option={key}
              onclick={() => toggleColumn(key)}
              class="w-full flex items-center justify-between gap-2 px-2 py-1.5 rounded-lg text-xs text-left hover:bg-accent transition-colors cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed"
            >
              <span class="truncate text-foreground">{field.label || key}</span>
              <span
                class="size-4 inline-flex items-center justify-center rounded border shrink-0 {checked
                  ? 'border-primary bg-primary text-primary-foreground'
                  : 'border-input bg-background'}"
              >
                {#if checked}
                  <svg class="size-3" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3">
                    <polyline points="20 6 9 17 4 12"></polyline>
                  </svg>
                {/if}
              </span>
            </button>
          {/each}
        </div>
      </div>
    {/if}
  </div>
{/if}
