export type CardWidth = 3 | 4 | 6 | 8 | 12;
export type CardHeight = 2 | 4 | 6;

export interface DashboardCardInstance {
  uid: string;
  cardId: string;
  w: CardWidth;
  h: CardHeight;
}

export interface DashboardTabConfig {
  id: string;
  name: string;
  builtin?: boolean;
  cards: DashboardCardInstance[];
}

export interface DashboardContextFlags {
  hasCommerce: boolean;
  hasWorkflows: boolean;
  hasInvoices: boolean;
  hasPages: boolean;
  hasNews: boolean;
}

const STORAGE_KEY = 'hydro_admin_dashboard_tabs_v1';
const ACTIVE_TAB_KEY = 'hydro_admin_dashboard_active_tab_v1';

const VALID_WIDTHS = new Set<number>([3, 4, 6, 8, 12]);
const VALID_HEIGHTS = new Set<number>([2, 4, 6]);

let seq = 1;
function makeUid(cardId: string): string {
  return `${cardId}_${Date.now().toString(36)}_${(seq++).toString(36)}`;
}

function card(uid: string, cardId: string, w: CardWidth, h: CardHeight): DashboardCardInstance {
  return { uid, cardId, w, h };
}

/**
 * Builds crisp Accordee-inspired default dashboard tabs tailored to active HydroGo modules.
 */
export function buildDefaultDashboardTabs(flags: DashboardContextFlags): DashboardTabConfig[] {
  const overviewCards: DashboardCardInstance[] = flags.hasCommerce
    ? [
        card('ov_kpi_rev14', 'kpi_revenue_14d', 3, 2),
        card('ov_kpi_revtd', 'kpi_revenue_today', 3, 2),
        card('ov_kpi_ship', 'kpi_orders_to_ship', 3, 2),
        card('ov_kpi_wait', 'kpi_awaiting_payment', 3, 2),
        card('ov_ch_rev_ord', 'chart_revenue_orders', 8, 4),
        card('ov_ch_ord_st', 'chart_orders_status', 4, 4),
        card('ov_ch_funnel', 'chart_fulfillment_funnel', 6, 4),
        card('ov_ch_inv_st', flags.hasInvoices ? 'chart_invoices_status' : 'chart_daily_revenue', 6, 4),
        card('ov_ch_age', 'chart_status_age_bar', 12, 2),
        card('ov_ls_orders', 'list_recent_orders', 4, 6),
        card('ov_ls_queue', 'list_attention_queue', 4, 6),
        card('ov_ls_act', 'list_recent_activity', 4, 6),
      ]
    : [
        card('ov_kpi_pages', 'kpi_pages_published', 3, 2),
        card('ov_kpi_news', 'kpi_news_published', 3, 2),
        card('ov_kpi_mem', 'kpi_members_visitors', 3, 2),
        card('ov_kpi_req', 'kpi_runtime_requests', 3, 2),
        card('ov_ch_traffic', 'chart_traffic_trend', 8, 4),
        card('ov_ch_mix', 'chart_content_mix', 4, 4),
        ...(flags.hasInvoices ? [card('ov_ch_inv', 'chart_invoices_status', 6, 4), card('ov_ls_inv', 'list_recent_invoices', 6, 6)] : []),
        card('ov_ls_act', 'list_recent_activity', flags.hasInvoices ? 6 : 12, 6),
      ];

  const tabs: DashboardTabConfig[] = [
    {
      id: 'overview',
      name: 'Overview',
      builtin: true,
      cards: overviewCards,
    },
  ];

  if (flags.hasCommerce) {
    tabs.push({
      id: 'revenue',
      name: 'Revenue',
      builtin: true,
      cards: [
        card('rev_kpi_14d', 'kpi_revenue_14d', 3, 2),
        card('rev_kpi_today', 'kpi_revenue_today', 3, 2),
        card('rev_kpi_wait', 'kpi_awaiting_payment', 3, 2),
        card('rev_kpi_inv', flags.hasInvoices ? 'kpi_invoices_total' : 'kpi_members_visitors', 3, 2),
        card('rev_ch_trend', 'chart_revenue_orders', 8, 4),
        card('rev_ch_daily', 'chart_daily_revenue', 4, 4),
        card('rev_ch_age', 'chart_status_age_bar', 12, 2),
        card('rev_ls_ord', 'list_recent_orders', 6, 6),
        card('rev_ls_inv', flags.hasInvoices ? 'list_recent_invoices' : 'list_recent_activity', 6, 6),
      ],
    });
  }

  if (flags.hasWorkflows || flags.hasInvoices || flags.hasCommerce) {
    tabs.push({
      id: 'operations',
      name: 'Operations',
      builtin: true,
      cards: [
        card('ops_kpi_app', flags.hasWorkflows ? 'kpi_pending_approvals' : 'kpi_orders_to_ship', 3, 2),
        card('ops_kpi_stk', 'kpi_low_stock', 3, 2),
        card('ops_kpi_ship', 'kpi_orders_to_ship', 3, 2),
        card('ops_kpi_inv', flags.hasInvoices ? 'kpi_invoices_total' : 'kpi_members_visitors', 3, 2),
        card('ops_ch_fun', 'chart_fulfillment_funnel', 6, 4),
        card('ops_ch_inv', flags.hasInvoices ? 'chart_invoices_status' : 'chart_orders_status', 6, 4),
        card('ops_ls_q', 'list_attention_queue', 6, 6),
        card('ops_ls_act', 'list_recent_activity', 6, 6),
      ],
    });
  }

  return tabs;
}

