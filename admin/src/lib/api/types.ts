// HydroGo Admin API TypeScript Definitions

export interface ApiResponse<T> {
  data: T;
  /** The API envelope is {data, metadata}; `meta` is the older spelling. */
  metadata?: {
    total?: number;
    limit?: number;
    offset?: number;
    has_more?: boolean;
    [key: string]: unknown;
  };
  meta?: {
    total?: number;
    page?: number;
    per_page?: number;
    [key: string]: unknown;
  };
}

export interface ApiError {
  code: string;
  message: string;
  request_id: string;
  fields?: Record<string, string>;
}

export interface User {
  id: string;
  email: string;
  role: 'admin' | 'editor' | 'author' | 'member' | string;
  active: boolean;
  mfa_enabled?: boolean;
  locale?: string;
}

export interface MeResponse {
  user: User;
  permissions: string[];
  csrf_token: string;
  locales?: string[];
  /** Admin language saved on the server; null until the user chose one. */
  locale?: string | null;
}

export type FieldKind =
  | 'text'
  | 'textarea'
  | 'richtext'
  | 'number'
  | 'boolean'
  | 'date'
  | 'datetime'
  | 'select'
  | 'media'
  | 'attachment'
  | 'relation'
  | 'array'
  | 'lines';

export interface SelectOption {
  label: string;
  value: string | number;
}

export interface FieldRelation {
  collection: string;
  /** "one" or "many", as the server sends it. */
  cardinality?: 'one' | 'many';
  many?: boolean;
  value_field?: string;
}

export interface ActionInput {
  id: string;
  label: string;
  kind: 'text' | 'number' | 'boolean' | 'select' | 'date' | string;
  required?: boolean;
  options?: string[];
  min?: number;
  max?: number;
  max_length?: number;
}

export type ActionStyle = 'default' | 'primary' | 'danger' | string;

export interface ConfirmPrompt {
  enabled: boolean;
  title?: string;
  titles?: Record<string, string>;
  message?: string;
  messages?: Record<string, string>;
  button?: string;
  buttons?: Record<string, string>;
  style?: 'primary' | 'danger' | string;
  require_text?: string;
}

export interface CollectionAction {
  label: string;
  labels?: Record<string, string>;
  href?: string;
  copy_text?: string;
  style?: ActionStyle;
  id?: string;
  scope?: 'record' | 'bulk' | string;
  permission?: string;
  when?: string;
  workflow?: string;
  handler?: string;
  confirm?: ConfirmPrompt;
  inputs?: ActionInput[];
}

export type SemanticFieldFormat = 'email' | 'phone' | 'url' | 'currency' | 'percent' | 'rating';

export interface Field {
  id?: string;
  name?: string;
  label: string;
  /** Translations of label keyed by admin locale; the schema store applies them. */
  labels?: Record<string, string>;
  help?: string;
  helps?: Record<string, string>;
  placeholder?: string;
  placeholders?: Record<string, string>;
  kind: FieldKind;
  widget?: string;
  format?: SemanticFieldFormat;
  currency?: string;
  currency_field?: string;
  required?: boolean;
  unique?: boolean;
  list?: boolean;
  visible_in_list?: boolean;
  searchable?: boolean;
  filterable?: boolean;
  private?: boolean;
  localized?: boolean;
  read_only?: boolean;
  read_only_when?: string;
  read_permission?: string;
  write_permission?: string;
  conditional_field?: string;
  conditional_value?: unknown;
  fields?: Field[];
  min_rows?: number;
  max_rows?: number;
  total_field?: string;
  quantity_field?: string;
  unit_price_field?: string;
  discount_pct_field?: string;
  tax_rate_field?: string;
  withholding_rate_field?: string;
  net_total_field?: string;
  tax_total_field?: string;
  rollup_field?: string;
  net_rollup_field?: string;
  tax_rollup_field?: string;
  withholding_rollup_field?: string;
  options?: (SelectOption | string)[];
  option_labels?: Record<string, Record<string, string>>;
  relation?: FieldRelation;
  default?: unknown;
}

export interface CollectionWorkflow {
  enabled?: boolean;
  drafts?: boolean;
  state_field?: string;
  states: string[];
  initial?: string;
}

