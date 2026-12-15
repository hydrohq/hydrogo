import { api } from '$lib/api/client';
import type { DashboardContextFlags } from '$lib/stores/dashboardLayout.svelte';

export interface DashboardOrder {
  id: string;
  order_number?: string;
  created_at: string;
  currency: string;
  total_cents: number;
  payment_status: string;
  fulfillment_status: string;
  guest_name?: string;
}

export interface DashboardInvoice {
  id: string;
  invoice_no?: string;
  customer_name?: string;
  status?: string;
  total?: string | number;
  issue_date?: string;
  created_at?: string;
}

export interface DashboardAuditItem {
  id: string;
  action: string;
  target?: string;
  actor?: string;
  /** The admin audit API returns the event timestamp as `at`. */
  at: string;
}

export interface DashboardSnapshot {
  overview: {
    content?: { pages_published: number; news_published: number };
    members?: { total_members: number; active_members: number; verified_members: number };
    runtime?: { uptime_seconds: number; requests: number; views: number; errors: number; avg_latency_ms: number };
    analytics?: {
      unique_visitors_today: number;
      daily?: Array<{ Day?: string; Metric: string; Dimension?: string; EventCount: number }>;
    };
  } | null;
  orders: DashboardOrder[];
  invoices: DashboardInvoice[];
  refundsCount: number;
  pendingApprovals: Array<{ id: string; workflow_id?: string; collection?: string; record_id?: string; created_at?: string }>;
  lowStock: Array<{ variant_id: string; available: number }>;
  audit: DashboardAuditItem[];
  partialError: boolean;
}

const DAY_MS = 86_400_000;

export function startOfLocalDay(offsetDays = 0): number {
  const d = new Date();
  d.setHours(0, 0, 0, 0);
  return d.getTime() + offsetDays * DAY_MS;
}

export function formatMoney(cents: number, currency = 'TRY', locale?: string): string {
  try {
    return new Intl.NumberFormat(locale || undefined, {
      style: 'currency',
      currency: currency || 'TRY',
      maximumFractionDigits: 0,
    }).format(cents / 100);
  } catch {
    return `${Math.round(cents / 100)} ${currency}`;
  }
}

export function formatShortMoney(val: number): string {
  if (val >= 1_000_000) return `${(val / 1_000_000).toFixed(1)}M`;
  if (val >= 1_000) return `${Math.round(val / 1_000)}K`;
  return String(Math.round(val));
}

export function formatDayShort(ms: number, locale?: string): string {
  return new Intl.DateTimeFormat(locale || undefined, { day: 'numeric', month: 'short' }).format(ms);
}

export function buildDailyOrderSeries(orders: DashboardOrder[], daysCount: number, locale?: string) {
  const today = startOfLocalDay(0);
  return Array.from({ length: daysCount }, (_, i) => {
    const from = today - (daysCount - 1 - i) * DAY_MS;
    const to = from + DAY_MS;
    const dayOrders = orders.filter((o) => {
      const ts = new Date(o.created_at).getTime();
      return ts >= from && ts < to;
    });
    const paidCents = dayOrders
      .filter((o) => o.payment_status === 'paid')
      .reduce((acc, o) => acc + (Number(o.total_cents) || 0), 0);
    return {
      from,
      label: formatDayShort(from, locale),
      revenueMajor: paidCents / 100,
      paidCents,
      orderCount: dayOrders.length,
    };
  });
}

