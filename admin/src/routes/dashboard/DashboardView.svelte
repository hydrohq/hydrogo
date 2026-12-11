<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '$lib/api/client';
  import { router } from '$lib/router.svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';
  import SectionCards from '$lib/components/dashboard/SectionCards.svelte';
  import ChartAreaInteractive from '$lib/components/dashboard/ChartAreaInteractive.svelte';
  import DataTable from '$lib/components/dashboard/DataTable.svelte';
  import CommerceDashboard from '$lib/components/dashboard/CommerceDashboard.svelte';
  import GettingStarted from '$lib/components/dashboard/GettingStarted.svelte';
  import { schema } from '$lib/stores/schema.svelte';

  interface DashboardData {
    content?: {
      pages_published: number;
      news_published: number;
    };
    members?: {
      total_members: number;
      active_members: number;
      verified_members: number;
    };
    runtime?: {
      uptime_seconds: number;
      requests: number;
      views: number;
      errors: number;
      avg_latency_ms: number;
    };
    analytics?: {
      unique_visitors_today: number;
      daily?: Array<{
        Day?: string;
        Metric: string;
        Dimension?: string;
        EventCount: number;
      }>;
    };
  }

  let data = $state<DashboardData | null>(null);
  let updateAvailableVersion = $state<string | null>(null);
  let setupNeedsWizard = $state(false);
  let setupProgressPct = $state(0);
  // A store gets the commerce overview; the pages/news cards only make sense for a content site.
  const isStore = $derived(schema.modules?.commerce === true);
  const isTr = $derived(i18n.locale === 'tr');

  onMount(async () => {
    const reqs: Array<Promise<any>> = [
      api.get<any>('/api/v1/admin/dashboard'),
      api.get<any>('/api/v1/admin/system/updates'),
    ];
    if (schema.platform) {
      reqs.push(api.get<any>('/api/v1/admin/workspace/onboarding'));
    }
    const results = await Promise.allSettled(reqs);
    const dashRes = results[0];
    const updRes = results[1];
    const onbRes = results[2];

    if (dashRes.status === 'fulfilled' && dashRes.value?.data) {
      data = dashRes.value.data;
    }
    if (updRes.status === 'fulfilled' && updRes.value?.data?.update_available) {
      updateAvailableVersion = updRes.value.data.latest_version;
    }
    if (onbRes && onbRes.status === 'fulfilled' && onbRes.value?.data) {
      const ob = onbRes.value.data;
      const tid = ob.tenant_id || 'default';
      const checklist: Array<{ key?: string; completed?: boolean }> = Array.isArray(ob.checklist) ? ob.checklist : [];
      const doneCount = checklist.filter((c) => c.completed).length;
      setupProgressPct = checklist.length > 0 ? Math.round((doneCount / checklist.length) * 100) : 0;
      const profileFilled = Boolean(ob.profile?.business_description && String(ob.profile.business_description).trim().length > 0);
      const unedited = !profileFilled && setupProgressPct < 60;
      setupNeedsWizard = unedited;

      // Auto-launch Setup Wizard once for freshly created, unedited sites
      if (unedited && typeof window !== 'undefined') {
        const seenKey = `hydro_wizard_auto_seen_${tid}`;
        try {
          if (!window.localStorage.getItem(seenKey)) {
            window.localStorage.setItem(seenKey, '1');
            router.navigate('/subscription?tab=wizard&welcome=1');
          }
        } catch {}
      }
    }
  });

  // A new project has nothing published yet: show the first steps instead of empty charts alone.
  const isEmpty = $derived(!!data && !data.content?.pages_published && !data.content?.news_published);

  const liveMetrics = $derived.by(() => {
    if (!data) return undefined;
    return {
      pagesPublished: data.content?.pages_published ?? 0,
      newsPublished: data.content?.news_published ?? 0,
      totalMembers: data.members?.total_members ?? 0,
      activeMembers: data.members?.active_members ?? 0,
      verifiedMembers: data.members?.verified_members ?? 0,
      totalRequests: Number(data.runtime?.requests ?? 0),
      avgLatencyMs: Number(data.runtime?.avg_latency_ms ?? 0),
      uptimeSeconds: Number(data.runtime?.uptime_seconds ?? 0),
      uniqueVisitorsToday: Number(data.analytics?.unique_visitors_today ?? 0),
    };
  });
</script>

<div class="flex flex-1 flex-col">
  <div class="@container/main flex flex-1 flex-col gap-2">
    <div class="flex flex-col gap-4 md:gap-6">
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
      {#if setupNeedsWizard}
        <div class="rounded-xl border border-foreground/15 bg-card p-5 flex flex-col sm:flex-row sm:items-center justify-between gap-4 shadow-xs">
          <div class="space-y-1">
            <div class="flex items-center gap-2">
              <span class="inline-flex h-5 items-center rounded-full bg-foreground px-2 text-[10.5px] font-semibold text-background tabular-nums">
                %{setupProgressPct}
              </span>
              <h2 class="text-sm font-semibold text-foreground">
                {isTr ? 'Mağazanız henüz düzenlenmedi — Kurulum Sihirbazı hazır' : 'Your store is not customized yet — Setup Wizard is ready'}
              </h2>
            </div>
            <p class="text-xs text-muted-foreground">
              {isTr
                ? '4 adımda marka bilgilerinizi, tasarımınızı, ilk ürününüzü ve ödeme yöntemlerinizi tamamlayıp hemen satışa başlayın.'
                : 'Complete your brand identity, storefront theme, first product, and payment methods in 4 quick steps.'}
            </p>
          </div>
          <button
            type="button"
            onclick={() => router.navigate('/subscription?tab=wizard')}
            class="inline-flex h-9 shrink-0 items-center justify-center rounded-lg bg-foreground px-4 text-xs font-semibold text-background hover:opacity-90 cursor-pointer"
          >
            {isTr ? 'Kurulum Sihirbazını Aç →' : 'Open Setup Wizard →'}
          </button>
        </div>
      {/if}
      {#if isStore}
        <CommerceDashboard members={data?.members?.total_members ?? 0} visitors={Number(data?.analytics?.unique_visitors_today ?? 0)} />
      {:else}
        {#if isEmpty}
          <GettingStarted collectionId={schema.modules.pages ? undefined : schema.collections[0]?.id} />
        {/if}
        <SectionCards metrics={liveMetrics} />
        <ChartAreaInteractive analytics={data?.analytics} runtime={data?.runtime} />
        <DataTable />
      {/if}
    </div>
  </div>
</div>