export interface CollectionPermissions {
  view?: string;
  create?: string;
  edit?: string;
  delete?: string;
}

export interface CollectionConversion {
  id: string;
  label: string;
  labels?: Record<string, string>;
  style?: ActionStyle;
  confirm?: ConfirmPrompt;
  target: string;
  from_states?: string[];
  permission?: string;
  when?: string;
  single?: boolean;
}

export interface CollectionAmendPolicy {
  cancel_state: string;
  permission?: string;
}

export interface CollectionStateTransition {
  from: string;
  to: string;
  label?: string;
  labels?: Record<string, string>;
  style?: ActionStyle;
  confirm?: ConfirmPrompt;
  permission?: string;
  inputs?: ActionInput[];
}

export interface CollectionFXLock {
  currency_field: string;
  fx_rate_field: string;
  amount_field?: string;
  base_amount_field?: string;
  lock_states?: string[];
}

export interface CollectionStateMachine {
  field: string;
  initial: string;
  transitions: CollectionStateTransition[];
  amend?: CollectionAmendPolicy;
}

export interface ViewTab {
  id: string;
  label: string;
  labels?: Record<string, string>;
  filter: string;
  icon?: string;
  resolved_filter?: string;
}

export interface KanbanView {
  id: string;
  label: string;
  labels?: Record<string, string>;
  field: string;
  title_field?: string;
  card_fields?: string[];
  columns?: string[];
}

export interface CalendarView {
  id?: string;
  label?: string;
  labels?: Record<string, string>;
  starts_at: string;
  ends_at: string;
  resource_field?: string;
  title_field?: string;
  released_states?: string[];
}

export interface CollectionViews {
  tabs?: ViewTab[];
  kanban?: KanbanView;
  calendar?: CalendarView;
}

export interface Collection {
  id: string;
  type?: 'collection' | 'global' | string;
  label: string;
  labels?: Record<string, string>;
  singular?: string;
  plural?: string;
  description?: string;
  descriptions?: Record<string, string>;
  group?: string;
  icon?: string;
  source?: 'content_type' | 'module' | string;
  api_path?: string;
  read_permission?: string;
  write_permission?: string;
  title_field?: string;
  versioned?: boolean;
  revisions?: boolean;
  drafts?: boolean;
  localization?: boolean;
  workflow?: CollectionWorkflow;
  state_machine?: CollectionStateMachine;
  fx_lock?: CollectionFXLock;
  fields: Field[];
  actions?: CollectionAction[];
  bulk_actions?: CollectionAction[];
  conversions?: CollectionConversion[];
  views?: CollectionViews;
  permissions?: CollectionPermissions;
}

export interface AdminSchemaContentType {
  id: string;
  label: string;
  description: string;
  public: boolean;
  drafts: boolean;
  revisions: boolean;
  localization: boolean;
  title_field?: string;
}

export interface AdminSchemaLocales {
  enabled: boolean;
  default: string;
  all: string[];
  /** Project-wide admin panel language set in Site settings (empty = none). */
  admin_default?: string;
}

export interface AdminThemeConfig {
  preset?: 'default' | 'soft-app' | 'minimal-rail' | string;
  sidebar_bg?: string;
  page_bg?: string;
  card_bg?: string;
  radius?: string;
  font_family?: string;
  force_light?: boolean;
  custom_css_url?: string;
}

export interface AdminAppSidebarItem {
  id: string;
  label: string;
  labels?: Record<string, string>;
  path: string;
  icon?: string;
  badge_key?: string;
  order?: number;
}

export interface AdminAppSidebarGroup {
  id: string;
  label: string;
  labels?: Record<string, string>;
  collapsible?: boolean;
  items: AdminAppSidebarItem[];
}

export interface AdminRemoteRoute {
  path: string;
  title?: string;
  entry: string;
}

export interface AdminRemoteWidget {
  id: string;
  slot: 'sidebar-bottom' | 'header-right' | string;
  entry: string;
  order?: number;
}

export interface AdminRemoteExtension {
  id: string;
  name: string;
  routes?: AdminRemoteRoute[];
  widgets?: AdminRemoteWidget[];
}

