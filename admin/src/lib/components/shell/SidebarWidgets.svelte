<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { sidebar } from '$lib/stores/sidebar.svelte';
  import { sidebarData } from '$lib/stores/sidebarData.svelte';
  import { getExtensionWidgets } from '$lib/extensions/registry';
  import LazyView from './LazyView.svelte';
  import RemoteExtensionHost from './RemoteExtensionHost.svelte';

  interface Props {
    slot: 'sidebar-bottom' | 'header-right';
    handleNavigate?: (path: string) => void;
  }

  let { slot, handleNavigate }: Props = $props();

  const queues = $derived(
    sidebarData.queues.filter((q) => (q.slot || 'sidebar-bottom') === slot && q.items?.length > 0),
  );

  const localWidgets = $derived(
    getExtensionWidgets(slot, auth.user?.role, (perm) => auth.hasPermission(perm)),
  );

  const remoteWidgets = $derived.by(() => {
    const out: { id: string; entry: string; order: number }[] = [];
    for (const ext of schema.appShell?.extensions || []) {
      for (const w of ext.widgets || []) {
        if (w.slot === slot) {
          out.push({ id: `${ext.id}:${w.id}`, entry: w.entry, order: w.order ?? 100 });
        }
      }
    }
    out.sort((a, b) => a.order - b.order);
    return out;
  });

  function navigateTo(href?: string) {
    if (!href) return;
    if (handleNavigate) {
      handleNavigate(href);
    } else {
      router.navigate(href);
    }
  }

  function pillClass(tone?: string): string {
    switch ((tone || '').toLowerCase()) {
      case 'warning':
        return 'bg-amber-500/15 text-amber-700 dark:text-amber-300 border-amber-500/30';
      case 'danger':
        return 'bg-destructive/12 text-destructive border-destructive/25';
      case 'success':
        return 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 border-emerald-500/25';
      case 'info':
        return 'bg-sky-500/12 text-sky-700 dark:text-sky-300 border-sky-500/25';
      default:
        return 'bg-muted text-muted-foreground border-border';
    }
  }

  function barClass(tone?: string): string {
    switch ((tone || '').toLowerCase()) {
      case 'warning':
        return 'bg-amber-500';
      case 'danger':
        return 'bg-destructive';
      case 'success':
        return 'bg-emerald-500';
      case 'info':
        return 'bg-sky-500';
      default:
        return 'bg-primary';
    }
  }
</script>

{#if slot === 'sidebar-bottom'}
  {#if sidebar.open && (queues.length > 0 || localWidgets.length > 0 || remoteWidgets.length > 0)}
    <div class="mt-3 space-y-2 px-0.5" data-testid="sidebar-bottom-widgets">
      {#each queues as group (group.id)}
        <div class="rounded-lg border border-sidebar-border/80 bg-background/70 p-2.5 shadow-2xs space-y-1.5" data-testid="sidebar-queue-{group.id}">
          <div class="text-[11px] font-medium tracking-wide text-muted-foreground truncate">
            {group.title}
          </div>
          <div class="space-y-1">
            {#each group.items as item (item.id)}
              {@const clickable = Boolean(item.href)}
              {#if clickable}
                <a
                  href="/admin{item.href?.startsWith('/') ? item.href : `/${item.href}`}"
                  onclick={() => navigateTo(item.href)}
                  class="block rounded-md px-1.5 py-1 text-xs hover:bg-sidebar-accent transition-colors"
                >
                  <div class="flex items-center justify-between gap-2">
                    <span class="truncate text-sidebar-foreground/85">{item.label}</span>
                    {#if item.value_text}
                      <span class="shrink-0 font-medium tabular-nums text-foreground">{item.value_text}</span>
                    {:else if typeof item.count === 'number'}
                      <span class="shrink-0 inline-flex min-w-5 items-center justify-center rounded-full border px-1.5 text-[10px] font-medium tabular-nums {pillClass(item.tone)}">
                        {item.count}
                      </span>
                    {/if}
                  </div>
                  {#if typeof item.progress === 'number'}
                    <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        class="h-full rounded-full transition-all duration-300 {barClass(item.tone)}"
                        style="width: {Math.max(0, Math.min(100, item.progress))}%"
                      ></div>
                    </div>
                  {/if}
                </a>
              {:else}
                <div class="px-1.5 py-1 text-xs">
                  <div class="flex items-center justify-between gap-2">
                    <span class="truncate text-sidebar-foreground/85">{item.label}</span>
                    {#if item.value_text}
                      <span class="shrink-0 font-medium tabular-nums text-foreground">{item.value_text}</span>
                    {:else if typeof item.count === 'number'}
                      <span class="shrink-0 inline-flex min-w-5 items-center justify-center rounded-full border px-1.5 text-[10px] font-medium tabular-nums {pillClass(item.tone)}">
                        {item.count}
                      </span>
                    {/if}
                  </div>
                  {#if typeof item.progress === 'number'}
                    <div class="mt-1 h-1.5 w-full overflow-hidden rounded-full bg-muted">
                      <div
                        class="h-full rounded-full transition-all duration-300 {barClass(item.tone)}"
                        style="width: {Math.max(0, Math.min(100, item.progress))}%"
                      ></div>
                    </div>
                  {/if}
                </div>
              {/if}
            {/each}
          </div>
        </div>
      {/each}

      {#each localWidgets as lw (`${lw.extensionId}:${lw.widget.id}`)}
        <LazyView load={lw.loader} withExtensionContext={true} />
      {/each}

      {#each remoteWidgets as rw (rw.id)}
        <RemoteExtensionHost url={rw.entry} />
      {/each}
    </div>
  {/if}
{:else if queues.length > 0 || localWidgets.length > 0 || remoteWidgets.length > 0}
  <div class="flex items-center gap-1.5" data-testid="header-right-widgets">
    {#each queues as group (group.id)}
      {#each group.items as item (item.id)}
        {#if item.href}
          <a
            href="/admin{item.href.startsWith('/') ? item.href : `/${item.href}`}"
            onclick={() => navigateTo(item.href)}
            data-testid="header-queue-chip"
            class="inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium transition-colors hover:opacity-90 {pillClass(item.tone)}"
          >
            <span class="truncate max-w-32">{item.label}</span>
            {#if item.value_text}
              <span class="tabular-nums font-semibold">{item.value_text}</span>
            {:else if typeof item.count === 'number'}
              <span class="tabular-nums font-semibold">{item.count}</span>
            {/if}
          </a>
        {:else}
          <span
            data-testid="header-queue-chip"
            class="inline-flex h-7 items-center gap-1.5 rounded-full border px-2.5 text-xs font-medium {pillClass(item.tone)}"
          >
            <span class="truncate max-w-32">{item.label}</span>
            {#if item.value_text}
              <span class="tabular-nums font-semibold">{item.value_text}</span>
            {:else if typeof item.count === 'number'}
              <span class="tabular-nums font-semibold">{item.count}</span>
            {/if}
          </span>
        {/if}
      {/each}
    {/each}

    {#each localWidgets as lw (`${lw.extensionId}:${lw.widget.id}`)}
      <LazyView load={lw.loader} withExtensionContext={true} />
    {/each}

    {#each remoteWidgets as rw (rw.id)}
      <RemoteExtensionHost url={rw.entry} />
    {/each}
  </div>
{/if}
