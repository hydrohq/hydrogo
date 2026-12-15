import type {
  AIAccessOverview,
  AdminDashboardConfig,
  AdminDashboardSummary,
  Collection,
  DiscountCode,
  LedgerAccountSummary,
  LedgerJournal,
  RefundRequired,
  WorkflowApproval,
  WorkflowDefinition,
  WorkflowRun,
} from '$lib/api/types';
import type { SavedView } from '$lib/schema/filterRules';

export interface ErpDemoData {
  dashboards: AdminDashboardConfig[];
  workflows: WorkflowDefinition[];
  workflowRuns: WorkflowRun[];
  approvals: WorkflowApproval[];
  ledgerAccounts: LedgerAccountSummary[];
  ledgerJournals: LedgerJournal[];
  orders: Array<Record<string, any>>;
  discountCodes: DiscountCode[];
  refundsRequired: RefundRequired[];
  stock: Record<string, { available: number; reserved: number }>;
  stockMovements: Record<string, Array<Record<string, any>>>;
  sessions: Array<Record<string, any>>;
  devices: Array<Record<string, any>>;
  tokens: Array<Record<string, any>>;
  contentActivity: Record<string, Array<Record<string, any>>>;
  savedViews: Record<string, SavedView[]>;
  aiAccess: AIAccessOverview;
  content: Record<string, Array<Record<string, any>>>;
}