export interface AdminAppWorkspace {
  id: string;
  label: string;
  labels?: Record<string, string>;
  icon?: string;
  app_mode: boolean;
  default_route?: string;
  hide_quick_create?: boolean;
  show_system: boolean;
  sidebar_groups?: AdminAppSidebarGroup[];
  show_collections?: string[];
}

export interface AdminDashboardSummary {
  id: string;
  title: string;
  titles?: Record<string, string>;
  description?: string;
  descriptions?: Record<string, string>;
  icon?: string;
  path: string;
  widget_count: number;
}

export interface AdminDashboardWidget {
  id: string;
  type: 'kpi' | 'bar' | 'line' | 'donut' | 'table' | string;
  title: string;
  titles?: Record<string, string>;
  span?: number;
  collection: string;
  metric?: 'count' | 'sum' | 'avg' | 'min' | 'max' | string;
  field?: string;
  group_by?: string;
  date_trunc?: string;
  date_field?: string;
  filters?: Record<string, string>;
  format?: 'number' | 'currency' | 'percent' | string;
  currency?: string;
  decimals?: number;
  permission?: string;
  roles?: string[];
  limit?: number;
}

export interface AdminDashboardConfig {
  id: string;
  title: string;
  titles?: Record<string, string>;
  description?: string;
  descriptions?: Record<string, string>;
  icon?: string;
  default_range?: string;
  date_field?: string;
  widgets: AdminDashboardWidget[];
}

export interface AdminAppShell {
  app_mode: boolean;
  default_route?: string;
  hide_quick_create?: boolean;
  show_system: boolean;
  sidebar_groups?: AdminAppSidebarGroup[];
  show_collections?: string[];
  extensions?: AdminRemoteExtension[];
  has_sidebar_data?: boolean;
  workspaces?: AdminAppWorkspace[];
  dashboards?: AdminDashboardSummary[];
}

export interface AdminBadge {
  count: number;
  text?: string;
  tone?: 'neutral' | 'info' | 'warning' | 'danger' | 'success' | string;
}

export interface AdminQueueItem {
  id: string;
  label: string;
  count?: number;
  value_text?: string;
  progress?: number;
  href?: string;
  tone?: 'neutral' | 'info' | 'warning' | 'danger' | 'success' | string;
}

export interface AdminQueueGroup {
  id: string;
  title: string;
  slot?: 'sidebar-bottom' | 'header-right' | string;
  items: AdminQueueItem[];
}

export interface AdminSidebarDataResponse {
  badges?: Record<string, AdminBadge>;
  queues?: AdminQueueGroup[];
}

export interface AdminBranding {
  name: string;
  logo_url: string;
  color: string;
  favicon_url?: string;
  theme?: AdminThemeConfig;
}

export interface AdminSchema {
  version: number;
  resources: Collection[];
  content_types: AdminSchemaContentType[];
  modules: Record<string, boolean>;
  locales: AdminSchemaLocales;
  permissions: string[];
  branding?: AdminBranding;
  app_shell?: AdminAppShell;
  platform?: boolean;
  site_url?: string;
  external_storefront?: boolean;
}

export interface ContentItem {
  id: string;
  status?: 'draft' | 'published' | 'archived' | string;
  created_at?: string;
  updated_at?: string;
  locale?: string;
  [key: string]: unknown;
}

export interface MediaItem {
  id: string;
  name: string;
  path: string;
  size: number;
  content_type: string;
  folder?: string;
  created_at?: string;
}

export interface TenantGovernance {
  tenant_id: string;
  display_name: string;
  subdomain: string;
  custom_domain: string;
  blueprint: string;
  plan: 'starter' | 'pro' | 'vip' | 'custom' | string;
  lifecycle_state: 'provisioning' | 'active' | 'readonly' | 'suspended' | 'archived' | string;
  effective_state: 'provisioning' | 'active' | 'readonly' | 'suspended' | 'archived' | string;
  trial_ends_at?: string;
  subscription_ends_at?: string;
  max_storage_bytes: number;
  max_records: number;
  rate_limit_rps: number;
  max_concurrent_reqs: number;
  max_upload_bytes: number;
  ai_enabled: boolean;
  ai_provider: string;
  ai_model: string;
  has_custom_api_key: boolean;
  ai_monthly_token_limit: number;
  ai_tokens_used: number;
  owner_phone: string;
  notes: string;
  created_at: string;
  updated_at: string;
}