function readStoredTabs(): DashboardTabConfig[] | null {
  try {
    if (typeof localStorage === 'undefined' || typeof localStorage.getItem !== 'function') return null;
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed) || parsed.length === 0) return null;
    const valid: DashboardTabConfig[] = [];
    for (const tab of parsed) {
      if (!tab || typeof tab.id !== 'string' || typeof tab.name !== 'string' || !Array.isArray(tab.cards)) continue;
      const cards: DashboardCardInstance[] = [];
      for (const c of tab.cards) {
        if (!c || typeof c.cardId !== 'string') continue;
        cards.push({
          uid: typeof c.uid === 'string' && c.uid ? c.uid : makeUid(c.cardId),
          cardId: c.cardId,
          w: (VALID_WIDTHS.has(c.w) ? c.w : 4) as CardWidth,
          h: (VALID_HEIGHTS.has(c.h) ? c.h : 4) as CardHeight,
        });
      }
      valid.push({
        id: tab.id,
        name: tab.name,
        builtin: Boolean(tab.builtin),
        cards,
      });
    }
    return valid.length > 0 ? valid : null;
  } catch {
    return null;
  }
}

function persistTabs(tabs: DashboardTabConfig[]): void {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(tabs));
    }
  } catch {
    // ignore storage quota errors
  }
}

function readStoredActiveTab(): string {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.getItem === 'function') {
      return localStorage.getItem(ACTIVE_TAB_KEY) || '';
    }
  } catch {
    // ignore
  }
  return '';
}

function persistActiveTab(id: string): void {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      localStorage.setItem(ACTIVE_TAB_KEY, id);
    }
  } catch {
    // ignore
  }
}

class DashboardLayoutStore {
  tabs = $state<DashboardTabConfig[]>([]);
  activeTabId = $state<string>('overview');
  private initialized = false;

  get activeTab(): DashboardTabConfig | undefined {
    return this.tabs.find((t) => t.id === this.activeTabId) ?? this.tabs[0];
  }

  init(flags: DashboardContextFlags, force = false): void {
    if (this.initialized && !force) return;
    const stored = readStoredTabs();
    const defaults = buildDefaultDashboardTabs(flags);
    this.tabs = stored ?? defaults;
    const savedActive = readStoredActiveTab();
    this.activeTabId = this.tabs.some((t) => t.id === savedActive) ? savedActive : (this.tabs[0]?.id ?? 'overview');
    this.initialized = true;
  }

  selectTab(id: string): void {
    if (!this.tabs.some((t) => t.id === id)) return;
    this.activeTabId = id;
    persistActiveTab(id);
  }

