import type { CardHeight, CardWidth, DashboardContextFlags } from '$lib/stores/dashboardLayout.svelte';

export type CardCategory = 'metrics' | 'charts' | 'lists';
export type CardPreviewKind = 'spark' | 'line' | 'donut' | 'funnel' | 'bar' | 'segmented' | 'list' | 'heatmap';

export interface CardSizeOption {
  w: CardWidth;
  h: CardHeight;
}

export interface DashboardCardDefinition {
  id: string;
  category: CardCategory;
  titleKey: string;
  descriptionKey: string;
  defaultW: CardWidth;
  defaultH: CardHeight;
  allowedSizes: CardSizeOption[];
  previewKind: CardPreviewKind;
  available: (ctx: DashboardContextFlags) => boolean;
}

const METRIC_SIZES: CardSizeOption[] = [
  { w: 3, h: 2 },
  { w: 4, h: 2 },
  { w: 6, h: 2 },
];

const CHART_SIZES: CardSizeOption[] = [
  { w: 4, h: 4 },
  { w: 6, h: 4 },
  { w: 8, h: 4 },
  { w: 12, h: 4 },
];

const BAR_SEGMENTED_SIZES: CardSizeOption[] = [
  { w: 6, h: 2 },
  { w: 12, h: 2 },
];

const LIST_SIZES: CardSizeOption[] = [
  { w: 4, h: 6 },
  { w: 6, h: 6 },
  { w: 12, h: 6 },
];

