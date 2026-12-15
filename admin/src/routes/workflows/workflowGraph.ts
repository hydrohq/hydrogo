import type {
  WorkflowDefinition,
  WorkflowStepDef,
  WorkflowTrigger,
  WorkflowValidationIssue,
} from '$lib/api/types';

export const NODE_WIDTH = 240;
export const NODE_HEIGHT = 82;
export const TRIGGER_X = 36;
export const TRIGGER_Y = 72;
export const TERMINAL_EDGE = '__end__';

export const KNOWN_EVENT_TOPICS = new Set([
  'page.created',
  'page.updated',
  'page.published',
  'news.created',
  'news.updated',
  'news.scheduled',
  'news.published',
  'news.retracted',
  'order.created',
  'order.paid',
  'order.fulfilled',
  'order.delivered',
  'order.invoiced',
  'order.refunded',
  'content.created',
  'content.updated',
  'content.deleted',
  'tenant.provisioned',
  'user.invited',
  'member.registered',
]);

const STEP_ID_RE = /^[a-z][a-z0-9_-]{0,62}$/;
const KNOWN_ACTIONS = new Set([
  'if_else',
  'filter',
  'delay',
  'mail.send',
  'record.create',
  'record.update',
  'http.request',
  'http.post',
  'http.get',
  'approval',
  'go.handler',
]);

export interface StepCatalogItem {
  action: string;
  label: string;
  labelTr: string;
  category: 'logic' | 'records' | 'messaging' | 'approvals' | 'integrations';
  description: string;
  descriptionTr: string;
  badgeText: string;
  accentClass: string;
  defaults: Partial<WorkflowStepDef>;
}

export const STEP_CATALOG: StepCatalogItem[] = [
  {
    action: 'if_else',
    label: 'If / else',
    labelTr: 'Eğer / değilse',
    category: 'logic',
    description: 'Split flow into Yes and No branches using a condition.',
    descriptionTr: 'Koşula göre akışı Evet ve Hayır dallarına ayırır.',
    badgeText: 'IF',
    accentClass: 'text-amber-500 bg-amber-500/10 border-amber-500/30',
    defaults: { label: 'If / else', when: 'event.amount >= 500' },
  },
  {
    action: 'filter',
    label: 'Filter',
    labelTr: 'Filtre',
    category: 'logic',
    description: 'Continue only when a condition matches; otherwise stop cleanly.',
    descriptionTr: 'Koşul sağlanırsa devam eder, sağlanmazsa akışı temizce durdurur.',
    badgeText: 'FL',
    accentClass: 'text-violet-500 bg-violet-500/10 border-violet-500/30',
    defaults: { label: 'Filter', when: 'event.status == "active"' },
  },
  {
    action: 'delay',
    label: 'Wait / Delay',
    labelTr: 'Beklet',
    category: 'logic',
    description: 'Pause execution durably before running the next step.',
    descriptionTr: 'Sonraki adıma geçmeden önce akışı kalıcı olarak bekletir.',
    badgeText: 'TM',
    accentClass: 'text-sky-500 bg-sky-500/10 border-sky-500/30',
    defaults: { label: 'Wait', duration: '15m' },
  },
  {
    action: 'mail.send',
    label: 'Send email',
    labelTr: 'E-posta gönder',
    category: 'messaging',
    description: 'Send a templated email using event or prior step variables.',
    descriptionTr: 'Olay veya önceki adım değişkenleriyle e-posta gönderir.',
    badgeText: 'EM',
    accentClass: 'text-blue-500 bg-blue-500/10 border-blue-500/30',
    defaults: { label: 'Send email', to: '{{event.email}}', subject: 'Follow-up update', text: 'Hello {{event.name}}' },
  },
  {
    action: 'record.create',
    label: 'Create record',
    labelTr: 'Kayıt oluştur',
    category: 'records',
    description: 'Insert a new item in a HydroGo collection.',
    descriptionTr: 'Bir HydroGo koleksiyonunda yeni kayıt oluşturur.',
    badgeText: '+R',
    accentClass: 'text-emerald-500 bg-emerald-500/10 border-emerald-500/30',
    defaults: { label: 'Create record', collection: '', data: { title: '{{event.title}}' } },
  },
  {
    action: 'record.update',
    label: 'Update record',
    labelTr: 'Kayıt güncelle',
    category: 'records',
    description: 'Update an existing collection record by ID.',
    descriptionTr: 'Belirtilen ID ile mevcut koleksiyon kaydını günceller.',
    badgeText: 'UR',
    accentClass: 'text-emerald-500 bg-emerald-500/10 border-emerald-500/30',
    defaults: { label: 'Update record', collection: '', record_id: '{{event.id}}', data: { status: 'updated' } },
  },
  {
    action: 'approval',
    label: 'Human approval',
    labelTr: 'İnsan onayı',
    category: 'approvals',
    description: 'Suspend workflow until an eligible staff member approves.',
    descriptionTr: 'Yetkili personel onaylayana kadar akışı duraklatır.',
    badgeText: 'AP',
    accentClass: 'text-orange-500 bg-orange-500/10 border-orange-500/30',
    defaults: {
      label: 'Request approval',
      approver_roles: ['admin'],
      min_approvals: 1,
      title_template: 'Review request',
    },
  },
  {
    action: 'http.request',
    label: 'HTTP webhook',
    labelTr: 'HTTP webhook',
    category: 'integrations',
    description: 'Call an external SSRF-guarded HTTP endpoint.',
    descriptionTr: 'Harici bir HTTP uç noktasına güvenli istek atar.',
    badgeText: 'HT',
    accentClass: 'text-cyan-500 bg-cyan-500/10 border-cyan-500/30',
    defaults: { label: 'HTTP request', url: 'https://example.com/webhook', method: 'POST' },
  },
  {
    action: 'go.handler',
    label: 'Go extension action',
    labelTr: 'Go eklenti aksiyonu',
    category: 'integrations',
    description: 'Invoke a compiled Go handler registered on hydrogo.App.',
    descriptionTr: 'hydrogo.App üzerinde kayıtlı bir Go işleyicisini çalıştırır.',
    badgeText: 'GO',
    accentClass: 'text-indigo-500 bg-indigo-500/10 border-indigo-500/30',
    defaults: { label: 'Run Go handler', handler: '' },
  },
];