export function buildOrderFunnel(
  orders: DashboardOrder[],
  labels: { created: string; paid: string; shipped: string; delivered: string } = {
    created: 'Created',
    paid: 'Paid',
    shipped: 'Shipped',
    delivered: 'Delivered',
  }
) {
  const total = orders.length;
  const paid = orders.filter((o) => o.payment_status === 'paid' || o.fulfillment_status === 'shipped' || o.fulfillment_status === 'delivered').length;
  const shipped = orders.filter((o) => o.fulfillment_status === 'shipped' || o.fulfillment_status === 'delivered').length;
  const delivered = orders.filter((o) => o.fulfillment_status === 'delivered').length;
  const pct = (cur: number, prev: number) => (prev > 0 ? Math.round((cur / prev) * 100) : 0);
  return [
    { label: labels.created, count: total },
    { label: labels.paid, count: paid, pctOfPrev: pct(paid, total) },
    { label: labels.shipped, count: shipped, pctOfPrev: pct(shipped, paid) },
    { label: labels.delivered, count: delivered, pctOfPrev: pct(delivered, shipped) },
  ];
}

export async function fetchDashboardSnapshot(flags: DashboardContextFlags): Promise<DashboardSnapshot> {
  let partialError = false;
  const safe = async <T>(p: Promise<T>, fallback: T): Promise<T> => {
    try {
      return await p;
    } catch (err) {
      // A 403 means the viewer lacks permission for this widget's data;
      // skip it quietly instead of showing a load failure for the dashboard.
      if ((err as { status?: number } | null)?.status !== 403) partialError = true;
      return fallback;
    }
  };

  const overviewPromise = safe(api.get<{ data?: DashboardSnapshot['overview'] }>('/api/v1/admin/dashboard'), { data: null });
  const auditPromise = flags.canViewAudit
    ? safe(api.get<{ data?: DashboardAuditItem[] }>('/api/v1/admin/audit', { params: { limit: 15 } }), { data: [] })
    : Promise.resolve({ data: [] as DashboardAuditItem[] });

  const ordersPromise = flags.hasCommerce
    ? safe(api.get<{ data?: DashboardOrder[] }>('/api/v1/admin/commerce/orders', { params: { limit: 100, offset: 0 } }), { data: [] })
    : Promise.resolve({ data: [] as DashboardOrder[] });

  const refundsPromise = flags.hasCommerce
    ? safe(api.get<{ data?: { count: number } }>('/api/v1/admin/commerce/refunds-required/count'), { data: { count: 0 } })
    : Promise.resolve({ data: { count: 0 } });

  const lowStockPromise = flags.hasCommerce
    ? safe(api.get<{ data?: Array<{ variant_id: string; available: number }> }>('/api/v1/admin/commerce/stock/low', { params: { threshold: 3 } }), { data: [] })
    : Promise.resolve({ data: [] });

  const approvalsPromise = flags.hasWorkflows
    ? safe(api.get<{ data?: { approvals?: DashboardSnapshot['pendingApprovals'] } | DashboardSnapshot['pendingApprovals'] }>('/api/v1/admin/approvals', { params: { status: 'pending', limit: 20 } }), { data: [] })
    : Promise.resolve({ data: [] });

  const invoicesPromise = flags.hasInvoices
    ? safe(api.get<{ data?: DashboardInvoice[] }>('/api/v1/admin/content/invoices', { params: { limit: 50 } }), { data: [] })
    : Promise.resolve({ data: [] });

  const [ovRes, ordRes, refRes, stkRes, audRes, appRes, invRes] = await Promise.all([
    overviewPromise,
    ordersPromise,
    refundsPromise,
    lowStockPromise,
    auditPromise,
    approvalsPromise,
    invoicesPromise,
  ]);

  const rawApprovals = appRes?.data;
  const pendingApprovals = Array.isArray(rawApprovals)
    ? rawApprovals
    : Array.isArray(rawApprovals?.approvals)
      ? rawApprovals.approvals
      : [];

  return {
    overview: ovRes?.data ?? null,
    orders: Array.isArray(ordRes?.data) ? ordRes.data : [],
    invoices: Array.isArray(invRes?.data) ? invRes.data : [],
    refundsCount: refRes?.data?.count ?? 0,
    pendingApprovals,
    lowStock: Array.isArray(stkRes?.data) ? stkRes.data : [],
    audit: Array.isArray(audRes?.data) ? audRes.data : [],
    partialError,
  };
}
