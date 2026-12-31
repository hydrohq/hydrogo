<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';
  import { portal } from '$lib/actions/portal';
  interface Props {
    open: boolean;
    title: string;
    description?: string;
    confirmLabel?: string;
    cancelLabel?: string;
    variant?: 'destructive' | 'primary';
    requireText?: string;
    loading?: boolean;
    onconfirm: () => void | Promise<void>;
    oncancel: () => void;
  }

  let {
    open = false,
    title,
    description,
    confirmLabel,
    cancelLabel,
    variant = 'destructive',
    requireText = '',
    loading = false,
    onconfirm,
    oncancel,
  }: Props = $props();

  let typedText = $state('');

  $effect(() => {
    if (open) {
      typedText = '';
    }
  });

  const descriptionText = $derived(description ?? t('confirm.description'));
  const confirmText = $derived(confirmLabel ?? t('common.delete'));
  const cancelText = $derived(cancelLabel ?? t('common.cancel'));
  const needsTypedMatch = $derived(Boolean(requireText && requireText.trim().length > 0));
  const confirmBlocked = $derived(loading || (needsTypedMatch && typedText.trim() !== requireText.trim()));

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && open) {
      // Swallow Esc so a Modal underneath does not close along with the confirm.
      e.stopPropagation();
      if (!loading) oncancel();
    }
  }
</script>

<svelte:window onkeydowncapture={handleKeydown} />

{#if open}
  <!-- z-[75]: a confirm must always sit above any Modal/drawer (z-[55]/z-[65]) that opened it. -->
  <div use:portal class="fixed inset-0 z-[75] flex items-center justify-center p-4 sm:p-0">
    <!-- Backdrop with smooth blur -->
    <div
      class="fixed inset-0 bg-black/60 backdrop-blur-xs transition-opacity animate-in fade-in"
      onclick={() => { if (!loading) oncancel(); }}
      aria-hidden="true"
    ></div>

    <!-- Dialog Card -->
    <div
      class="relative z-10 w-full max-w-md transform overflow-hidden rounded-xl border border-border bg-card p-6 text-card-foreground shadow-xl transition-all sm:my-8 animate-in fade-in zoom-in-95 duration-150"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="dialog-title"
    >
      <div class="flex items-start gap-4">
        <!-- Icon Badge -->
        {#if variant === 'destructive'}
          <div class="size-10 rounded-full bg-destructive/10 text-destructive flex items-center justify-center shrink-0">
            <svg class="size-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <path d="M3 6h18"></path>
              <path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"></path>
              <path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"></path>
              <line x1="10" y1="11" x2="10" y2="17"></line>
              <line x1="14" y1="11" x2="14" y2="17"></line>
            </svg>
          </div>
        {:else}
          <div class="size-10 rounded-full bg-primary/10 text-primary flex items-center justify-center shrink-0">
            <svg class="size-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round">
              <circle cx="12" cy="12" r="10"></circle>
              <line x1="12" y1="8" x2="12" y2="12"></line>
              <line x1="12" y1="16" x2="12.01" y2="16"></line>
            </svg>
          </div>
        {/if}

        <div class="flex-1 space-y-1.5">
          <h3 id="dialog-title" class="text-base font-semibold text-foreground leading-none">
            {title}
          </h3>
          <p class="text-xs text-muted-foreground leading-relaxed">
            {descriptionText}
          </p>
          {#if needsTypedMatch}
            <div class="pt-2 space-y-1.5">
              <label for="confirm-require-input" class="block text-xs font-medium text-foreground">
                {t('confirm.typeToConfirm', { text: requireText.trim() })}
              </label>
              <input
                id="confirm-require-input"
                data-testid="confirm-require-input"
                type="text"
                autocomplete="off"
                placeholder={t('confirm.typePlaceholder', { text: requireText.trim() })}
                bind:value={typedText}
                class="h-9 w-full rounded-md border border-input bg-background px-3 text-xs font-mono text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring shadow-xs"
              />
            </div>
          {/if}
        </div>
      </div>

      <!-- Action Buttons -->
      <div class="mt-6 flex items-center justify-end gap-2.5">
        <button
          type="button"
          disabled={loading}
          onclick={oncancel}
          class="h-9 px-4 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors cursor-pointer shadow-xs disabled:opacity-50"
        >
          {cancelText}
        </button>

        <button
          type="button"
          disabled={confirmBlocked}
          onclick={onconfirm}
          class="h-9 px-4 rounded-md text-xs font-medium transition-colors shadow-xs flex items-center gap-1.5 disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer {variant === 'destructive' ? 'bg-destructive text-destructive-foreground hover:bg-destructive/90' : 'bg-primary text-primary-foreground hover:bg-primary/90'}"
        >
          {#if loading}
            <div class="size-3 animate-spin rounded-full border-2 border-current border-t-transparent"></div>
          {/if}
          <span>{confirmText}</span>
        </button>
      </div>
    </div>
  </div>
{/if}