export interface WorkflowTemplatePreset {
  id: string;
  name: string;
  nameTr: string;
  description: string;
  descriptionTr: string;
  definition: Omit<WorkflowDefinition, 'id' | 'name' | 'description'>;
}

export const WORKFLOW_TEMPLATES: WorkflowTemplatePreset[] = [
  {
    id: 'chase_quiet_leads',
    name: 'Chase leads that go quiet',
    nameTr: 'Sessizleşen talepleri takip et',
    description: 'Branch high-value deals to task creation and route smaller deals to follow-up.',
    descriptionTr: 'Yüksek tutarlı kayıtları görev açmaya, küçük kayıtları takip e-postasına yönlendirir.',
    definition: {
      trigger: { manual: true, event: 'content.updated' },
      steps: [
        {
          id: 'check_value',
          label: 'Value > 20,000',
          action: 'if_else',
          when: 'event.amount >= 20000',
          on_true: 'create_vip_task',
          on_false: 'send_followup',
          ui: { x: 36, y: 244 },
        },
        {
          id: 'send_followup',
          label: 'Send email',
          action: 'mail.send',
          to: '{{event.email}}',
          subject: 'Next steps for {{event.company}}',
          text: 'Checking in on your inquiry.',
          next: 'contact_filter',
          ui: { x: 320, y: 120 },
        },
        {
          id: 'create_vip_task',
          label: 'Create task',
          action: 'record.create',
          collection: '',
          data: { title: 'Call {{event.company}} lead' },
          next: 'contact_filter',
          ui: { x: 320, y: 316 },
        },
        {
          id: 'contact_filter',
          label: 'Require email',
          action: 'filter',
          when: 'event.email != ""',
          ui: { x: 604, y: 218 },
        },
      ],
    },
  },
  {
    id: 'approval_escalation',
    name: 'High-value approval gate',
    nameTr: 'Yüksek tutarlı onay kapısı',
    description: 'Require manager approval before creating a confirmed settlement record.',
    descriptionTr: 'Onay gerektiren işlemlerde yönetici onayı sonrası kayıt oluşturur.',
    definition: {
      trigger: { manual: true, event: 'order.paid' },
      steps: [
        {
          id: 'value_gate',
          label: 'Filter >= 1,000',
          action: 'filter',
          when: 'event.total >= 1000',
          next: 'finance_approval',
          ui: { x: 36, y: 244 },
        },
        {
          id: 'finance_approval',
          label: 'Finance sign-off',
          action: 'approval',
          approver_roles: ['admin'],
          min_approvals: 1,
          title_template: 'Approve order {{event.id}}',
          next: 'notify_ops',
          ui: { x: 320, y: 244 },
        },
        {
          id: 'notify_ops',
          label: 'Notify operations',
          action: 'mail.send',
          to: 'ops@example.com',
          subject: 'Approved order {{event.id}}',
          text: 'Proceeding with fulfillment.',
          ui: { x: 604, y: 244 },
        },
      ],
    },
  },
];

