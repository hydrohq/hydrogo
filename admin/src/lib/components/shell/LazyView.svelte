<script lang="ts">
  // Code-splits a route view: the chunk for `load` downloads only once this
  // component is actually rendered, instead of being bundled into the app shell.
  import PageSpinner from '$lib/components/ui/PageSpinner.svelte';
  import { t } from '$lib/i18n/index.svelte';

  type Props = {
    load: () => Promise<{ default: unknown }>;
    props?: Record<string, unknown>;
    withExtensionContext?: boolean;
  };

  let { load, props = {}, withExtensionContext = false }: Props = $props();

  async function resolveView() {
    if (!withExtensionContext) {
      const mod = await load();
      return { Component: mod.default as any, resolvedProps: props };
    }
    const [mod, kit] = await Promise.all([load(), import('$lib/extensions/kit')]);
    return {
      Component: mod.default as any,
      resolvedProps: { ...props, ctx: kit.createExtensionContext() },
    };
  }
</script>

{#await resolveView()}
  <PageSpinner />
{:then view}
  {@const Component = view.Component}
  <Component {...view.resolvedProps} />
{:catch error}
  <div class="p-8 max-w-2xl mx-auto rounded-xl border border-destructive/30 bg-destructive/5 text-center space-y-2">
    <p class="text-sm font-medium text-destructive">{t('error.failedToLoadView')}</p>
    <p class="text-xs text-muted-foreground">{error instanceof Error ? error.message : String(error)}</p>
  </div>
{/await}