export interface TenantUsage {
  tenant_id: string;
  storage_bytes: number;
  max_storage_bytes: number;
  storage_usage_percent: number;
  total_media_assets: number;
  total_records: number;
  max_records_per_collection: number;
}

export interface WorkspaceSummary {
  governance: TenantGovernance;
  usage: TenantUsage;
  admin_email?: string;
  record_usage_percent: number;
  ai_token_usage_percent: number;
}

export interface OrchestratorTotals {
  total_workspaces: number;
  active_workspaces: number;
  readonly_workspaces: number;
  suspended_workspaces: number;
  archived_workspaces: number;
  total_storage_bytes: number;
  total_records: number;
  total_ai_tokens_used: number;
}

export interface OrchestratorListResponse {
  workspaces: WorkspaceSummary[];
  totals: OrchestratorTotals;
}

export interface CopilotOperation {
  op: 'create' | 'update' | 'delete' | string;
  collection_id: string;
  record_id?: string;
  data?: Record<string, unknown>;
  before_data?: Record<string, unknown>;
  existed?: boolean;
}

export interface CopilotActionLog {
  id: string;
  tenant_id: string;
  prompt: string;
  reply: string;
  provider: string;
  model: string;
  tokens_used: number;
  operations: CopilotOperation[];
  undone: boolean;
  prompt_id?: string;
  prompt_version?: string;
  prompt_hash?: string;
  created_at: string;
  undone_at?: string;
}

export interface SitePlan {
  brief: string;
  theme: {
    preset: string;
    font_preset: string;
    bg_color?: string;
    text_color?: string;
    accent_color?: string;
    border_radius?: string;
  };
  layout: Array<{ type: string; props?: Record<string, unknown> }>;
  store_settings: Record<string, unknown>;
  products: Array<{
    title: string;
    slug: string;
    price: number;
    description?: string;
    badge?: string;
    image_url?: string;
  }>;
  prompt_id?: string;
  prompt_version?: string;
  prompt_hash?: string;
}

export interface SuperadminMetrics {
  total_stores: number;
  active_stores: number;
  demo_stores: number;
  suspended_stores: number;
  total_orders: number;
  ram_alloc_bytes: number;
  ram_sys_bytes: number;
  uptime_seconds: number;
  base_domain: string;
  console_host: string;
  server_public_ip: string;
  cloudflare_wildcard_status: string;
  cloudflare_status_message: string;
  credits_remaining?: number;
  credits_total?: number;
  credits_used?: number;
  onboard_invite_code?: string;
  onboard_enabled?: boolean;
}

export interface PlatformCredits {
  account_id: string;
  total_credits: number;
  used_credits: number;
  remaining_credits: number;
  plan: string;
}

export interface SuperadminWorkspace {
  tenant_id: string;
  slug: string;
  name: string;
  live_url: string;
  subdomain: string;
  custom_domain: string;
  dns_verified: boolean;
  status: 'DEMO' | 'ACTIVE' | 'SUSPENDED' | string;
  plan: string;
  owner_phone: string;
  order_count: number;
  created_at: string;
  expires_at?: string;
}

// SaaS subscription and billing types
export interface BillingPlan {
  id: string;
  name: string;
  code: string;
  description: string;
  price_cents: number;
  currency: string;
  billing_interval: 'month' | 'year';
  interval_count: number;
  trial_days: number;
  features: string[];
  active: boolean;
}

export interface BillingOrder {
  id: string;
  user_id: string;
  plan_id: string;
  order_number: string;
  status: 'pending' | 'completed' | 'failed' | 'cancelled';
  amount_cents: number;
  currency: string;
  billing_interval: string;
  idempotency_key?: string;
  notes?: string;
  created_at: string;
}

export interface BillingPayment {
  id: string;
  order_id: string;
  user_id: string;
  payment_provider: string;
  provider_payment_id?: string;
  amount_cents: number;
  currency: string;
  status: 'pending' | 'success' | 'failed';
  error_message?: string;
  paid_at?: string;
  created_at: string;
}