export function getActionMeta(action: string): StepCatalogItem {
  const normalized = action === 'http.post' || action === 'http.get' ? 'http.request' : action;
  return (
    STEP_CATALOG.find((item) => item.action === normalized) ?? {
      action,
      label: action,
      labelTr: action,
      category: 'integrations',
      description: action,
      descriptionTr: action,
      badgeText: action.slice(0, 2).toUpperCase() || 'ST',
      accentClass: 'text-muted-foreground bg-muted border-border',
      defaults: {},
    }
  );
}

export function stepTitle(step: WorkflowStepDef, locale: string): string {
  if (step.label && step.label.trim()) return step.label.trim();
  const meta = getActionMeta(step.action);
  return locale === 'tr' ? meta.labelTr : meta.label;
}

export function stepSummary(step: WorkflowStepDef): string {
  switch (step.action) {
    case 'if_else':
    case 'filter':
      return step.when?.trim() || 'Add a condition...';
    case 'delay':
      return step.duration?.trim() ? `Wait ${step.duration.trim()}` : 'Set duration...';
    case 'mail.send':
      return step.subject?.trim() || step.to?.trim() || 'Configure email...';
    case 'record.create':
      return step.collection?.trim() ? `In ${step.collection}` : 'Choose collection...';
    case 'record.update':
      return step.collection?.trim() ? `Update ${step.collection}` : 'Choose collection...';
    case 'approval':
      return step.title_template?.trim() || 'Configure approvers...';
    case 'http.request':
    case 'http.post':
    case 'http.get':
      return step.url?.trim() || 'Set webhook URL...';
    case 'go.handler':
      return step.handler?.trim() || 'Set Go handler...';
    default:
      return step.id;
  }
}

export function triggerSummary(trigger: WorkflowTrigger): string {
  const parts: string[] = [];
  if (trigger.event?.trim()) parts.push(trigger.event.trim());
  if (trigger.cron?.trim()) parts.push(`cron: ${trigger.cron.trim()}`);
  if (trigger.manual) parts.push('manual');
  return parts.join(' · ') || 'No trigger selected';
}

export function isGraphDefinition(steps: WorkflowStepDef[]): boolean {
  return steps.some(
    (s) =>
      Boolean(s.next?.trim()) ||
      Boolean(s.on_true?.trim()) ||
      Boolean(s.on_false?.trim()) ||
      s.action === 'if_else',
  );
}

