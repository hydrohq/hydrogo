import { getCardDefinition } from '$lib/components/dashboard/cardCatalog';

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
  /** The admin dashboard API only returns content/members/runtime/analytics to admins. */
  hasOverviewStats: boolean;
  canViewAudit: boolean;
}

const STORAGE_KEY = 'hydro_admin_dashboard_tabs_v1';
const ACTIVE_TAB_KEY = 'hydro_admin_dashboard_active_tab_v1';

const BUILTIN_TAB_KEYS: Record<string, string> = {
  overview: 'dashboard.studio.tabOverview',
  revenue: 'dashboard.studio.tabRevenue',
  operations: 'dashboard.studio.tabOperations',
};

/** Returns the translated default name for a built-in tab, or null for custom names. */
export function dashboardTabLabel(tab: DashboardTabConfig, translate: (key: string) => string): string {
  if (tab.builtin) {
    const key = BUILTIN_TAB_KEYS[tab.id];
    const defaultNames: Record<string, string> = { overview: 'Overview', revenue: 'Revenue', operations: 'Operations' };
    if (key && tab.name === defaultNames[tab.id]) return translate(key);
  }
  return tab.name;
}

function isCardAvailable(cardId: string, flags: DashboardContextFlags): boolean {
  const def = getCardDefinition(cardId);
  return Boolean(def && def.available(flags));
}

function filterTabsForFlags(tabs: DashboardTabConfig[], flags: DashboardContextFlags): DashboardTabConfig[] {
  return tabs.map((tab) => ({
    ...tab,
    cards: tab.cards.filter((c) => isCardAvailable(c.cardId, flags)),
  }));
}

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

  return filterTabsForFlags(tabs, flags);
}

function storageKey(base: string, scope: string): string {
  return scope ? `${base}:${scope}` : base;
}

function readTabsFromKey(key: string, flags: DashboardContextFlags | null): DashboardTabConfig[] | null {
  try {
    if (typeof localStorage === 'undefined' || typeof localStorage.getItem !== 'function') return null;
    const raw = localStorage.getItem(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed) || parsed.length === 0) return null;
    const valid: DashboardTabConfig[] = [];
    for (const tab of parsed) {
      if (!tab || typeof tab.id !== 'string' || typeof tab.name !== 'string' || !Array.isArray(tab.cards)) continue;
      const cards: DashboardCardInstance[] = [];
      for (const c of tab.cards) {
        if (!c || typeof c.cardId !== 'string' || (flags && !isCardAvailable(c.cardId, flags))) continue;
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

function readStoredTabs(flags: DashboardContextFlags, scope: string): DashboardTabConfig[] | null {
  return readTabsFromKey(storageKey(STORAGE_KEY, scope), flags);
}

/**
 * Copies the old unscoped layout into this user's scoped key once. The copy
 * is unfiltered so a non-admin opening the dashboard first cannot strip
 * admin-only cards from what an admin later migrates. Legacy keys are removed
 * only after an admin claims them; otherwise a non-admin would destroy the
 * previous admin's tabs before that admin signs in on this browser.
 */
function migrateLegacyStorage(flags: DashboardContextFlags, scope: string): void {
  if (!scope) return;
  try {
    if (typeof localStorage === 'undefined' || typeof localStorage.getItem !== 'function') return;
    const legacyTabs = localStorage.getItem(STORAGE_KEY);
    const legacyActive = localStorage.getItem(ACTIVE_TAB_KEY);
    if (legacyTabs === null && legacyActive === null) return;
    const scopedKey = storageKey(STORAGE_KEY, scope);
    const scopedActiveKey = storageKey(ACTIVE_TAB_KEY, scope);
    let hasUsableLegacy = false;
    if (legacyTabs !== null) {
      const usable = readTabsFromKey(STORAGE_KEY, null);
      if (usable) {
        hasUsableLegacy = true;
        if (localStorage.getItem(scopedKey) === null) localStorage.setItem(scopedKey, JSON.stringify(usable));
      } else {
        localStorage.removeItem(STORAGE_KEY);
      }
    }
    if (legacyActive !== null) {
      if (localStorage.getItem(scopedActiveKey) === null) localStorage.setItem(scopedActiveKey, legacyActive);
      hasUsableLegacy = true;
    }
    if (flags.hasOverviewStats || !hasUsableLegacy) {
      localStorage.removeItem(STORAGE_KEY);
      localStorage.removeItem(ACTIVE_TAB_KEY);
    }
  } catch {
    // ignore storage errors; the dashboard falls back to defaults
  }
}

function persistTabs(tabs: DashboardTabConfig[], scope: string): void {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      localStorage.setItem(storageKey(STORAGE_KEY, scope), JSON.stringify(tabs));
    }
  } catch {
    // ignore storage quota errors
  }
}

function readStoredActiveTab(scope: string): string {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.getItem === 'function') {
      return localStorage.getItem(storageKey(ACTIVE_TAB_KEY, scope)) || '';
    }
  } catch {
    // ignore
  }
  return '';
}

