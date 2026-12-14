<script lang="ts">
  // Code-splits a route view: caches the async loader promise per `(load, withExtensionContext)`
  // while passing `props` reactively so route changes (e.g. /content/a -> /content/b) work cleanly.
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';

  type Props = {
    load: () => Promise<{ default: unknown }>;
    props?: Record<string, unknown>;
    withExtensionContext?: boolean;
  };

  let { load, props = {}, withExtensionContext = false }: Props = $props();

  async function resolveComponent(
    loader: () => Promise<{ default: unknown }>,
    needsCtx: boolean,
  ) {
    if (!needsCtx) {
      const mod = await loader();
      return { Component: mod.default as any, ctx: undefined as unknown };
    }
    const [mod, kit] = await Promise.all([loader(), import('$lib/extensions/kit')]);
    return {
      Component: mod.default as any,
      ctx: kit.createExtensionContext(),
    };
  }

  const componentPromise = $derived(resolveComponent(load, withExtensionContext));
</script>

{#await componentPromise}
  <PageSpinner />
{:then view}
  {@const Component = view.Component}
  {#if withExtensionContext}
    <Component {...props} ctx={view.ctx} />
  {:else}
    <Component {...props} />
  {/if}
{:catch error}
  <div class="p-8 max-w-2xl mx-auto rounded-xl border border-destructive/30 bg-destructive/5 text-center space-y-2">
    <p class="text-sm font-medium text-destructive">{t('error.failedToLoadView')}</p>
    <p class="text-xs text-muted-foreground">{error instanceof Error ? error.message : String(error)}</p>
  </div>
{/await}
