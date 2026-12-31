<script lang="ts">
  import type { Field } from '$lib/api/types';
  import { t } from '$lib/i18n/index.svelte';
  import {
    MAX_RATING,
    clampRating,
    copyTextQuietly,
    isSafeExternalUrl,
    resolveCurrencyCode,
  } from './semanticFormats';

  interface Props {
    id: string;
    field: Field;
    formData: Record<string, unknown>;
    value: unknown;
    error?: string;
    disabled?: boolean;
    onchange: (next: unknown) => void;
  }

  let { id, field, formData, value, error, disabled = false, onchange }: Props = $props();
  let copied = $state(false);

  const label = $derived(field.label || field.id || field.name || '');
  const strVal = $derived(value === null || value === undefined ? '' : String(value));
  const currencyCode = $derived(resolveCurrencyCode(field, formData));
  const ratingVal = $derived(clampRating(value));

  async function handleCopy() {
    if (!strVal) return;
    if (await copyTextQuietly(strVal)) {
      copied = true;
      setTimeout(() => { copied = false; }, 1400);
    }
  }
</script>

<div class="space-y-1">
  <label for={id} class="text-xs font-medium text-foreground">
    {label}{#if field.required}<span class="text-destructive"> *</span>{/if}
  </label>

  {#if field.format === 'rating'}
    <div
      {id}
      role="radiogroup"
      aria-label={label}
      class="inline-flex items-center gap-1 rounded-md border border-input bg-background px-2.5 h-9"
    >
      {#each Array.from({ length: MAX_RATING }, (_, i) => i + 1) as star (star)}
        <button
          type="button"
          {disabled}
          role="radio"
          aria-checked={ratingVal === star}
          aria-label={t('schema.format.starLabel', { count: star })}
          class="text-base leading-none transition-colors cursor-pointer disabled:opacity-50 {star <= ratingVal ? 'text-amber-500' : 'text-muted-foreground/35 hover:text-amber-400'}"
          onclick={() => onchange(star === ratingVal ? '' : star)}
        >★</button>
      {/each}
      {#if ratingVal > 0 && !disabled}
        <button
          type="button"
          class="ms-2 text-[11px] text-muted-foreground hover:text-foreground cursor-pointer"
          onclick={() => onchange('')}
        >×</button>
      {/if}
    </div>
  {:else if field.format === 'currency' || field.format === 'percent'}
    <div class="flex items-stretch rounded-md border border-input bg-background overflow-hidden focus-within:ring-1 focus-within:ring-ring shadow-xs">
      <input
        {id}
        type="number"
        step="any"
        {disabled}
        required={field.required}
        placeholder={field.placeholder || '0.00'}
        value={strVal}
        oninput={(e) => {
          const raw = (e.currentTarget as HTMLInputElement).value;
          onchange(raw === '' ? '' : Number(raw));
        }}
        class="h-9 flex-1 bg-transparent px-3 text-xs font-mono tabular-nums text-foreground placeholder:text-muted-foreground focus:outline-none disabled:opacity-60"
      />
      <span class="inline-flex items-center px-2.5 border-s border-input bg-muted/40 text-[11px] font-mono font-medium text-muted-foreground select-none">
        {field.format === 'percent' ? '%' : (currencyCode || '¤')}
      </span>
    </div>
  {:else}
    <div class="flex items-center gap-1.5">
      <input
        {id}
        type={field.format === 'email' ? 'email' : field.format === 'phone' ? 'tel' : 'url'}
        {disabled}
        required={field.required}
        placeholder={field.placeholder || (field.format === 'email' ? 'name@example.com' : field.format === 'phone' ? '+1 555 010 9988' : 'https://example.com')}
        value={strVal}
        oninput={(e) => onchange((e.currentTarget as HTMLInputElement).value)}
        class="h-9 flex-1 rounded-md border border-input bg-background px-3 text-xs text-foreground placeholder:text-muted-foreground focus:outline-none focus:ring-1 focus:ring-ring shadow-xs disabled:opacity-60"
      />
      {#if strVal}
        {#if field.format === 'email'}
          <a
            href={`mailto:${strVal}`}
            class="h-9 px-2.5 inline-flex items-center rounded-md border border-input bg-background hover:bg-accent text-xs text-muted-foreground hover:text-foreground transition-colors"
            title={t('schema.format.sendEmail')}
          >@</a>
        {:else if field.format === 'phone'}
          <a
            href={`tel:${strVal}`}
            class="h-9 px-2.5 inline-flex items-center rounded-md border border-input bg-background hover:bg-accent text-xs text-muted-foreground hover:text-foreground transition-colors"
            title={t('schema.format.callPhone')}
            aria-label={t('schema.format.callPhone')}
          >
            <svg class="size-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07 19.5 19.5 0 0 1-6-6 19.79 19.79 0 0 1-3.07-8.67A2 2 0 0 1 4.11 2h3a2 2 0 0 1 2 1.72 12.84 12.84 0 0 0 .7 2.81 2 2 0 0 1-.45 2.11L8.09 9.91a16 16 0 0 0 6 6l1.27-1.27a2 2 0 0 1 2.11-.45 12.84 12.84 0 0 0 2.81.7A2 2 0 0 1 22 16.92z"></path></svg>
          </a>
        {:else if field.format === 'url' && isSafeExternalUrl(strVal)}
          <a
            href={strVal}
            target="_blank"
            rel="noopener noreferrer"
            class="h-9 px-2.5 inline-flex items-center rounded-md border border-input bg-background hover:bg-accent text-xs text-muted-foreground hover:text-foreground transition-colors"
            title={t('schema.format.openLink')}
          >↗</a>
        {/if}
        <button
          type="button"
          class="h-9 px-2.5 rounded-md border border-input bg-background hover:bg-accent text-[11px] font-medium text-muted-foreground hover:text-foreground transition-colors cursor-pointer"
          onclick={handleCopy}
        >{copied ? '✓' : t('common.copy')}</button>
      {/if}
    </div>
  {/if}

  {#if error}
    <p class="text-xs text-destructive font-medium">{error}</p>
  {/if}
</div>