function persistActiveTab(id: string, scope: string): void {
  try {
    if (typeof localStorage !== 'undefined' && typeof localStorage.setItem === 'function') {
      localStorage.setItem(storageKey(ACTIVE_TAB_KEY, scope), id);
    }
  } catch {
    // ignore
  }
}

class DashboardLayoutStore {
  tabs = $state<DashboardTabConfig[]>([]);
  activeTabId = $state<string>('overview');
  private initialized = false;
  private scope = '';

  get activeTab(): DashboardTabConfig | undefined {
    return this.tabs.find((t) => t.id === this.activeTabId) ?? this.tabs[0];
  }

  init(flags: DashboardContextFlags, force = false, scope = ''): void {
    if (scope !== this.scope) {
      this.scope = scope;
      this.initialized = false;
    }
    if (this.initialized && !force) return;
    migrateLegacyStorage(flags, this.scope);
    const stored = readStoredTabs(flags, this.scope);
    const defaults = buildDefaultDashboardTabs(flags);
    this.tabs = stored ?? defaults;
    const savedActive = readStoredActiveTab(this.scope);
    this.activeTabId = this.tabs.some((t) => t.id === savedActive) ? savedActive : (this.tabs[0]?.id ?? 'overview');
    this.initialized = true;
  }

  selectTab(id: string): void {
    if (!this.tabs.some((t) => t.id === id)) return;
    this.activeTabId = id;
    persistActiveTab(id, this.scope);
  }

  addTab(name: string): string {
    const clean = name.trim() || 'Custom View';
    const id = `tab_${Date.now().toString(36)}_${(seq++).toString(36)}`;
    const next: DashboardTabConfig = { id, name: clean, builtin: false, cards: [] };
    this.tabs = [...this.tabs, next];
    this.activeTabId = id;
    persistTabs(this.tabs, this.scope);
    persistActiveTab(id, this.scope);
    return id;
  }

  renameTab(id: string, name: string): void {
    const clean = name.trim();
    if (!clean) return;
    this.tabs = this.tabs.map((t) => (t.id === id ? { ...t, name: clean } : t));
    persistTabs(this.tabs, this.scope);
  }

  duplicateTab(id: string, copySuffix = 'Copy', sourceLabel?: string): string | null {
    const src = this.tabs.find((t) => t.id === id);
    if (!src) return null;
    const nextId = `tab_${Date.now().toString(36)}_${(seq++).toString(36)}`;
    const copy: DashboardTabConfig = {
      id: nextId,
      name: `${sourceLabel ?? src.name} (${copySuffix})`,
      builtin: false,
      cards: src.cards.map((c) => ({ ...c, uid: makeUid(c.cardId) })),
    };
    this.tabs = [...this.tabs, copy];
    this.activeTabId = nextId;
    persistTabs(this.tabs, this.scope);
    persistActiveTab(nextId, this.scope);
    return nextId;
  }

  deleteTab(id: string): void {
    if (this.tabs.length <= 1) return;
    this.tabs = this.tabs.filter((t) => t.id !== id);
    if (!this.tabs.some((t) => t.id === this.activeTabId)) {
      this.activeTabId = this.tabs[0]?.id ?? 'overview';
      persistActiveTab(this.activeTabId, this.scope);
    }
    persistTabs(this.tabs, this.scope);
  }

  resetAll(flags: DashboardContextFlags): void {
    this.tabs = buildDefaultDashboardTabs(flags);
    this.activeTabId = this.tabs[0]?.id ?? 'overview';
    persistTabs(this.tabs, this.scope);
    persistActiveTab(this.activeTabId, this.scope);
  }

  addCard(tabId: string, cardId: string, w: CardWidth, h: CardHeight): string {
    const uid = makeUid(cardId);
    this.tabs = this.tabs.map((t) =>
      t.id === tabId ? { ...t, cards: [...t.cards, { uid, cardId, w, h }] } : t
    );
    persistTabs(this.tabs, this.scope);
    return uid;
  }

  removeCard(tabId: string, uid: string): void {
    this.tabs = this.tabs.map((t) =>
      t.id === tabId ? { ...t, cards: t.cards.filter((c) => c.uid !== uid) } : t
    );
    persistTabs(this.tabs, this.scope);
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
    persistTabs(this.tabs, this.scope);
  }

  resizeCard(tabId: string, uid: string, w: CardWidth, h: CardHeight): void {
    this.tabs = this.tabs.map((t) =>
      t.id === tabId
        ? { ...t, cards: t.cards.map((c) => (c.uid === uid ? { ...c, w, h } : c)) }
        : t
    );
    persistTabs(this.tabs, this.scope);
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
    persistTabs(this.tabs, this.scope);
  }
}

export const dashboardLayout = new DashboardLayoutStore();
