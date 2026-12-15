<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import { router } from '$lib/router.svelte';
  import { t } from '$lib/i18n/index.svelte';
  import DashboardStudio from '$lib/components/dashboard/DashboardStudio.svelte';
  import GettingStarted from '$lib/components/dashboard/GettingStarted.svelte';
  import { schema } from '$lib/stores/schema.svelte';

  let updateAvailableVersion = $state<string | null>(null);
  let hasContent = $state(true);

  const isStore = $derived(schema.modules?.commerce === true);

  onMount(async () => {
    const [dashRes, updRes] = await Promise.allSettled([
      api.get<any>('/api/v1/admin/dashboard'),
      api.get<any>('/api/v1/admin/system/updates'),
    ]);
    if (dashRes.status === 'fulfilled' && dashRes.value?.data) {
      const c = dashRes.value.data.content;
      hasContent = Boolean(c?.pages_published || c?.news_published);
    }
    if (updRes.status === 'fulfilled' && updRes.value?.data?.update_available) {
      updateAvailableVersion = updRes.value.data.latest_version;
    }
  });
</script>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-4">
    {#if updateAvailableVersion}
      <div class="rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-2.5 flex items-center justify-between gap-3 text-xs">
        <span class="font-medium text-amber-800 dark:text-amber-300">{t('system.updates.dashboardBanner', { version: updateAvailableVersion })}</span>
        <button
          type="button"
          onclick={() => router.navigate('/system?tab=updates')}
          class="font-semibold text-primary hover:underline shrink-0 cursor-pointer"
        >
          {t('system.updates.viewTab')}
        </button>
      </div>
    {/if}

    {#if !isStore && !hasContent}
      <GettingStarted collectionId={schema.modules.pages ? undefined : schema.collections[0]?.id} />
    {/if}

    <DashboardStudio />
  </div>
</div>