export interface BillingSubscription {
  id: string;
  user_id: string;
  plan_id: string;
  status: 'pending' | 'active' | 'past_due' | 'cancelled' | 'expired';
  current_period_start: string;
  current_period_end: string;
  cancel_at_period_end: boolean;
  cancelled_at?: string;
  plan?: BillingPlan;
  days_remaining: number;
  is_active: boolean;
}

export interface BillingOrderWithPayment {
  order: BillingOrder;
  plan?: BillingPlan;
  payments: BillingPayment[];
}

export interface ShopierFormOutput {
  action_url: string;
  method: string;
  fields: Record<string, string>;
}

export interface BillingCheckoutResponse {
  order: BillingOrder;
  payment: BillingPayment;
  shopier_form: ShopierFormOutput;
}

export interface RefundRequired {
  id: string;
  order_id: string;
  provider: string;
  amount_cents: number;
  currency: string;
  reason: string;
  created_at: string;
  resolved_at?: string | null;
  resolved_note?: string;
}

export interface DiscountCode {
  id: string;
  code: string;
  kind: 'percent' | 'fixed';
  value: number;
  min_subtotal_cents: number;
  max_redemptions: number;
  redeemed_count: number;
  active: boolean;
  starts_at: string;
  ends_at: string;
}

export interface RefundsRequiredCount {
  count: number;
}

export interface WorkflowTrigger {
  event?: string;
  cron?: string;
  manual?: boolean;
}

export interface WorkflowRetryPolicy {
  max_attempts?: number;
  backoff?: string;
}

export interface WorkflowStepUI {
  x: number;
  y: number;
}

export interface WorkflowStepDef {
  id: string;
  label?: string;
  action: string;
  when?: string;
  next?: string;
  on_true?: string;
  on_false?: string;
  ui?: WorkflowStepUI;
  duration?: string;
  url?: string;
  method?: string;
  headers?: Record<string, string>;
  body?: Record<string, unknown>;
  allow_internal?: boolean;
  to?: string;
  subject?: string;
  text?: string;
  collection?: string;
  record_id?: string;
  data?: Record<string, unknown>;
  handler?: string;
  input?: Record<string, unknown>;
  approver_roles?: string[];
  approver_permissions?: string[];
  approver_users?: string[];
  min_approvals?: number;
  timeout?: string;
  on_timeout?: string;
  escalate_roles?: string[];
  title_template?: string;
  summary_fields?: string[];
  require_comment_on_reject?: boolean;
  retry?: WorkflowRetryPolicy;
}

export interface WorkflowValidationIssue {
  step_id?: string;
  field?: string;
  code: string;
  message: string;
}

export interface WorkflowDefinition {
  id: string;
  name?: string;
  description?: string;
  enabled?: boolean;
  source?: 'yaml' | 'db';
  read_only?: boolean;
  trigger: WorkflowTrigger;
  steps: WorkflowStepDef[];
  draft_version?: number;
  published_version?: number;
  has_unpublished_changes?: boolean;
  issues?: WorkflowValidationIssue[];
  issues_count?: number;
  updated_at?: string | null;
  published_at?: string | null;
}

export interface WorkflowVersion {
  id: string;
  workflow_id: string;
  version: number;
  definition: WorkflowDefinition;
  published_by?: string;
  created_at: string;
}

export interface WorkflowDetail {
  workflow: WorkflowDefinition;
  draft: WorkflowDefinition;
  published?: WorkflowDefinition | null;
  versions: WorkflowVersion[];
  issues: WorkflowValidationIssue[];
  yaml: string;
  has_unpublished_changes: boolean;
}

export type WorkflowStatus =
  | 'pending'
  | 'running'
  | 'waiting'
  | 'waiting_approval'
  | 'skipped'
  | 'completed'
  | 'failed'
  | 'cancelled'
  | string;

export type WorkflowApprovalStatus = 'pending' | 'approved' | 'rejected' | 'expired' | string;

export interface WorkflowApprovalDecision {
  id: string;
  tenant_id?: string;
  approval_id: string;
  user_id: string;
  decision: 'approve' | 'reject' | string;
  comment?: string;
  created_at: string;
}