export function validateWorkflowGraph(def: WorkflowDefinition): WorkflowValidationIssue[] {
  const issues: WorkflowValidationIssue[] = [];
  if (!STEP_ID_RE.test((def.id || '').trim())) {
    issues.push({ field: 'id', code: 'invalid_id', message: 'Workflow ID must match ^[a-z][a-z0-9_-]{0,62}$' });
  }
  const evTopic = (def.trigger?.event || '').trim();
  const hasTrigger = Boolean(evTopic || def.trigger?.cron?.trim() || def.trigger?.manual);
  if (!hasTrigger) {
    issues.push({ field: 'trigger', code: 'required', message: 'Select at least one trigger (event, cron, or manual)' });
  }
  if (evTopic && !KNOWN_EVENT_TOPICS.has(evTopic)) {
    issues.push({ field: 'trigger.event', code: 'unknown_event', message: `Unknown trigger event "${evTopic}"` });
  }
  if (!def.steps || def.steps.length === 0) {
    issues.push({ field: 'steps', code: 'step_count', message: 'Add at least 1 workflow step' });
    return issues;
  }

  const indexMap = new Map<string, number>();
  def.steps.forEach((s, idx) => {
    const sid = (s.id || '').trim();
    if (!STEP_ID_RE.test(sid)) {
      issues.push({ step_id: s.id, field: 'id', code: 'invalid_step_id', message: `Step ${idx + 1} ID is invalid` });
      return;
    }
    if (indexMap.has(sid)) {
      issues.push({ step_id: sid, field: 'id', code: 'duplicate_step_id', message: `Duplicate step ID "${sid}"` });
      return;
    }
    indexMap.set(sid, idx);
  });

  for (const s of def.steps) {
    const sid = (s.id || '').trim();
    if (!KNOWN_ACTIONS.has(s.action)) {
      issues.push({ step_id: sid, field: 'action', code: 'unknown_action', message: `Unknown action "${s.action}"` });
    }
    if (s.action === 'delay' && !(s.duration || '').trim()) {
      issues.push({ step_id: sid, field: 'duration', code: 'invalid_duration', message: 'Duration is required (e.g. 15m)' });
    }
    if (s.action === 'mail.send') {
      if (!(s.to || '').trim()) issues.push({ step_id: sid, field: 'to', code: 'required', message: 'Recipient email is required' });
      if (!(s.subject || '').trim()) issues.push({ step_id: sid, field: 'subject', code: 'required', message: 'Subject is required' });
    }
    if (s.action === 'record.create' && !(s.collection || '').trim()) {
      issues.push({ step_id: sid, field: 'collection', code: 'required', message: 'Collection is required' });
    }
    if (s.action === 'record.update') {
      if (!(s.collection || '').trim()) issues.push({ step_id: sid, field: 'collection', code: 'required', message: 'Collection is required' });
      if (!(s.record_id || '').trim()) issues.push({ step_id: sid, field: 'record_id', code: 'required', message: 'Record ID expression is required' });
    }
    if ((s.action === 'http.request' || s.action === 'http.post' || s.action === 'http.get') && !(s.url || '').trim()) {
      issues.push({ step_id: sid, field: 'url', code: 'required', message: 'URL is required' });
    }
    if (s.action === 'go.handler' && !(s.handler || '').trim()) {
      issues.push({ step_id: sid, field: 'handler', code: 'required', message: 'Handler name is required' });
    }
    if (s.action === 'approval') {
      const hasSel =
        (s.approver_roles?.length ?? 0) > 0 ||
        (s.approver_permissions?.length ?? 0) > 0 ||
        (s.approver_users?.length ?? 0) > 0;
      if (!hasSel) {
        issues.push({ step_id: sid, field: 'approver_roles', code: 'required', message: 'Select at least one approver role or user' });
      }
    }
    if (s.action === 'if_else') {
      if (!(s.when || '').trim()) issues.push({ step_id: sid, field: 'when', code: 'required', message: 'Condition is required' });
      if (!(s.on_true || '').trim() && !(s.on_false || '').trim()) {
        issues.push({ step_id: sid, field: 'on_true', code: 'required', message: 'Connect at least one Yes or No branch' });
      }
    }
    if (s.action === 'filter' && !(s.when || '').trim()) {
      issues.push({ step_id: sid, field: 'when', code: 'required', message: 'Filter condition is required' });
    }

    for (const [field, target] of [
      ['next', s.next],
      ['on_true', s.on_true],
      ['on_false', s.on_false],
    ] as const) {
      const t = (target || '').trim();
      if (!t || t === TERMINAL_EDGE) continue;
      if (t === sid) {
        issues.push({ step_id: sid, field, code: 'self_loop', message: `${field} cannot target itself` });
      } else if (!indexMap.has(t)) {
        issues.push({ step_id: sid, field, code: 'unknown_target', message: `${field} targets missing step "${t}"` });
      }
    }
  }

  // Cycle check via 3-color DFS when graph edges exist.
  if (isGraphDefinition(def.steps)) {
    const color = new Array<number>(def.steps.length).fill(0);
    const dfs = (idx: number): boolean => {
      color[idx] = 1;
      const cur = def.steps[idx];
      const outs = cur.action === 'if_else' ? [cur.on_true, cur.on_false] : [cur.next];
      for (const raw of outs) {
        const t = (raw || '').trim();
        if (!t || t === TERMINAL_EDGE) continue;
        const nextIdx = indexMap.get(t);
        if (nextIdx === undefined) continue;
        if (color[nextIdx] === 1) {
          issues.push({ step_id: cur.id, field: cur.action === 'if_else' ? 'on_true' : 'next', code: 'cycle', message: 'Workflow graph contains a cycle' });
          return true;
        }
        if (color[nextIdx] === 0 && dfs(nextIdx)) return true;
      }
      color[idx] = 2;
      return false;
    };
    for (let i = 0; i < def.steps.length; i += 1) {
      if (color[i] === 0 && dfs(i)) break;
    }
  }

  return issues;
}

