<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  import type { Snippet } from 'svelte';
  import Button from './Button.svelte';

  interface Props {
    open: boolean;
    title: string;
    description?: string;
    width?: 'sm' | 'md' | 'lg' | 'xl';
    onclose?: () => void;
    children?: Snippet;
    footer?: Snippet;
  }

  let {
    open = $bindable(false),
    title,
    description,
    width = 'md',
    onclose,
    children,
    footer,
  }: Props = $props();

  function close() {
    open = false;
    onclose?.();
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      close();
    }
  }

  const widthClass = $derived.by(() => {
    switch (width) {
      case 'sm': return 'max-w-sm';
      case 'lg': return 'max-w-xl';
      case 'xl': return 'max-w-2xl';
      default: return 'max-w-md';
    }
  });
</script>

<svelte:window onkeydown={handleKeydown} />

{#if open}
  <div use:portal class="fixed inset-0 z-[55] flex justify-end">
    <button
      type="button"
      class="fixed inset-0 bg-black/60 backdrop-blur-xs cursor-default"
      onclick={close}
      aria-label={t('common.closeBackdrop')}
      tabindex="-1"
    ></button>
    <div
      class="relative z-10 flex h-full w-full {widthClass} flex-col border-l border-border bg-card text-card-foreground shadow-2xl"
      role="dialog"
      aria-modal="true"
      aria-label={title}
    >
      <div class="flex items-center justify-between border-b border-border px-5 py-4">
        <div>
          <h2 class="text-base font-semibold tracking-tight text-foreground">{title}</h2>
          {#if description}
            <p class="mt-0.5 text-xs text-muted-foreground">{description}</p>
          {/if}
        </div>
        <Button
          variant="ghost"
          size="icon"
          class="h-8 w-8 text-muted-foreground hover:text-foreground"
          onclick={close}
          aria-label={t('common.closeModal')}
        >
          <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
            <line x1="18" y1="6" x2="6" y2="18"></line>
            <line x1="6" y1="6" x2="18" y2="18"></line>
          </svg>
        </Button>
      </div>

      <div class="flex-1 overflow-y-auto p-5">
        {#if children}
          {@render children()}
        {/if}
      </div>

      {#if footer}
        <div class="border-t border-border bg-muted/30 px-5 py-3">
          {@render footer()}
        </div>
      {/if}
    </div>
  </div>
{/if}