export const ERP_COMMERCE_RESOURCES: Collection[] = [
  {
    id: 'appointments',
    label: 'Appointments',
    labels: { en: 'Appointments', tr: 'Randevular' },
    singular: 'Appointment',
    plural: 'Appointments',
    source: 'content_type',
    type: 'collection',
    api_path: '/api/v1/admin/content/appointments',
    title_field: 'client_name',
    state_machine: {
      field: 'status',
      initial: 'planned',
      transitions: [
        { from: 'planned', to: 'confirmed' },
        { from: 'confirmed', to: 'done' },
      ],
    },
    views: {
      tabs: [
        { id: 'planned', label: 'Planned', filter: 'status=planned' },
        { id: 'confirmed', label: 'Confirmed', filter: 'status=confirmed' },
      ],
      kanban: {
        id: 'appointment_board',
        label: 'Kanban Board',
        field: 'status',
        title_field: 'client_name',
        card_fields: ['room', 'specialist'],
        columns: ['planned', 'confirmed', 'done'],
      },
      calendar: {
        id: 'room_calendar',
        label: 'Room Calendar',
        starts_at: 'starts_at',
        ends_at: 'ends_at',
        resource_field: 'room',
        title_field: 'client_name',
      },
    },
    fields: [
      { id: 'client_name', name: 'client_name', label: 'Client', kind: 'text', required: true, list: true, filterable: true },
      { id: 'room', name: 'room', label: 'Room / Resource', kind: 'select', options: ['Room A', 'Room B', 'Room C'], required: true, list: true, filterable: true },
      { id: 'specialist', name: 'specialist', label: 'Specialist', kind: 'select', options: ['Dr. Claire Bennett', 'Samir Patel'], list: true, filterable: true },
      { id: 'status', name: 'status', label: 'Status', kind: 'select', options: ['planned', 'confirmed', 'done'], list: true, filterable: true },
      { id: 'starts_at', name: 'starts_at', label: 'Starts At', kind: 'datetime', required: true, list: true, filterable: true },
      { id: 'ends_at', name: 'ends_at', label: 'Ends At', kind: 'datetime', required: true, list: true },
      { id: 'fee', name: 'fee', label: 'Fee', kind: 'number', list: true, filterable: true },
    ],
  },
  {
    id: 'clients',
    label: 'Clients',
    labels: { en: 'Clients', tr: 'Müşteriler' },
    singular: 'Client',
    plural: 'Clients',
    source: 'content_type',
    type: 'collection',
    api_path: '/api/v1/admin/content/clients',
    title_field: 'name',
    fields: [
      { id: 'name', name: 'name', label: 'Name / Company', kind: 'text', required: true, list: true, filterable: true },
      { id: 'email', name: 'email', label: 'Email', kind: 'text', list: true },
      { id: 'segment', name: 'segment', label: 'Segment', kind: 'select', options: ['b2b', 'individual'], list: true, filterable: true },
      { id: 'tax_id', name: 'tax_id', label: 'Tax / National ID (Encrypted)', kind: 'text' },
      { id: 'internal_note', name: 'internal_note', label: 'Internal Note', kind: 'text' },
    ],
  },
  {
    id: 'invoices',
    label: 'Invoices',
    labels: { en: 'Invoices', tr: 'Faturalar' },
    singular: 'Invoice',
    plural: 'Invoices',
    source: 'content_type',
    type: 'collection',
    api_path: '/api/v1/admin/content/invoices',
    title_field: 'invoice_no',
    versioned: true,
    state_machine: {
      field: 'status',
      initial: 'draft',
      transitions: [
        { from: 'draft', to: 'approved' },
        { from: 'approved', to: 'paid' },
      ],
      amend: { cancel_state: 'cancelled' },
    },
    views: {
      tabs: [
        { id: 'drafts', label: 'Drafts', filter: 'status=draft' },
        { id: 'approved', label: 'Approved', filter: 'status=approved' },
        { id: 'paid', label: 'Paid', filter: 'status=paid' },
      ],
      kanban: {
        id: 'invoice_board',
        label: 'Invoice Board',
        field: 'status',
        title_field: 'invoice_no',
        card_fields: ['customer_name', 'total'],
        columns: ['draft', 'approved', 'paid', 'cancelled'],
      },
    },
    fields: [
      { id: 'invoice_no', name: 'invoice_no', label: 'Invoice No', kind: 'text', required: true, unique: true, list: true, filterable: true },
      { id: 'customer_name', name: 'customer_name', label: 'Customer', kind: 'text', required: true, list: true, filterable: true },
      { id: 'status', name: 'status', label: 'Status', kind: 'select', options: ['draft', 'approved', 'paid', 'cancelled'], list: true, filterable: true },
      { id: 'issue_date', name: 'issue_date', label: 'Issue Date', kind: 'date', list: true, filterable: true },
      { id: 'total', name: 'total', label: 'Total', kind: 'number', list: true, filterable: true },
      { id: 'locked_code', name: 'locked_code', label: 'Accounting Code', kind: 'text', read_only_when: "status != 'draft'" },
      { id: 'amended_from', name: 'amended_from', label: 'Amended From', kind: 'relation', relation: { collection: 'invoices', cardinality: 'one' } },
      {
        id: 'lines',
        name: 'lines',
        label: 'Line Items',
        kind: 'lines',
        min_rows: 1,
        max_rows: 20,
        total_field: 'line_total',
        quantity_field: 'quantity',
        unit_price_field: 'unit_price',
        rollup_field: 'total',
        fields: [
          { id: 'description', name: 'description', label: 'Description', kind: 'text', required: true },
          { id: 'quantity', name: 'quantity', label: 'Qty', kind: 'number', required: true },
          { id: 'unit_price', name: 'unit_price', label: 'Unit Price', kind: 'number', required: true },
          { id: 'line_total', name: 'line_total', label: 'Line Total', kind: 'number' },
        ],
      },
    ],
  },
  {
    id: 'categories',
    label: 'Categories',
    labels: { en: 'Categories', tr: 'Kategoriler' },
    singular: 'Category',
    plural: 'Categories',
    source: 'content_type',
    type: 'collection',
    api_path: '/api/v1/admin/content/clients',
    title_field: 'name',
    fields: [
      { id: 'name', name: 'name', label: 'Name', kind: 'text', required: true, list: true },
      { id: 'slug', name: 'slug', label: 'Slug', kind: 'text', required: true, list: true },
    ],
  },
  {
    id: 'products',
    label: 'Products',
    labels: { en: 'Products', tr: 'Ürünler' },
    singular: 'Product',
    plural: 'Products',
    source: 'content_type',
    type: 'collection',
    api_path: '/api/v1/admin/content/clients',
    title_field: 'name',
    fields: [
      { id: 'name', name: 'name', label: 'Name', kind: 'text', required: true, list: true },
      { id: 'slug', name: 'slug', label: 'Slug', kind: 'text', required: true, list: true },
      { id: 'category', name: 'category', label: 'Category', kind: 'relation', relation: { collection: 'categories', cardinality: 'one' }, list: true },
      { id: 'base_price', name: 'base_price', label: 'Price', kind: 'number', list: true },
      { id: 'currency', name: 'currency', label: 'Currency', kind: 'text' },
      { id: 'status', name: 'status', label: 'Status', kind: 'select', options: ['draft', 'published'], list: true },
    ],
  },
  {
    id: 'variants',
    label: 'Variants',
    labels: { en: 'Variants', tr: 'Varyantlar' },
    singular: 'Variant',
    plural: 'Variants',
    group: 'Advanced',
    source: 'content_type',
    type: 'collection',
    title_field: 'sku',
    fields: [
      { id: 'product', name: 'product', label: 'Product', kind: 'relation', relation: { collection: 'products', cardinality: 'one' }, required: true },
      { id: 'sku', name: 'sku', label: 'SKU', kind: 'text', required: true, list: true },
      { id: 'color', name: 'color', label: 'Color', kind: 'text', list: true },
      { id: 'size', name: 'size', label: 'Size', kind: 'text', list: true },
    ],
  },
];