export function tidyWorkflowLayout(steps: WorkflowStepDef[]): WorkflowStepDef[] {
  if (steps.length === 0) return steps;
  const graphMode = isGraphDefinition(steps);
  const indexMap = new Map<string, number>();
  steps.forEach((s, i) => indexMap.set(s.id, i));

  const depths = new Array<number>(steps.length).fill(0);
  if (!graphMode) {
    return steps.map((s, idx) => ({
      ...s,
      ui: {
        x: TRIGGER_X + (idx % 2) * 320,
        y: TRIGGER_Y + 150 + Math.floor(idx / 2) * 140,
      },
    }));
  }

  // Assign topological levels from node 0 for neat horizontal DAG columns.
  const queue: number[] = [0];
  const seen = new Set<number>([0]);
  while (queue.length > 0) {
    const idx = queue.shift()!;
    const step = steps[idx];
    const outs = step.action === 'if_else' ? [step.on_false, step.on_true] : [step.next];
    for (const raw of outs) {
      const t = (raw || '').trim();
      if (!t || t === TERMINAL_EDGE) continue;
      const nextIdx = indexMap.get(t);
      if (nextIdx === undefined) continue;
      if (depths[nextIdx] < depths[idx] + 1 && depths[idx] < steps.length) {
        depths[nextIdx] = depths[idx] + 1;
      }
      if (!seen.has(nextIdx)) {
        seen.add(nextIdx);
        queue.push(nextIdx);
      }
    }
  }

  const buckets = new Map<number, number[]>();
  depths.forEach((d, idx) => {
    const arr = buckets.get(d) ?? [];
    arr.push(idx);
    buckets.set(d, arr);
  });

  return steps.map((s, idx) => {
    const d = depths[idx];
    const lane = buckets.get(d) ?? [idx];
    const pos = lane.indexOf(idx);
    const totalH = (lane.length - 1) * 164;
    const baseY = 236 - totalH / 2 + pos * 164;
    return {
      ...s,
      ui: {
        x: TRIGGER_X + d * 284,
        y: Math.max(56, Math.round(baseY)),
      },
    };
  });
}

export interface CanvasEdge {
  id: string;
  fromType: 'trigger' | 'step';
  fromStepId?: string;
  edgeKind: 'start' | 'next' | 'on_true' | 'on_false';
  toStepId: string;
  label?: string;
  path: string;
  midX: number;
  midY: number;
  labelX: number;
  labelY: number;
}