export const DASHBOARD_CARD_CATALOG: DashboardCardDefinition[] = [
  // Metrics
  {
    id: 'kpi_revenue_14d',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.rev14.title',
    descriptionKey: 'dashboard.studio.card.rev14.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'kpi_revenue_today',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.revToday.title',
    descriptionKey: 'dashboard.studio.card.revToday.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'kpi_orders_to_ship',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.toShip.title',
    descriptionKey: 'dashboard.studio.card.toShip.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'kpi_awaiting_payment',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.awaiting.title',
    descriptionKey: 'dashboard.studio.card.awaiting.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'kpi_members_visitors',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.members.title',
    descriptionKey: 'dashboard.studio.card.members.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasOverviewStats,
  },
  {
    id: 'kpi_pending_approvals',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.approvals.title',
    descriptionKey: 'dashboard.studio.card.approvals.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasWorkflows,
  },
  {
    id: 'kpi_low_stock',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.lowStock.title',
    descriptionKey: 'dashboard.studio.card.lowStock.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'kpi_invoices_total',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.invoicesTotal.title',
    descriptionKey: 'dashboard.studio.card.invoicesTotal.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasInvoices,
  },
  {
    id: 'kpi_pages_published',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.pages.title',
    descriptionKey: 'dashboard.studio.card.pages.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasPages && c.hasOverviewStats,
  },
  {
    id: 'kpi_news_published',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.news.title',
    descriptionKey: 'dashboard.studio.card.news.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasNews && c.hasOverviewStats,
  },
  {
    id: 'kpi_runtime_requests',
    category: 'metrics',
    titleKey: 'dashboard.studio.card.requests.title',
    descriptionKey: 'dashboard.studio.card.requests.desc',
    defaultW: 3,
    defaultH: 2,
    allowedSizes: METRIC_SIZES,
    previewKind: 'spark',
    available: (c) => c.hasOverviewStats,
  },

  // Charts
  {
    id: 'chart_revenue_orders',
    category: 'charts',
    titleKey: 'dashboard.studio.card.revOrders.title',
    descriptionKey: 'dashboard.studio.card.revOrders.desc',
    defaultW: 8,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'line',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'chart_orders_status',
    category: 'charts',
    titleKey: 'dashboard.studio.card.ordersStatus.title',
    descriptionKey: 'dashboard.studio.card.ordersStatus.desc',
    defaultW: 4,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'donut',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'chart_fulfillment_funnel',
    category: 'charts',
    titleKey: 'dashboard.studio.card.funnel.title',
    descriptionKey: 'dashboard.studio.card.funnel.desc',
    defaultW: 6,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'funnel',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'chart_daily_revenue',
    category: 'charts',
    titleKey: 'dashboard.studio.card.dailyRev.title',
    descriptionKey: 'dashboard.studio.card.dailyRev.desc',
    defaultW: 6,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'bar',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'chart_invoices_status',
    category: 'charts',
    titleKey: 'dashboard.studio.card.invStatus.title',
    descriptionKey: 'dashboard.studio.card.invStatus.desc',
    defaultW: 6,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'donut',
    available: (c) => c.hasInvoices,
  },
  {
    id: 'chart_status_age_bar',
    category: 'charts',
    titleKey: 'dashboard.studio.card.distBar.title',
    descriptionKey: 'dashboard.studio.card.distBar.desc',
    defaultW: 12,
    defaultH: 2,
    allowedSizes: BAR_SEGMENTED_SIZES,
    previewKind: 'segmented',
    available: (c) => c.hasCommerce || c.hasInvoices,
  },
  {
    id: 'chart_traffic_trend',
    category: 'charts',
    titleKey: 'dashboard.studio.card.trafficTrend.title',
    descriptionKey: 'dashboard.studio.card.trafficTrend.desc',
    defaultW: 8,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'line',
    available: (c) => c.hasOverviewStats,
  },
  {
    id: 'chart_activity_heatmap',
    category: 'charts',
    titleKey: 'dashboard.studio.card.heatmap.title',
    descriptionKey: 'dashboard.studio.card.heatmap.desc',
    defaultW: 6,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'heatmap',
    available: (c) => c.hasCommerce || c.canViewAudit,
  },
  {
    id: 'chart_content_mix',
    category: 'charts',
    titleKey: 'dashboard.studio.card.contentMix.title',
    descriptionKey: 'dashboard.studio.card.contentMix.desc',
    defaultW: 4,
    defaultH: 4,
    allowedSizes: CHART_SIZES,
    previewKind: 'donut',
    available: (c) => c.hasOverviewStats && (c.hasPages || c.hasNews),
  },

  // Lists
  {
    id: 'list_recent_orders',
    category: 'lists',
    titleKey: 'dashboard.studio.card.recentOrders.title',
    descriptionKey: 'dashboard.studio.card.recentOrders.desc',
    defaultW: 4,
    defaultH: 6,
    allowedSizes: LIST_SIZES,
    previewKind: 'list',
    available: (c) => c.hasCommerce,
  },
  {
    id: 'list_attention_queue',
    category: 'lists',
    titleKey: 'dashboard.studio.card.attentionQueue.title',
    descriptionKey: 'dashboard.studio.card.attentionQueue.desc',
    defaultW: 4,
    defaultH: 6,
    allowedSizes: LIST_SIZES,
    previewKind: 'list',
    available: () => true,
  },
  {
    id: 'list_recent_activity',
    category: 'lists',
    titleKey: 'dashboard.studio.card.recentActivity.title',
    descriptionKey: 'dashboard.studio.card.recentActivity.desc',
    defaultW: 4,
    defaultH: 6,
    allowedSizes: LIST_SIZES,
    previewKind: 'list',
    available: (c) => c.canViewAudit,
  },
  {
    id: 'list_recent_invoices',
    category: 'lists',
    titleKey: 'dashboard.studio.card.recentInvoices.title',
    descriptionKey: 'dashboard.studio.card.recentInvoices.desc',
    defaultW: 4,
    defaultH: 6,
    allowedSizes: LIST_SIZES,
    previewKind: 'list',
    available: (c) => c.hasInvoices,
  },
];

export function getCardDefinition(id: string): DashboardCardDefinition | undefined {
  return DASHBOARD_CARD_CATALOG.find((c) => c.id === id);
}
