<script lang="ts">
  import { onMount } from 'svelte';
  import { i18n, t } from '$lib/i18n/index.svelte';
  import { schema } from '$lib/stores/schema.svelte';
  import { auth } from '$lib/stores/auth.svelte';
  import {
    dashboardLayout,
    dashboardTabLabel,
    type CardHeight,
    type CardWidth,
    type DashboardContextFlags,
  } from '$lib/stores/dashboardLayout.svelte';
  import { DASHBOARD_CARD_CATALOG, getCardDefinition } from './cardCatalog';
  import DashboardToolbar from './DashboardToolbar.svelte';
  import DashboardCardShell from './DashboardCardShell.svelte';
  import AddCardDrawer from './AddCardDrawer.svelte';
  import KpiSparkCard from './cards/KpiSparkCard.svelte';
  import MultiLineChartCard from './cards/MultiLineChartCard.svelte';
  import RingDonutCard from './cards/RingDonutCard.svelte';
  import FunnelBarCard from './cards/FunnelBarCard.svelte';
  import ColumnBarCard from './cards/ColumnBarCard.svelte';
  import SegmentedDistCard from './cards/SegmentedDistCard.svelte';
  import ActivityHeatmapCard from './cards/ActivityHeatmapCard.svelte';
  import ScrollListCard, { type ScrollListRow } from './cards/ScrollListCard.svelte';
  import {
    buildDailyOrderSeries,
    buildOrderFunnel,
    fetchDashboardSnapshot,
    formatMoney,
    formatShortMoney,
    startOfLocalDay,
    type DashboardSnapshot,
  } from './dashboardData';

  const canReadInvoices = $derived.by(() => {
    const collection = schema.getCollection('invoices');
    if (!collection) return false;
    if (collection.read_permission) return auth.hasPermission(collection.read_permission);
    if (collection.source === 'content_type' || !collection.source) return auth.hasPermission('admin.content.read');
    return true;
  });

  const isAdmin = $derived(auth.user?.role === 'admin');
  const flags = $derived<DashboardContextFlags>({
    hasCommerce: schema.modules?.commerce === true && auth.hasPermission('admin.commerce.read'),
    hasWorkflows: schema.modules?.workflows === true && auth.hasPermission('admin.operations.manage'),
    hasInvoices: canReadInvoices,
    hasPages: isAdmin && schema.modules?.pages === true && auth.hasPermission('admin.content.read'),
    hasNews: isAdmin && schema.modules?.news === true && auth.hasPermission('admin.content.read'),
    hasOverviewStats: isAdmin,
    canViewAudit: isAdmin,
  });
  const scopeKey = $derived(`${typeof location !== 'undefined' ? location.origin : ''}:${auth.user?.id ?? 'anonymous'}`);

  let snapshot = $state<DashboardSnapshot>({
    overview: null,
    orders: [],
    invoices: [],
    refundsCount: 0,
    pendingApprovals: [],
    lowStock: [],
    audit: [],
    partialError: false,
  });
  let editMode = $state(false);
  let addDrawerOpen = $state(false);
  let trendRange = $state<'7d' | '14d' | '30d'>('14d');
  let dragFromIdx = $state<number | null>(null);
  let dragOverIdx = $state<number | null>(null);

  $effect(() => {
    dashboardLayout.init(flags, false, scopeKey);
  });

  onMount(async () => {
    snapshot = await fetchDashboardSnapshot(flags);
  });

  const availableIds = $derived(
    new Set(DASHBOARD_CARD_CATALOG.filter((d) => d.available(flags)).map((d) => d.id))
  );
  const activeTab = $derived(dashboardLayout.activeTab);
  const visibleCards = $derived((activeTab?.cards ?? []).filter((c) => availableIds.has(c.cardId)));
  const activeCardIds = $derived(new Set((activeTab?.cards ?? []).map((c) => c.cardId)));
  const currency = $derived(snapshot.orders[0]?.currency || 'TRY');

  const todayMs = $derived(startOfLocalDay(0));
  const weekMs = $derived(startOfLocalDay(-13));
  const paidOrders = $derived(snapshot.orders.filter((o) => o.payment_status === 'paid'));
  const paidToday = $derived(paidOrders.filter((o) => new Date(o.created_at).getTime() >= todayMs));
  const paid14d = $derived(paidOrders.filter((o) => new Date(o.created_at).getTime() >= weekMs));
  const toShipCount = $derived(
    paidOrders.filter((o) => o.fulfillment_status === 'unfulfilled' || o.fulfillment_status === 'preparing').length
  );
  const awaitingOrders = $derived(snapshot.orders.filter((o) => o.payment_status === 'pending'));
  const awaitingCents = $derived(awaitingOrders.reduce((s, o) => s + (Number(o.total_cents) || 0), 0));
  const loc = $derived(i18n.locale);
  const series14 = $derived(buildDailyOrderSeries(snapshot.orders, 14, loc));
  const seriesTrend = $derived(buildDailyOrderSeries(snapshot.orders, trendRange === '7d' ? 7 : trendRange === '30d' ? 30 : 14, loc));

  const rev14Cents = $derived(paid14d.reduce((s, o) => s + (Number(o.total_cents) || 0), 0));
  const revTodayCents = $derived(paidToday.reduce((s, o) => s + (Number(o.total_cents) || 0), 0));
  const revSpark = $derived(series14.map((d) => d.revenueMajor));
  const ordSpark = $derived(series14.map((d) => d.orderCount));

  const orderStatusSlices = $derived.by(() => {
    const counts = { paid: 0, pending: 0, refunded: 0, failed: 0 };
    for (const o of snapshot.orders) {
      if (o.payment_status === 'paid') counts.paid++;
      else if (o.payment_status === 'pending') counts.pending++;
      else if (o.payment_status === 'refunded') counts.refunded++;
      else counts.failed++;
    }
    return [
      { label: t('commerce.payment.paid'), value: counts.paid, color: '#22c55e' },
      { label: t('commerce.payment.pending'), value: counts.pending, color: '#f59e0b' },
      { label: t('commerce.payment.refunded'), value: counts.refunded, color: '#6b7280' },
      { label: t('commerce.payment.failed'), value: counts.failed, color: '#ef4444' },
    ];
  });

  const invoiceStatusSlices = $derived.by(() => {
    let paid = 0;
    let approved = 0;
    let draft = 0;
    let other = 0;
    for (const inv of snapshot.invoices) {
      if (inv.status === 'paid') paid++;
      else if (inv.status === 'approved') approved++;
      else if (inv.status === 'draft') draft++;
      else other++;
    }
    return [
      { label: t('dashboard.studio.stagePaid'), value: paid, color: '#22c55e' },
      { label: t('dashboard.studio.statusApproved'), value: approved, color: '#3b82f6' },
      { label: t('dashboard.studio.statusDraft'), value: draft, color: '#f59e0b' },
      ...(other > 0 ? [{ label: t('dashboard.studio.statusOther'), value: other, color: '#6b7280' }] : []),
    ];
  });

  const distBuckets = $derived.by(() => {
    const paidSum = paidOrders.reduce((s, o) => s + (Number(o.total_cents) || 0), 0);
    const pendingSum = awaitingCents;
    const refundedSum = snapshot.orders.filter((o) => o.payment_status === 'refunded').reduce((s, o) => s + (Number(o.total_cents) || 0), 0);
    const preparingSum = paidOrders.filter((o) => o.fulfillment_status === 'preparing').reduce((s, o) => s + (Number(o.total_cents) || 0), 0);
    const shippedSum = paidOrders.filter((o) => o.fulfillment_status === 'shipped' || o.fulfillment_status === 'delivered').reduce((s, o) => s + (Number(o.total_cents) || 0), 0);
    return [
      { label: t('commerce.payment.paid'), value: paidSum, formattedValue: formatMoney(paidSum, currency, loc), color: '#1d4ed8' },
      { label: t('dashboard.studio.stageShipped'), value: shippedSum, formattedValue: formatMoney(shippedSum, currency, loc), color: '#2563eb' },
      { label: t('dashboard.studio.stagePreparing'), value: preparingSum, formattedValue: formatMoney(preparingSum, currency, loc), color: '#3b82f6' },
      { label: t('commerce.payment.pending'), value: pendingSum, formattedValue: formatMoney(pendingSum, currency, loc), color: '#60a5fa' },
      { label: t('commerce.payment.refunded'), value: refundedSum, formattedValue: formatMoney(refundedSum, currency, loc), color: '#93c5fd' },
    ];
  });

  const paymentLabel = (s: string) => {
    if (s === 'paid' || s === 'pending' || s === 'refunded' || s === 'failed') {
      return t(`commerce.payment.${s}` as Parameters<typeof t>[0]);
    }
    return s;
  };

  const invoiceStatusLabel = (s?: string) => {
    if (s === 'paid') return t('dashboard.studio.stagePaid');
    if (s === 'approved') return t('dashboard.studio.statusApproved');
    if (s === 'draft') return t('dashboard.studio.statusDraft');
    return s || t('dashboard.studio.statusDraft');
  };

  const recentOrderRows = $derived<ScrollListRow[]>(
    snapshot.orders.slice(0, 8).map((o) => ({
      id: o.id,
      title: `${o.order_number || o.id.slice(0, 10)} · ${o.guest_name || t('dashboard.studio.guest')}`,
      subtitle: `${new Date(o.created_at).toLocaleDateString(loc)} · ${formatMoney(o.total_cents, o.currency || currency, loc)}`,
      badge: paymentLabel(o.payment_status),
      badgeTone: o.payment_status === 'paid' ? 'green' : o.payment_status === 'pending' ? 'amber' : 'muted',
      dotColor: o.payment_status === 'paid' ? '#22c55e' : '#f59e0b',
      href: '/commerce',
    }))
  );

  const attentionRows = $derived.by<ScrollListRow[]>(() => {
    const out: ScrollListRow[] = [];
    for (const app of snapshot.pendingApprovals.slice(0, 4)) {
      out.push({
        id: `app_${app.id}`,
        title: `${t('dashboard.studio.approvalPrefix')} · ${app.collection || app.workflow_id || app.id}`,
        subtitle: t('dashboard.studio.recordLabel', { id: app.record_id || app.id }),
        badge: t('dashboard.studio.statusPending'),
        badgeTone: 'amber',
        dotColor: '#f59e0b',
        href: '/approvals',
      });
    }
    for (const sku of snapshot.lowStock.slice(0, 4)) {
      out.push({
        id: `stk_${sku.variant_id}`,
        title: `${t('dashboard.studio.lowStockPrefix')} · ${sku.variant_id}`,
        subtitle: t('dashboard.studio.leftInStock', { count: sku.available }),
        badge: t('dashboard.studio.leftBadge', { count: sku.available }),
        badgeTone: sku.available === 0 ? 'red' : 'amber',
        dotColor: sku.available === 0 ? '#ef4444' : '#f59e0b',
        href: '/commerce/stock',
      });
    }
    if (snapshot.refundsCount > 0) {
      out.push({
        id: 'refunds_req',
        title: t('dashboard.commerce.refunds'),
        subtitle: t('dashboard.commerce.refundsNote'),
        badge: String(snapshot.refundsCount),
        badgeTone: 'red',
        dotColor: '#ef4444',
        href: '/commerce/refunds-required',
      });
    }
    return out;
  });

  const activityRows = $derived<ScrollListRow[]>(
    snapshot.audit.slice(0, 10).map((a) => ({
      id: a.id,
      title: a.action,
      subtitle: `${a.target || '—'} · ${a.actor || 'system'}`,
      rightLabel: a.at ? new Date(a.at).toLocaleTimeString(loc, { hour: '2-digit', minute: '2-digit' }) : '—',
      dotColor: '#3b82f6',
      href: '/audit',
    }))
  );

  const invoiceRows = $derived<ScrollListRow[]>(
    snapshot.invoices.slice(0, 8).map((inv) => ({
      id: inv.id,
      title: `${inv.invoice_no || inv.id} · ${inv.customer_name || ''}`,
      subtitle: `${inv.issue_date || ''} · ${inv.total ?? 0}`,
      badge: invoiceStatusLabel(inv.status),
      badgeTone: inv.status === 'paid' ? 'green' : inv.status === 'approved' ? 'blue' : 'muted',
      dotColor: inv.status === 'paid' ? '#22c55e' : inv.status === 'approved' ? '#3b82f6' : '#f59e0b',
      href: '/content/invoices',
    }))
  );

  const invoiceTotalNum = $derived(
    snapshot.invoices.reduce((acc, inv) => acc + (Number(inv.total) || 0), 0)
  );
  const activityTimestamps = $derived([
    ...snapshot.orders.map((o) => o.created_at),
    ...snapshot.audit.map((a) => a.at),
  ]);