export const ERP_DASHBOARDS: AdminDashboardConfig[] = [
  {
    id: 'operations',
    title: 'Operations & Finance Overview',
    titles: { en: 'Operations & Finance Overview', tr: 'Operasyon & Finans Özeti' },
    description: 'Live exact-decimal metrics computed from invoices and scheduled appointments.',
    default_range: '30d',
    date_field: 'created_at',
    widgets: [
      { id: 'kpi_invoice_total', type: 'kpi', title: 'Invoice Volume', span: 1, collection: 'invoices', metric: 'sum', field: 'total', format: 'currency', currency: 'TRY', decimals: 2 },
      { id: 'kpi_invoice_count', type: 'kpi', title: 'Invoices', span: 1, collection: 'invoices', metric: 'count', format: 'number' },
      { id: 'kpi_appointment_count', type: 'kpi', title: 'Appointments', span: 1, collection: 'appointments', metric: 'count', format: 'number' },
      { id: 'bar_status_total', type: 'bar', title: 'Invoice Total by Status', span: 2, collection: 'invoices', metric: 'sum', field: 'total', group_by: 'status', format: 'currency', currency: 'TRY', decimals: 2 },
      { id: 'donut_room_share', type: 'donut', title: 'Appointments by Room', span: 2, collection: 'appointments', metric: 'count', group_by: 'room', format: 'number' },
      { id: 'line_daily_invoices', type: 'line', title: 'Daily Invoice Volume', span: 2, collection: 'invoices', metric: 'sum', field: 'total', group_by: 'created_at', date_trunc: 'day', format: 'currency', currency: 'TRY', decimals: 2 },
      { id: 'table_specialists', type: 'table', title: 'Appointments by Specialist', span: 2, collection: 'appointments', metric: 'count', group_by: 'specialist', format: 'number' },
    ],
  },
];

export const ERP_DASHBOARD_SUMMARIES: AdminDashboardSummary[] = ERP_DASHBOARDS.map((d) => ({
  id: d.id,
  title: d.title,
  titles: d.titles,
  description: d.description,
  path: `/dashboards/${d.id}`,
  widget_count: d.widgets.length,
}));

