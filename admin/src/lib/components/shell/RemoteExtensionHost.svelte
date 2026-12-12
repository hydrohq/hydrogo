<script lang="ts">
  import { api } from '$lib/api/client';
  import { router } from '$lib/router.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import { sidebarData } from '$lib/stores/sidebarData.svelte';

  interface Props {
    url: string;
    routePath?: string;
    params?: Record<string, string>;
    className?: string;
  }

  let { url, routePath = '', params = {}, className = '' }: Props = $props();
  let container: HTMLDivElement | undefined = $state();
  let errorMessage = $state('');
  let loading = $state(true);

  function isSafeSameOriginExtUrl(raw: string): boolean {
    const trimmed = (raw || '').trim();
    return trimmed.startsWith('/admin/ext/') && !trimmed.includes('..') && !/[\r\n]/.test(trimmed);
  }

  $effect(() => {
    const targetUrl = url;
    const host = container;
    if (!host) return;

    let cancelled = false;
    let cleanup: (() => void) | undefined;

    if (!isSafeSameOriginExtUrl(targetUrl)) {
      errorMessage = 'Extension module blocked: invalid entry path.';
      loading = false;
      return;
    }

    loading = true;
    errorMessage = '';

    void (async () => {
      try {
        const mod = (await import(/* @vite-ignore */ targetUrl)) as {
          mount?: (el: HTMLElement, ctx: unknown) => (() => void) | void;
          default?: ((el: HTMLElement, ctx: unknown) => (() => void) | void) | { mount?: (el: HTMLElement, ctx: unknown) => (() => void) | void };
        };
        if (cancelled) return;
        const mountFn =
          typeof mod.mount === 'function'
            ? mod.mount
            : typeof mod.default === 'function'
              ? mod.default
              : mod.default && typeof mod.default.mount === 'function'
                ? mod.default.mount
                : null;
        if (!mountFn) {
          errorMessage = 'Extension entry does not export a mount(el, ctx) function.';
          loading = false;
          return;
        }
        host.innerHTML = '';
        const maybeCleanup = mountFn(host, {
          api,
          router,
          auth,
          routePath,
          params,
          query: Object.fromEntries(router.query.entries()),
          refreshSidebar: () => sidebarData.refresh(),
        });
        if (typeof maybeCleanup === 'function') {
          cleanup = maybeCleanup;
        }
        loading = false;
      } catch (err: any) {
        if (cancelled) return;
        errorMessage = err?.message || 'Failed to load extension module.';
        loading = false;
      }
    })();

    return () => {
      cancelled = true;
      if (cleanup) {
        try {
          cleanup();
        } catch {}
      }
    };
  });
</script>

{#if errorMessage}
  <div class="rounded-lg border border-destructive/30 bg-destructive/5 p-3 text-xs text-destructive {className}">
    {errorMessage}
  </div>
{:else}
  <div class="relative {className}">
    {#if loading}
      <div class="h-6 w-24 animate-pulse rounded bg-muted/60"></div>
    {/if}
    <div bind:this={container} class="w-full"></div>
  </div>
{/if}