export interface WorkflowApproval {
  id: string;
  tenant_id?: string;
  run_id: string;
  workflow_id: string;
  step_index: number;
  step_id: string;
  title: string;
  summary?: Record<string, unknown>;
  approver_roles?: string[];
  approver_permissions?: string[];
  approver_users?: string[];
  min_approvals: number;
  approved_count: number;
  status: WorkflowApprovalStatus;
  require_comment_on_reject: boolean;
  on_timeout?: string;
  escalate_roles?: string[];
  decided_by?: string;
  decided_at?: string | null;
  comment?: string;
  expires_at?: string | null;
  version: number;
  created_at: string;
  updated_at: string;
  can_decide?: boolean;
  decisions?: WorkflowApprovalDecision[];
}

export interface WorkflowRun {
  id: string;
  tenant_id?: string;
  workflow_id: string;
  trigger_topic?: string;
  trigger_event_id?: string;
  status: WorkflowStatus;
  payload_json: string;
  state_json: string;
  current_step_index: number;
  current_step_id?: string;
  attempts: number;
  next_run_at: string;
  lease_owner?: string;
  lease_until?: string | null;
  last_error?: string;
  created_at: string;
  updated_at: string;
  completed_at?: string | null;
}

export interface WorkflowStepExecution {
  id: string;
  tenant_id?: string;
  run_id: string;
  step_index: number;
  step_id: string;
  action: string;
  status: WorkflowStatus;
  attempt: number;
  output_json: string;
  last_error?: string;
  started_at: string;
  finished_at?: string | null;
}

export interface WorkflowRunDetail {
  run: WorkflowRun;
  steps: WorkflowStepExecution[];
}

export interface AIAccessTool {
  name: string;
  description: string;
  category: string;
  mutating: boolean;
}

export interface AIAccessToken {
  id: string;
  name: string;
  kind: 'api_key' | 'personal' | string;
  prefix: string;
  scopes: string[];
  created_at: string;
  last_used_at?: string;
  expires_at?: string;
}

export interface AIAccessAuditEntry {
  id: string;
  at: string;
  actor: string;
  action: string;
  resource: string;
  target: string;
  request_id?: string;
}

export interface AIAccessOverview {
  endpoint_url: string;
  protocol_version: string;
  auth_required: boolean;
  client_configs: Record<string, string>;
  tools: AIAccessTool[];
  tokens: AIAccessToken[];
  audit_entries: AIAccessAuditEntry[];
}

export type LedgerAccountType = 'asset' | 'liability' | 'equity' | 'revenue' | 'expense' | string;

export interface LedgerAccount {
  id: string;
  tenant_id?: string;
  code: string;
  name: string;
  type: LedgerAccountType;
  currency: string;
  entity_type?: string;
  entity_id?: string;
  active: boolean;
  created_at: string;
  updated_at: string;
}

export interface LedgerAccountSummary extends LedgerAccount {
  debit_total_minor: number;
  credit_total_minor: number;
  balance_minor: number;
}

export interface LedgerJournalLine {
  id: string;
  journal_id: string;
  account_id: string;
  debit_minor: number;
  credit_minor: number;
  memo?: string;
  created_at: string;
}

export interface LedgerJournal {
  id: string;
  tenant_id?: string;
  posted_at: string;
  reference_type?: string;
  reference_id?: string;
  memo: string;
  reversed_by?: string;
  reverses_id?: string;
  created_by?: string;
  created_at: string;
  lines?: LedgerJournalLine[];
}

export interface LedgerStatementEntry {
  line_id: string;
  journal_id: string;
  posted_at: string;
  reference_type?: string;
  reference_id?: string;
  journal_memo: string;
  line_memo?: string;
  reversed_by?: string;
  reverses_id?: string;
  debit_minor: number;
  credit_minor: number;
  balance_after_minor: number;
}

export interface LedgerStatementPage {
  account: LedgerAccount;
  opening_balance_minor: number;
  entries: LedgerStatementEntry[];
  total_count: number;
  limit: number;
  offset: number;
  has_more: boolean;
}

export interface LedgerDailyReconciliation {
  account: LedgerAccount;
  date: string;
  opening_balance_minor: number;
  day_debit_minor: number;
  day_credit_minor: number;
  closing_balance_minor: number;
  journal_count: number;
}