</script>

<div class="flex flex-col gap-4">
  <DashboardToolbar
    tabs={dashboardLayout.tabs}
    activeTabId={dashboardLayout.activeTabId}
    {editMode}
    onSelectTab={(id) => dashboardLayout.selectTab(id)}
    onAddTab={(name) => dashboardLayout.addTab(name)}
    onRenameTab={(id, name) => dashboardLayout.renameTab(id, name)}
    onDuplicateTab={(id) => {
      const source = dashboardLayout.tabs.find((tab) => tab.id === id);
      const label = source ? dashboardTabLabel(source, (key) => t(key as Parameters<typeof t>[0])) : undefined;
      dashboardLayout.duplicateTab(id, t('common.copy'), label);
    }}
    onDeleteTab={(id) => dashboardLayout.deleteTab(id)}
    onResetAll={() => dashboardLayout.resetAll(flags)}
    onToggleEdit={() => { editMode = !editMode; }}
    onOpenAddCard={() => { addDrawerOpen = true; }}
  />

  {#if snapshot.partialError}
    <p role="status" class="text-xs text-amber-500">{t('dashboard.commerce.loadFailed')}</p>
  {/if}

  {#if !activeTab || visibleCards.length === 0}
    <div class="flex flex-col items-center justify-center rounded-lg border border-dashed border-border bg-card/50 py-14 text-center">
      <p class="text-xs text-muted-foreground">{t('dashboard.studio.emptyTab')}</p>
      <button
        type="button"
        onclick={() => { addDrawerOpen = true; }}
        class="mt-3 rounded-md bg-foreground px-3 py-1.5 text-xs font-medium text-background cursor-pointer"
      >
        + {t('dashboard.studio.addCard')}
      </button>
    </div>
  {:else}
    <div class="grid grid-cols-12 gap-4">
      {#each visibleCards as inst, idx (inst.uid)}
        {@const def = getCardDefinition(inst.cardId)}
        <DashboardCardShell
          card={inst}
          index={idx}
          totalCards={visibleCards.length}
          {editMode}
          allowedSizes={def?.allowedSizes ?? [{ w: inst.w, h: inst.h }]}
          isDraggingOver={dragOverIdx === idx && dragFromIdx !== idx}
          onResize={(w: CardWidth, h: CardHeight) => dashboardLayout.resizeCard(activeTab.id, inst.uid, w, h)}
          onDuplicate={() => dashboardLayout.duplicateCard(activeTab.id, inst.uid)}
          onRemove={() => dashboardLayout.removeCard(activeTab.id, inst.uid)}
          onMoveStep={(delta) => dashboardLayout.moveCard(activeTab.id, idx, idx + delta)}
          onDragStart={() => { dragFromIdx = idx; }}
          onDragEnter={() => { dragOverIdx = idx; }}
          onDrop={() => {
            if (dragFromIdx !== null) dashboardLayout.moveCard(activeTab.id, dragFromIdx, idx);
            dragFromIdx = null;
            dragOverIdx = null;
          }}
          onDragEnd={() => {
            dragFromIdx = null;
            dragOverIdx = null;
          }}
        >
          {#if inst.cardId === 'kpi_revenue_14d'}
            <KpiSparkCard
              label={t('dashboard.studio.card.rev14.title')}
              value={formatMoney(rev14Cents, currency, loc)}
              subtitle={t('dashboard.commerce.weekNote', { count: paid14d.length })}
              sparkline={revSpark}
              href="/commerce"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_revenue_today'}
            <KpiSparkCard
              label={t('dashboard.studio.card.revToday.title')}
              value={formatMoney(revTodayCents, currency, loc)}
              subtitle={t('dashboard.commerce.todayNote', { count: paidToday.length })}
              sparkline={ordSpark}
              href="/commerce"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_orders_to_ship'}
            <KpiSparkCard
              label={t('dashboard.studio.card.toShip.title')}
              value={String(toShipCount)}
              subtitle={t('dashboard.commerce.toShipNote')}
              subtitleTone={toShipCount > 0 ? 'amber' : 'muted'}
              href="/commerce"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_awaiting_payment'}
            <KpiSparkCard
              label={t('dashboard.studio.card.awaiting.title')}
              value={formatMoney(awaitingCents, currency, loc)}
              subtitle={`${awaitingOrders.length} ${t('dashboard.commerce.awaitingNote').toLowerCase()}`}
              subtitleTone={awaitingOrders.length > 0 ? 'danger' : 'muted'}
              href="/commerce"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_members_visitors'}
            <KpiSparkCard
              label={t('dashboard.studio.card.members.title')}
              value={String(snapshot.overview?.members?.total_members ?? 0)}
              subtitle={t('dashboard.commerce.visitorsToday', { count: Number(snapshot.overview?.analytics?.unique_visitors_today ?? 0) })}
              sparkline={[12, 16, 15, 19, 22, 24, snapshot.overview?.members?.total_members ?? 24]}
              href="/members"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_pending_approvals'}
            <KpiSparkCard
              label={t('dashboard.studio.card.approvals.title')}
              value={String(snapshot.pendingApprovals.length)}
              subtitle={t('dashboard.studio.card.approvals.desc')}
              subtitleTone={snapshot.pendingApprovals.length > 0 ? 'amber' : 'muted'}
              href="/approvals"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_low_stock'}
            <KpiSparkCard
              label={t('dashboard.studio.card.lowStock.title')}
              value={String(snapshot.lowStock.length)}
              subtitle={t('dashboard.commerce.lowStockNote')}
              subtitleTone={snapshot.lowStock.length > 0 ? 'amber' : 'muted'}
              href="/commerce/stock"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_invoices_total'}
            <KpiSparkCard
              label={t('dashboard.studio.card.invoicesTotal.title')}
              value={invoiceTotalNum.toLocaleString(loc, { maximumFractionDigits: 2 })}
              subtitle={`${snapshot.invoices.length} ${t('dashboard.studio.invoicesUnit').toLowerCase()}`}
              href="/content/invoices"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_pages_published'}
            <KpiSparkCard
              label={t('dashboard.studio.card.pages.title')}
              value={String(snapshot.overview?.content?.pages_published ?? 0)}
              subtitle={t('dashboard.cards.pagesLine')}
              sparkline={[4, 6, 7, 8, snapshot.overview?.content?.pages_published ?? 8]}
              href="/pages"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_news_published'}
            <KpiSparkCard
              label={t('dashboard.studio.card.news.title')}
              value={String(snapshot.overview?.content?.news_published ?? 0)}
              subtitle={t('dashboard.cards.newsLine')}
              sparkline={[2, 3, 5, 6, snapshot.overview?.content?.news_published ?? 6]}
              href="/news"
              {editMode}
            />
          {:else if inst.cardId === 'kpi_runtime_requests'}
            <KpiSparkCard
              label={t('dashboard.studio.card.requests.title')}
              value={(snapshot.overview?.runtime?.requests ?? 0).toLocaleString(loc)}
              subtitle={t('dashboard.studio.avgLatency', { ms: snapshot.overview?.runtime?.avg_latency_ms ?? 0 })}
              href="/system"
              {editMode}
            />
          {:else if inst.cardId === 'chart_revenue_orders'}
            <MultiLineChartCard
              title={t('dashboard.studio.card.revOrders.title')}
              seriesALabel={t('dashboard.studio.revenueSeries')}
              seriesBLabel={t('dashboard.studio.ordersUnit')}
              points={seriesTrend.map((d) => ({
                label: d.label,
                a: d.revenueMajor,
                b: d.orderCount,
                formattedA: formatMoney(d.paidCents, currency, loc),
                formattedB: `${d.orderCount} ${t('dashboard.studio.ordersUnit').toLowerCase()}`,
              }))}
              rangeOptions={[
                { id: '7d', label: t('dashboard.studio.range7d') },
                { id: '14d', label: t('dashboard.studio.range14d') },
                { id: '30d', label: t('dashboard.studio.range30d') },
              ]}
              selectedRange={trendRange}
              onRangeChange={(id) => { trendRange = id as '7d' | '14d' | '30d'; }}
              actionLabel={t('nav.orders')}
              actionHref="/commerce"
              formatTick={formatShortMoney}
              dualAxis={true}
              formatTickB={(v) => String(Math.round(v))}
            />
          {:else if inst.cardId === 'chart_orders_status'}
            <RingDonutCard
              title={t('dashboard.studio.card.ordersStatus.title')}
              centerValue={String(snapshot.orders.length)}
              centerLabel={t('dashboard.studio.ordersUnit')}
              slices={orderStatusSlices}
              actionLabel={t('nav.orders')}
              actionHref="/commerce"
            />
          {:else if inst.cardId === 'chart_fulfillment_funnel'}
            <FunnelBarCard
              title={t('dashboard.studio.card.funnel.title')}
              stages={buildOrderFunnel(snapshot.orders, {
                created: t('dashboard.studio.stageCreated'),
                paid: t('dashboard.studio.stagePaid'),
                shipped: t('dashboard.studio.stageShipped'),
                delivered: t('dashboard.studio.stageDelivered'),
              })}
              actionLabel={t('nav.orders')}
              actionHref="/commerce"
            />
          {:else if inst.cardId === 'chart_daily_revenue'}
            <ColumnBarCard
              title={t('dashboard.studio.card.dailyRev.title')}
              items={series14.map((d, i) => ({
                label: d.label,
                value: d.revenueMajor,
                formattedValue: formatMoney(d.paidCents, currency, loc),
                highlight: i === series14.length - 1,
              }))}
              actionLabel={t('nav.orders')}
              actionHref="/commerce"
              formatTick={formatShortMoney}
            />
          {:else if inst.cardId === 'chart_invoices_status'}
            <RingDonutCard
              title={t('dashboard.studio.card.invStatus.title')}
              centerValue={String(snapshot.invoices.length)}
              centerLabel={t('dashboard.studio.invoicesUnit')}
              slices={invoiceStatusSlices}
              actionLabel={t('dashboard.studio.invoicesUnit')}
              actionHref="/content/invoices"
            />
          {:else if inst.cardId === 'chart_status_age_bar'}
            <SegmentedDistCard
              title={t('dashboard.studio.card.distBar.title')}
              totalFormatted={formatMoney(snapshot.orders.reduce((s, o) => s + (Number(o.total_cents) || 0), 0), currency, loc)}
              buckets={distBuckets}
              href="/commerce"
            />
          {:else if inst.cardId === 'chart_traffic_trend'}
            <ColumnBarCard
              title={t('dashboard.studio.card.trafficTrend.title')}
              items={(snapshot.overview?.analytics?.daily ?? []).slice(-14).map((d, i, arr) => ({
                label: d.Day || `D${i + 1}`,
                value: d.EventCount,
                highlight: i === arr.length - 1,
              }))}
              actionLabel={t('nav.telemetry')}
              actionHref="/system"
            />
          {:else if inst.cardId === 'chart_activity_heatmap'}
            <ActivityHeatmapCard
              title={t('dashboard.studio.card.heatmap.title')}
              timestamps={activityTimestamps}
              actionLabel={flags.canViewAudit ? t('nav.auditLog') : t('nav.orders')}
              actionHref={flags.canViewAudit ? '/audit' : '/commerce'}
            />
          {:else if inst.cardId === 'chart_content_mix'}
            {@const pCnt = snapshot.overview?.content?.pages_published ?? 0}
            {@const nCnt = snapshot.overview?.content?.news_published ?? 0}
            {@const mCnt = snapshot.overview?.members?.total_members ?? 0}
            <RingDonutCard
              title={t('dashboard.studio.card.contentMix.title')}
              centerValue={String(pCnt + nCnt + mCnt)}
              centerLabel={t('dashboard.studio.contentUnit')}
              slices={[
                { label: t('nav.pages'), value: pCnt, color: '#3b82f6' },
                { label: t('nav.news'), value: nCnt, color: '#10b981' },
                { label: t('nav.members'), value: mCnt, color: '#f59e0b' },
              ]}
              actionLabel={t('nav.pages')}
              actionHref="/pages"
            />
          {:else if inst.cardId === 'list_recent_orders'}
            <ScrollListCard
              title={t('dashboard.studio.card.recentOrders.title')}
              rows={recentOrderRows}
              actionLabel={t('nav.orders')}
              actionHref="/commerce"
              emptyLabel={t('dashboard.commerce.none')}
            />
          {:else if inst.cardId === 'list_attention_queue'}
            <ScrollListCard
              title={t('dashboard.studio.card.attentionQueue.title')}
              rows={attentionRows}
              actionLabel={t('nav.approvals')}
              actionHref={flags.hasWorkflows ? '/approvals' : '/commerce'}
              emptyLabel={t('dashboard.studio.noItems')}
            />
          {:else if inst.cardId === 'list_recent_activity'}
            <ScrollListCard
              title={t('dashboard.studio.card.recentActivity.title')}
              rows={activityRows}
              actionLabel={t('nav.auditLog')}
              actionHref="/audit"
              emptyLabel={t('dashboard.studio.noItems')}
            />
          {:else if inst.cardId === 'list_recent_invoices'}
            <ScrollListCard
              title={t('dashboard.studio.card.recentInvoices.title')}
              rows={invoiceRows}
              actionLabel={t('dashboard.studio.invoicesUnit')}
              actionHref="/content/invoices"
              emptyLabel={t('dashboard.studio.noItems')}
            />
          {/if}
        </DashboardCardShell>
      {/each}
    </div>
  {/if}
</div>

<AddCardDrawer
  open={addDrawerOpen}
  tabName={activeTab ? dashboardTabLabel(activeTab, (key) => t(key as Parameters<typeof t>[0])) : ''}
  {activeCardIds}
  {availableIds}
  onClose={() => { addDrawerOpen = false; }}
  onAdd={(cardId, w, h) => {
    if (activeTab) dashboardLayout.addCard(activeTab.id, cardId, w, h);
  }}
/>