export function createErpDemoData(daysAgoIso: (days: number) => string): ErpDemoData {
  const todayStr = new Date().toISOString().slice(0, 10);
  const tomorrowStr = new Date(Date.now() + 86400_000).toISOString().slice(0, 10);

  return {
    dashboards: ERP_DASHBOARDS,
    workflows: [
      {
        id: 'expense_approval',
        name: 'Expense & Invoice Sign-Off',
        description: 'Pauses for human manager approval before posting ledger disbursement.',
        enabled: true,
        trigger: { event: 'expense.submitted', manual: true },
        steps: [
          { id: 'editor_gate', action: 'approval' },
          { id: 'notify_finance', action: 'webhook', retry: { max_attempts: 3, backoff: 'exponential' } },
        ],
      },
      {
        id: 'invoice_notify',
        name: 'Invoice Receipt Dispatch',
        description: 'Sends customer receipt and updates fulfillment webhooks.',
        enabled: true,
        trigger: { event: 'content.invoices.state_changed', manual: true },
        steps: [
          { id: 'render_print', action: 'email' },
          { id: 'sync_erp', action: 'webhook' },
        ],
      },
    ],
    workflowRuns: [
      {
        id: 'wfr_demo_pending',
        workflow_id: 'expense_approval',
        trigger_topic: 'expense.submitted',
        status: 'waiting_approval',
        payload_json: JSON.stringify({ code: 'EXP-2026-04', amount: '2450.00 TRY', department: 'Operations', requester: 'Samir Patel' }),
        state_json: JSON.stringify({ awaiting: 'editor_gate' }),
        current_step_index: 0,
        current_step_id: 'editor_gate',
        attempts: 0,
        next_run_at: daysAgoIso(0),
        created_at: daysAgoIso(0),
        updated_at: daysAgoIso(0),
      },
      {
        id: 'wfr_demo_done',
        workflow_id: 'invoice_notify',
        trigger_topic: 'content.invoices.state_changed',
        status: 'completed',
        payload_json: JSON.stringify({ invoice_no: 'INV-2026-001', total: '2000.00 TRY' }),
        state_json: JSON.stringify({ dispatched: true }),
        current_step_index: 2,
        current_step_id: '',
        attempts: 1,
        next_run_at: daysAgoIso(1),
        created_at: daysAgoIso(1),
        updated_at: daysAgoIso(1),
        completed_at: daysAgoIso(1),
      },
    ],
    approvals: [
      {
        id: 'wfa_demo_01',
        run_id: 'wfr_demo_pending',
        workflow_id: 'expense_approval',
        step_index: 0,
        step_id: 'editor_gate',
        title: 'Expense Request: EXP-2026-04 (2,450.00 TRY)',
        summary: { amount: '2450.00 TRY', code: 'EXP-2026-04', department: 'Operations', requester: 'Samir Patel' },
        approver_roles: ['admin'],
        min_approvals: 1,
        approved_count: 0,
        status: 'pending',
        require_comment_on_reject: true,
        expires_at: new Date(Date.now() + 2 * 86400_000).toISOString(),
        version: 1,
        created_at: daysAgoIso(0),
        updated_at: daysAgoIso(0),
        can_decide: true,
        decisions: [],
      },
    ],
    ledgerAccounts: [
      {
        id: 'lacc_cash',
        code: '100.01',
        name: 'Main Cash (TRY)',
        type: 'asset',
        currency: 'TRY',
        active: true,
        created_at: daysAgoIso(30),
        updated_at: daysAgoIso(0),
        debit_total_minor: 200000,
        credit_total_minor: 0,
        balance_minor: 200000,
      },
      {
        id: 'lacc_bank',
        code: '102.01',
        name: 'Treasury Bank Account',
        type: 'asset',
        currency: 'TRY',
        active: true,
        created_at: daysAgoIso(30),
        updated_at: daysAgoIso(0),
        debit_total_minor: 125000,
        credit_total_minor: 0,
        balance_minor: 125000,
      },
      {
        id: 'lacc_rev',
        code: '600.01',
        name: 'Service & Consulting Revenue',
        type: 'revenue',
        currency: 'TRY',
        active: true,
        created_at: daysAgoIso(30),
        updated_at: daysAgoIso(0),
        debit_total_minor: 0,
        credit_total_minor: 325000,
        balance_minor: 325000,
      },
    ],
    ledgerJournals: [
      {
        id: 'ljrn_01',
        posted_at: daysAgoIso(1),
        reference_type: 'invoice',
        reference_id: 'inv_001',
        memo: 'INV-2026-001 Cash Settlement',
        created_by: 'admin@example.com',
        created_at: daysAgoIso(1),
        lines: [
          { id: 'll_01', journal_id: 'ljrn_01', account_id: 'lacc_cash', debit_minor: 200000, credit_minor: 0, created_at: daysAgoIso(1) },
          { id: 'll_02', journal_id: 'ljrn_01', account_id: 'lacc_rev', debit_minor: 0, credit_minor: 200000, created_at: daysAgoIso(1) },
        ],
      },
      {
        id: 'ljrn_02',
        posted_at: daysAgoIso(0),
        reference_type: 'invoice',
        reference_id: 'inv_003',
        memo: 'INV-2026-003 Wire Transfer',
        created_by: 'admin@example.com',
        created_at: daysAgoIso(0),
        lines: [
          { id: 'll_03', journal_id: 'ljrn_02', account_id: 'lacc_bank', debit_minor: 125000, credit_minor: 0, created_at: daysAgoIso(0) },
          { id: 'll_04', journal_id: 'ljrn_02', account_id: 'lacc_rev', debit_minor: 0, credit_minor: 125000, created_at: daysAgoIso(0) },
        ],
      },
    ],
    orders: [
      {
        id: 'ord_demo_01',
        order_number: 'HG-1042',
        guest_name: 'Alex Rivera',
        guest_email: 'alex@meridian.example',
        guest_city: 'Istanbul',
        guest_country: 'TR',
        currency: 'TRY',
        subtotal_cents: 185000,
        discount_cents: 0,
        tax_cents: 37000,
        shipping_cents: 0,
        total_cents: 222000,
        payment_method: 'card',
        payment_status: 'paid',
        fulfillment_status: 'preparing',
        created_at: daysAgoIso(0),
        items: [
          { variant_id: 'var_demo_01', sku: 'LIN-BLK-M', title: 'Linen Overshirt (Black / M)', quantity: 1, unit_price_cents: 185000, total_cents: 185000 },
        ],
      },
      {
        id: 'ord_demo_02',
        order_number: 'HG-1041',
        guest_name: 'Northstar Logistics',
        guest_email: 'ap@northstar.example',
        guest_city: 'Ankara',
        guest_country: 'TR',
        currency: 'TRY',
        subtotal_cents: 95000,
        discount_code: 'LAUNCH15',
        discount_cents: 14250,
        tax_cents: 16150,
        shipping_cents: 0,
        total_cents: 96900,
        payment_method: 'bank_transfer',
        payment_status: 'pending',
        fulfillment_status: 'unfulfilled',
        created_at: daysAgoIso(1),
        items: [
          { variant_id: 'var_demo_03', sku: 'CAN-SND-L', title: 'Heavy Canvas Tote (Sand / L)', quantity: 1, unit_price_cents: 95000, total_cents: 95000 },
        ],
      },
    ],
    discountCodes: [
      { id: 'dsc_01', code: 'LAUNCH15', kind: 'percent', value: 15, min_subtotal_cents: 50000, max_redemptions: 100, redeemed_count: 14, active: true, starts_at: daysAgoIso(10), ends_at: new Date(Date.now() + 30 * 86400_000).toISOString() },
      { id: 'dsc_02', code: 'WELCOME200', kind: 'fixed', value: 20000, min_subtotal_cents: 100000, max_redemptions: 50, redeemed_count: 6, active: true, starts_at: daysAgoIso(5), ends_at: new Date(Date.now() + 20 * 86400_000).toISOString() },
    ],
    refundsRequired: [],
    stock: {
      var_demo_01: { available: 18, reserved: 2 },
      var_demo_02: { available: 3, reserved: 1 },
      var_demo_03: { available: 0, reserved: 0 },
      var_demo_04: { available: 24, reserved: 0 },
    },
    stockMovements: {
      var_demo_01: [
        { id: 'smv_01', variant_id: 'var_demo_01', delta: 20, available_before: 0, available_after: 20, kind: 'restock', note: 'Initial warehouse batch', created_at: daysAgoIso(3) },
        { id: 'smv_02', variant_id: 'var_demo_01', delta: -2, available_before: 20, available_after: 18, kind: 'sale', note: 'Order HG-1042 allocation', created_at: daysAgoIso(0) },
      ],
      var_demo_02: [
        { id: 'smv_03', variant_id: 'var_demo_02', delta: 3, available_before: 0, available_after: 3, kind: 'restock', note: 'Low-stock shelf replenish', created_at: daysAgoIso(1) },
      ],
    },
    sessions: [
      { id: 'sess_current', user_agent: 'Browser Sandbox Session (v0.17.0)', ip_address: '127.0.0.1', current: true, last_active_at: daysAgoIso(0) },
    ],
    devices: [
      { device_id: 'ios-ipad-01', platform: 'apns', device_name: 'Operations iPad Pro', app_version: '1.4.0', privacy_mode: 'masked', last_seen_at: daysAgoIso(0), created_at: daysAgoIso(12) },
      { device_id: 'and-pixel-02', platform: 'fcm', device_name: 'Warehouse Scanner Pixel', app_version: '1.4.0', privacy_mode: 'full', last_seen_at: daysAgoIso(1), created_at: daysAgoIso(7) },
    ],
    tokens: [
      { id: 'pat_demo_01', name: 'CLI Integration Token', prefix: 'hyd_pat_92a1', scopes: ['content:read', 'commerce:read'], created_at: daysAgoIso(5), last_used_at: daysAgoIso(0) },
    ],
    contentActivity: {
      inv_002: [
        { kind: 'audit', id: 'act_01', action: 'content.create', actor: 'admin@example.com', at: daysAgoIso(2), version: 1, changes: [{ field: 'status', to: 'draft' }] },
        { kind: 'audit', id: 'act_02', action: 'content.state', actor: 'admin@example.com', at: daysAgoIso(1), version: 2, changes: [{ field: 'status', from: 'draft', to: 'approved' }] },
      ],
    },
    savedViews: {
      invoices: [
        {
          id: 'sv_demo_high_val',
          collection_id: 'invoices',
          owner_actor: 'admin@example.com',
          is_owner: true,
          name: 'High Value Active',
          shared: true,
          config: {
            filters: [
              { field: 'total', op: 'gte', value: '1200' },
              { field: 'status', op: 'ne', value: 'draft' },
            ],
            columns: ['invoice_no', 'customer_name', 'status', 'total'],
          },
          created_at: daysAgoIso(2),
          updated_at: daysAgoIso(1),
        },
      ],
      appointments: [
        {
          id: 'sv_demo_confirmed_apts',
          collection_id: 'appointments',
          owner_actor: 'admin@example.com',
          is_owner: true,
          name: 'Confirmed Only',
          shared: true,
          config: {
            filters: [{ field: 'status', op: 'eq', value: 'confirmed' }],
          },
          created_at: daysAgoIso(2),
          updated_at: daysAgoIso(1),
        },
      ],
    },
    aiAccess: {
      endpoint_url: 'https://hydrogo.dev/api/v1/mcp',
      protocol_version: '2025-03-26',
      auth_required: true,
      client_configs: {
        antigravity: '{\n  "mcpServers": {\n    "hydrogo": {\n      "url": "https://hydrogo.dev/api/v1/mcp"\n    }\n  }\n}',
        cursor: '{\n  "mcpServers": {\n    "hydrogo": {\n      "url": "https://hydrogo.dev/api/v1/mcp",\n      "transport": "streamable-http"\n    }\n  }\n}',
      },
      tools: [
        { name: 'query_collection', description: 'Query filtered collection records respecting RBAC & RLS', category: 'collections', mutating: false },
        { name: 'mutate_record', description: 'Create, update, or transition workflow state with validation', category: 'collections', mutating: true },
        { name: 'aggregate_metrics', description: 'Exact-decimal grouped analytics on collections', category: 'analytics', mutating: false },
      ],
      tokens: [
        { id: 'mcp_tok_01', name: 'Readonly Analyst Agent', kind: 'api_key', prefix: 'hyd_mcp_77b4', scopes: ['collections:read', 'analytics:read'], created_at: daysAgoIso(4), last_used_at: daysAgoIso(0) },
      ],
      audit_entries: [
        { id: 'mcp_aud_01', at: daysAgoIso(0), actor: 'analyst-agent', action: 'mcp.aggregate_metrics', resource: 'invoices', target: 'operations', request_id: 'req_mcp_01' },
      ],
    },
    content: {
      appointments: [
        { id: 'apt_01', client_name: 'Alex Rivera', room: 'Room A', specialist: 'Dr. Claire Bennett', status: 'planned', starts_at: `${todayStr}T09:30`, ends_at: `${todayStr}T10:30`, fee: 1200, version: 1, created_at: daysAgoIso(0), updated_at: daysAgoIso(0) },
        { id: 'apt_02', client_name: 'Elena Brooks', room: 'Room B', specialist: 'Samir Patel', status: 'confirmed', starts_at: `${todayStr}T11:30`, ends_at: `${todayStr}T12:30`, fee: 950, version: 2, created_at: daysAgoIso(0), updated_at: daysAgoIso(0) },
        { id: 'apt_03', client_name: 'Marcus Cole', room: 'Room A', specialist: 'Dr. Claire Bennett', status: 'done', starts_at: `${todayStr}T14:00`, ends_at: `${todayStr}T15:00`, fee: 1200, version: 3, created_at: daysAgoIso(1), updated_at: daysAgoIso(0) },
        { id: 'apt_04', client_name: 'Nora Hayes', room: 'Room C', specialist: 'Samir Patel', status: 'planned', starts_at: `${tomorrowStr}T10:00`, ends_at: `${tomorrowStr}T11:00`, fee: 1100, version: 1, created_at: daysAgoIso(2), updated_at: daysAgoIso(1) },
      ],
      clients: [
        { id: 'cli_01', name: 'Meridian Studio Ltd.', email: 'billing@meridian.example', segment: 'b2b', tax_id: 'TR-9841029384', internal_note: 'Priority SLA partner', version: 1, created_at: daysAgoIso(12), updated_at: daysAgoIso(2) },
        { id: 'cli_02', name: 'Northstar Logistics', email: 'ap@northstar.example', segment: 'b2b', tax_id: 'TR-4510298374', internal_note: 'Net-15 wire settlement', version: 1, created_at: daysAgoIso(8), updated_at: daysAgoIso(1) },
        { id: 'cli_03', name: 'Alex Rivera', email: 'alex@meridian.example', segment: 'individual', tax_id: 'TR-1928374655', internal_note: 'Follow-up scheduled', version: 1, created_at: daysAgoIso(3), updated_at: daysAgoIso(0) },
      ],
      invoices: [
        {
          id: 'inv_005', invoice_no: 'INV-2026-005', customer_name: 'Northstar Logistics', status: 'draft', issue_date: todayStr, total: '980.00', locked_code: 'ACCT-105', version: 1,
          lines: [{ description: 'Monthly Platform Support', quantity: 1, unit_price: '980.00', line_total: '980.00' }],
          created_at: daysAgoIso(0), updated_at: daysAgoIso(0),
        },
        {
          id: 'inv_004', invoice_no: 'INV-2026-004', customer_name: 'Meridian Studio Ltd.', status: 'draft', issue_date: todayStr, total: '1300.40', locked_code: 'ACCT-104', version: 1,
          lines: [
            { description: 'Core Architecture Audit', quantity: 2, unit_price: '450.20', line_total: '900.40' },
            { description: 'Schema Rollout Fee', quantity: 1, unit_price: '400.00', line_total: '400.00' },
          ],
          created_at: daysAgoIso(0), updated_at: daysAgoIso(0),
        },
        {
          id: 'inv_003', invoice_no: 'INV-2026-003', customer_name: 'Alex Rivera', status: 'paid', issue_date: todayStr, total: '1250.00', locked_code: 'ACCT-103', version: 3,
          lines: [{ description: 'Advisory Package', quantity: 1, unit_price: '1250.00', line_total: '1250.00' }],
          created_at: daysAgoIso(1), updated_at: daysAgoIso(0),
        },
        {
          id: 'inv_002', invoice_no: 'INV-2026-002', customer_name: 'Northstar Logistics', status: 'approved', issue_date: todayStr, total: '1200.75', locked_code: 'ACCT-102', version: 2,
          lines: [{ description: 'Multi-Region Migration', quantity: 1, unit_price: '1200.75', line_total: '1200.75' }],
          created_at: daysAgoIso(2), updated_at: daysAgoIso(1),
        },
        {
          id: 'inv_001', invoice_no: 'INV-2026-001', customer_name: 'Meridian Studio Ltd.', status: 'paid', issue_date: todayStr, total: '2000.00', locked_code: 'ACCT-101', version: 3,
          lines: [{ description: 'Annual Platform Retainer', quantity: 2, unit_price: '1000.00', line_total: '2000.00' }],
          created_at: daysAgoIso(3), updated_at: daysAgoIso(1),
        },
      ],
      categories: [
        { id: 'cat_apparel', name: 'Apparel', slug: 'apparel', created_at: daysAgoIso(20), updated_at: daysAgoIso(10) },
        { id: 'cat_accessories', name: 'Accessories', slug: 'accessories', created_at: daysAgoIso(18), updated_at: daysAgoIso(9) },
      ],
      products: [
        { id: 'prd_01', name: 'Linen Overshirt', slug: 'linen-overshirt', category: 'cat_apparel', base_price: 1850, currency: 'TRY', status: 'published', created_at: daysAgoIso(10), updated_at: daysAgoIso(0) },
        { id: 'prd_02', name: 'Heavy Canvas Tote', slug: 'heavy-canvas-tote', category: 'cat_accessories', base_price: 950, currency: 'TRY', status: 'published', created_at: daysAgoIso(8), updated_at: daysAgoIso(1) },
      ],
      variants: [
        { id: 'var_demo_01', product: 'prd_01', sku: 'LIN-BLK-M', color: 'Black', size: 'M', created_at: daysAgoIso(10) },
        { id: 'var_demo_02', product: 'prd_01', sku: 'LIN-BLK-L', color: 'Black', size: 'L', created_at: daysAgoIso(10) },
        { id: 'var_demo_03', product: 'prd_02', sku: 'CAN-SND-L', color: 'Sand', size: 'L', created_at: daysAgoIso(8) },
        { id: 'var_demo_04', product: 'prd_02', sku: 'CAN-OLV-M', color: 'Olive', size: 'M', created_at: daysAgoIso(8) },
      ],
    },
  };
}
