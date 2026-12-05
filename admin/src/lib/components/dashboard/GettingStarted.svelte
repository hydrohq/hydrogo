<script lang="ts">
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';

  interface Props {
    /** Content type the first steps point at; omit it to point at pages. */
    collectionId?: string;
  }

  let { collectionId }: Props = $props();

  const DISMISS_KEY = 'hydro.gettingStarted.dismissed';
  let dismissed = $state(readDismissed());

  function readDismissed(): boolean {
    try {
      return localStorage.getItem(DISMISS_KEY) === '1';
    } catch {
      return false;
    }
  }

  function dismiss() {
    dismissed = true;
    try {
      localStorage.setItem(DISMISS_KEY, '1');
    } catch {
      /* storage unavailable: hidden for this page load only */
    }
  }

  const createPath = $derived(collectionId ? `/content/${collectionId}/new` : '/pages');
  const apiPath = $derived(collectionId ? `/api/v1/content/${collectionId}` : '/api/v1/pages');
  const origin = typeof location === 'undefined' ? '' : location.origin;
</script>

{#if !dismissed}
  <section class="rounded-lg border bg-card p-5" aria-labelledby="getting-started-title">
    <div class="flex items-start justify-between gap-4">
      <div>
        <h2 id="getting-started-title" class="text-sm font-semibold">{t('dashboard.start.title')}</h2>
        <p class="mt-1 text-xs text-muted-foreground">{t('dashboard.start.subtitle')}</p>
      </div>
      <button type="button" onclick={dismiss} class="text-xs text-muted-foreground hover:text-foreground cursor-pointer">
        {t('dashboard.start.dismiss')}
      </button>
    </div>
    <ol class="mt-4 grid gap-3 md:grid-cols-3 text-xs">
      <li class="rounded-md border p-3">
        <p class="font-medium">1. {t('dashboard.start.create')}</p>
        <button type="button" onclick={() => router.navigate(createPath)} class="mt-2 font-semibold text-primary hover:underline cursor-pointer">
          {t('dashboard.start.createAction')}
        </button>
      </li>
      <li class="rounded-md border p-3">
        <p class="font-medium">2. {t('dashboard.start.read')}</p>
        <code class="mt-2 block break-all rounded bg-muted px-2 py-1 font-mono text-[11px]">curl {origin}{apiPath}</code>
      </li>
      <li class="rounded-md border p-3">
        <p class="font-medium">3. {t('dashboard.start.connect')}</p>
        <a href="https://hydrogo.dev/docs" target="_blank" rel="noopener noreferrer" class="mt-2 inline-block font-semibold text-primary hover:underline">
          {t('dashboard.start.docs')}
        </a>
      </li>
    </ol>
  </section>
{/if}