export function buildOrthogonalPath(x1: number, y1: number, x2: number, y2: number): string {
  const dx = x2 - x1;
  const dy = y2 - y1;
  if (Math.abs(dy) < 4) {
    return `M ${x1} ${y1} L ${x2} ${y2}`;
  }
  const midX = x1 + Math.max(36, dx / 2);
  const r = Math.min(10, Math.abs(dy) / 2, Math.max(4, Math.abs(dx) / 4));
  const signY = dy > 0 ? 1 : -1;
  if (dx >= 24) {
    return [
      `M ${x1} ${y1}`,
      `L ${midX - r} ${y1}`,
      `Q ${midX} ${y1} ${midX} ${y1 + signY * r}`,
      `L ${midX} ${y2 - signY * r}`,
      `Q ${midX} ${y2} ${midX + r} ${y2}`,
      `L ${x2} ${y2}`,
    ].join(' ');
  }
  // Step below or backward fallback using smooth vertical S-bend.
  const dropY = y1 + (y2 > y1 ? Math.max(24, dy / 2) : -32);
  return `M ${x1} ${y1} L ${x1} ${dropY} L ${x2} ${dropY} L ${x2} ${y2}`;
}

export function computeCanvasEdges(steps: WorkflowStepDef[]): CanvasEdge[] {
  if (steps.length === 0) return [];
  const laid = steps.map((s, idx) => ({
    step: s,
    x: s.ui?.x ?? TRIGGER_X + idx * 320,
    y: s.ui?.y ?? TRIGGER_Y + 152,
  }));
  const byId = new Map(laid.map((n) => [n.step.id, n]));
  const edges: CanvasEdge[] = [];

  // Trigger -> steps[0]
  const first = laid[0];
  const tx1 = TRIGGER_X + Math.round(NODE_WIDTH / 2);
  const ty1 = TRIGGER_Y + NODE_HEIGHT;
  const fx2 = first.x + Math.round(NODE_WIDTH / 2);
  const fy2 = first.y;
  edges.push({
    id: 'trigger->0',
    fromType: 'trigger',
    edgeKind: 'start',
    toStepId: first.step.id,
    path: `M ${tx1} ${ty1} L ${tx1} ${(ty1 + fy2) / 2} L ${fx2} ${(ty1 + fy2) / 2} L ${fx2} ${fy2}`,
    midX: (tx1 + fx2) / 2,
    midY: (ty1 + fy2) / 2,
    labelX: tx1,
    labelY: ty1 + 16,
  });

  const graphMode = isGraphDefinition(steps);
  laid.forEach((src, idx) => {
    const s = src.step;
    const x1 = src.x + NODE_WIDTH;
    const addEdge = (kind: 'next' | 'on_true' | 'on_false', targetId: string, yOffset: number, label?: string) => {
      const t = (targetId || '').trim();
      if (!t || t === TERMINAL_EDGE) return;
      const dst = byId.get(t);
      if (!dst) return;
      const y1 = src.y + yOffset;
      const x2 = dst.x;
      const y2 = dst.y + Math.round(NODE_HEIGHT / 2);
      edges.push({
        id: `${s.id}:${kind}->${t}`,
        fromType: 'step',
        fromStepId: s.id,
        edgeKind: kind,
        toStepId: t,
        label,
        path: buildOrthogonalPath(x1, y1, x2, y2),
        midX: x1 + (x2 - x1) / 2,
        midY: y1 + (y2 - y1) / 2,
        labelX: x1 + 26,
        labelY: y1 - 8,
      });
    };

    if (s.action === 'if_else') {
      if (s.on_false?.trim()) addEdge('on_false', s.on_false, Math.round(NODE_HEIGHT * 0.34), 'No');
      if (s.on_true?.trim()) addEdge('on_true', s.on_true, Math.round(NODE_HEIGHT * 0.68), 'Yes');
    } else if (s.next?.trim()) {
      addEdge('next', s.next, Math.round(NODE_HEIGHT / 2));
    } else if (!graphMode && idx + 1 < laid.length) {
      addEdge('next', laid[idx + 1].step.id, Math.round(NODE_HEIGHT / 2));
    }
  });

  return edges;
}

export function nextUniqueStepId(steps: WorkflowStepDef[], baseAction: string): string {
  const prefix = baseAction.replace(/[^a-z0-9_]/gi, '_').toLowerCase() || 'step';
  const existing = new Set(steps.map((s) => s.id));
  let idx = steps.length + 1;
  while (existing.has(`${prefix}_${idx}`)) {
    idx += 1;
  }
  return `${prefix}_${idx}`;
}