  addTab(name: string): string {
    const clean = name.trim() || 'Custom View';
    const id = `tab_${Date.now().toString(36)}_${(seq++).toString(36)}`;
    const next: DashboardTabConfig = { id, name: clean, builtin: false, cards: [] };
    this.tabs = [...this.tabs, next];
    this.activeTabId = id;
    persistTabs(this.tabs);
    persistActiveTab(id);
    return id;
  }

  renameTab(id: string, name: string): void {
    const clean = name.trim();
    if (!clean) return;
    this.tabs = this.tabs.map((t) => (t.id === id ? { ...t, name: clean } : t));
    persistTabs(this.tabs);
  }

  duplicateTab(id: string, copySuffix = 'Copy'): string | null {
    const src = this.tabs.find((t) => t.id === id);
    if (!src) return null;
    const nextId = `tab_${Date.now().toString(36)}_${(seq++).toString(36)}`;
    const copy: DashboardTabConfig = {
      id: nextId,
      name: `${src.name} (${copySuffix})`,
      builtin: false,
      cards: src.cards.map((c) => ({ ...c, uid: makeUid(c.cardId) })),
    };
    this.tabs = [...this.tabs, copy];
    this.activeTabId = nextId;
    persistTabs(this.tabs);
    persistActiveTab(nextId);
    return nextId;
  }

  deleteTab(id: string): void {
    if (this.tabs.length <= 1) return;
    this.tabs = this.tabs.filter((t) => t.id !== id);
    if (!this.tabs.some((t) => t.id === this.activeTabId)) {
      this.activeTabId = this.tabs[0]?.id ?? 'overview';
      persistActiveTab(this.activeTabId);
    }
    persistTabs(this.tabs);
  }

  resetAll(flags: DashboardContextFlags): void {
    this.tabs = buildDefaultDashboardTabs(flags);
    this.activeTabId = this.tabs[0]?.id ?? 'overview';
    persistTabs(this.tabs);
    persistActiveTab(this.activeTabId);
  }

  addCard(tabId: string, cardId: string, w: CardWidth, h: CardHeight): string {
    const uid = makeUid(cardId);
    this.tabs = this.tabs.map((t) =>
      t.id === tabId ? { ...t, cards: [...t.cards, { uid, cardId, w, h }] } : t
    );
    persistTabs(this.tabs);
    return uid;
  }

  removeCard(tabId: string, uid: string): void {
    this.tabs = this.tabs.map((t) =>
      t.id === tabId ? { ...t, cards: t.cards.filter((c) => c.uid !== uid) } : t
    );
    persistTabs(this.tabs);
  }

  duplicateCard(tabId: string, uid: string): void {
    this.tabs = this.tabs.map((t) => {
      if (t.id !== tabId) return t;
      const idx = t.cards.findIndex((c) => c.uid === uid);
      if (idx === -1) return t;
      const copy = { ...t.cards[idx], uid: makeUid(t.cards[idx].cardId) };
      const nextCards = [...t.cards];
      nextCards.splice(idx + 1, 0, copy);
      return { ...t, cards: nextCards };
    });
    persistTabs(this.tabs);
  }

  resizeCard(tabId: string, uid: string, w: CardWidth, h: CardHeight): void {
    this.tabs = this.tabs.map((t) =>
      t.id === tabId
        ? { ...t, cards: t.cards.map((c) => (c.uid === uid ? { ...c, w, h } : c)) }
        : t
    );
    persistTabs(this.tabs);
  }

  moveCard(tabId: string, fromIdx: number, toIdx: number): void {
    this.tabs = this.tabs.map((t) => {
      if (t.id !== tabId) return t;
      if (fromIdx < 0 || toIdx < 0 || fromIdx >= t.cards.length || toIdx >= t.cards.length || fromIdx === toIdx) {
        return t;
      }
      const next = [...t.cards];
      const [moved] = next.splice(fromIdx, 1);
      next.splice(toIdx, 0, moved);
      return { ...t, cards: next };
    });
    persistTabs(this.tabs);
  }
}

export const dashboardLayout = new DashboardLayoutStore();
