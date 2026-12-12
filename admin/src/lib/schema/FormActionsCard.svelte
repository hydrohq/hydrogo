<script lang="ts">
  import { t } from '$lib/i18n/index.svelte';

  export interface ResolvedAction {
    label: string;
    href: string;
    isSvg: boolean;
  }

  let { actions }: { actions: ResolvedAction[] } = $props();
</script>

{#if actions.length > 0}
  <div class="rounded-xl border border-border bg-card p-5 shadow-xs space-y-3">
    <div class="text-xs font-semibold text-foreground">{t('schema.actions')}</div>
    {#each actions as act (act.href)}
      {#if act.isSvg}
        <div class="rounded-lg border border-border bg-background p-3 flex items-center justify-between gap-3">
          <img
            src={act.href}
            alt={act.label}
            class="size-16 rounded bg-white p-1 border border-border"
            onerror={(e) => { (e.currentTarget as HTMLElement).style.display = 'none'; }}
          />
          <a
            href={act.href}
            download
            class="inline-flex items-center h-8 px-3 rounded-md border border-input bg-card hover:bg-accent text-xs font-medium text-foreground"
          >{t('schema.downloadSvg')}</a>
        </div>
      {:else}
        <a
          href={act.href}
          target="_blank"
          rel="noopener noreferrer"
          class="w-full inline-flex items-center justify-between h-8 px-3 rounded-md border border-input bg-background hover:bg-accent text-xs font-medium text-foreground transition-colors"
        >
          <span>{act.label}</span>
          <span>↗</span>
        </a>
      {/if}
    {/each}
  </div>
{/if}
