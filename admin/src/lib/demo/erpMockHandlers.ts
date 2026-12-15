import type { DemoState } from './seedData';

export interface DemoHandlerHelpers {
  save: (state: DemoState) => void;
  audit: (state: DemoState, action: string, target: string, method: string) => void;
  newId: (prefix: string) => string;
}

export interface DemoHandlerResult {
  handled: boolean;
  response?: unknown;
}

function notFound(label: string): Error {
  const err: Error & { status?: number } = new Error(`${label} not found`);
  err.status = 404;
  return err;
}

function parseCents(raw: unknown): number {
  const n = Number(raw ?? 0);
  return Number.isFinite(n) ? Math.round(n * 100) : 0;
}

function formatCents(cents: number): string {
  return (cents / 100).toFixed(2);
}

function computeAggregate(
  records: Array<Record<string, any>>,
  params: URLSearchParams,
): { total: Record<string, any>; groups?: Array<Record<string, any>> } {
  const metricsRaw = (params.get('metrics') || 'count').split(',').map((s) => s.trim()).filter(Boolean);
  const groupBy = params.get('group_by') || '';
  const dateTrunc = params.get('date_trunc') || '';

  const summarize = (rows: Array<Record<string, any>>) => {
    const out: Record<string, any> = { count: rows.length, sums: {} as Record<string, string> };
    for (const metric of metricsRaw) {
      if (metric.startsWith('sum:')) {
        const field = metric.slice(4);
        const totalCents = rows.reduce((acc, row) => acc + parseCents(row[field]), 0);
        out.sums[field] = formatCents(totalCents);
      }
    }
    return out;
  };

  const total = summarize(records);
  if (!groupBy) {
    return { total };
  }

  const buckets = new Map<string, Array<Record<string, any>>>();
  for (const row of records) {
    let key = String(row[groupBy] ?? '—');
    if (dateTrunc === 'day' && key.length >= 10) {
      key = key.slice(0, 10);
    }
    const list = buckets.get(key) ?? [];
    list.push(row);
    buckets.set(key, list);
  }

  const groups = Array.from(buckets.entries())
    .sort((a, b) => a[0].localeCompare(b[0]))
    .map(([key, rows]) => ({ key, ...summarize(rows) }));

  return { total, groups };
}

function handleWorkflowsAndApprovals(
  state: DemoState,
  path: string,
  method: string,
  params: URLSearchParams,
  payload: any,
  h: DemoHandlerHelpers,
): DemoHandlerResult {
  if (path === '/api/v1/admin/approvals/count') {
    const count = state.approvals.filter((a) => a.status === 'pending').length;
    return { handled: true, response: { data: { count } } };
  }

  if (path.startsWith('/api/v1/admin/approvals')) {
    const parts = path.split('/');
    const id = parts[5];
    const action = parts[6];

    if (!id) {
      const status = params.get('status') || '';
      const filtered = status && status !== 'all' ? state.approvals.filter((a) => a.status === status) : state.approvals;
      return { handled: true, response: { data: { approvals: filtered } } };
    }

    const item = state.approvals.find((a) => a.id === id);
    if (!item) throw notFound('approval');

    if (method === 'GET' && !action) {
      return { handled: true, response: { data: { approval: item } } };
    }

    if (method === 'POST' && (action === 'approve' || action === 'reject')) {
      const now = new Date().toISOString();
      item.status = action === 'approve' ? 'approved' : 'rejected';
      item.comment = payload?.comment || '';
      item.decided_by = state.user.email;
      item.decided_at = now;
      item.approved_count = action === 'approve' ? item.min_approvals : item.approved_count;
      item.version = (item.version || 1) + 1;
      item.updated_at = now;
      item.can_decide = false;
      item.decisions = [
        ...(item.decisions ?? []),
        { id: h.newId('dec'), approval_id: item.id, user_id: state.user.id, decision: action, comment: item.comment, created_at: now },
      ];
      const run = state.workflowRuns.find((r) => r.id === item.run_id);
      if (run) {
        run.status = action === 'approve' ? 'completed' : 'cancelled';
        run.updated_at = now;
        run.completed_at = now;
      }
      h.audit(state, `workflow.approval.${action}`, item.id, 'POST');
      h.save(state);
      return { handled: true, response: { data: { approval: item } } };
    }
  }

  if (path === '/api/v1/admin/workflows') {
    if (method === 'POST') {
      const def = payload?.draft || payload;
      const now = new Date().toISOString();
      const item = {
        id: def?.id || h.newId('wf'),
        name: def?.name || def?.id || 'Workflow',
        description: def?.description || '',
        enabled: false,
        source: 'db',
        read_only: false,
        trigger: def?.trigger || { manual: true },
        steps: Array.isArray(def?.steps) ? def.steps : [],
        draft_version: 1,
        published_version: 0,
        has_unpublished_changes: true,
        issues: [],
        issues_count: 0,
        updated_at: now,
      };
      state.workflows.unshift(item as any);
      h.audit(state, 'workflow.definition.create', item.id, 'POST');
      h.save(state);
      return {
        handled: true,
        response: {
          data: {
            workflow: item,
            draft: item,
            published: null,
            versions: [],
            issues: [],
            yaml: `id: ${item.id}\nname: ${item.name}\n`,
            has_unpublished_changes: true,
          },
        },
      };
    }
    return {
      handled: true,
      response: {
        data: {
          workflows: state.workflows.map((w: any) => ({
            ...w,
            source: w.source ?? 'db',
            read_only: Boolean(w.read_only),
            draft_version: w.draft_version ?? 1,
            published_version: w.published_version ?? 1,
            issues: w.issues ?? [],
            issues_count: w.issues_count ?? 0,
          })),
        },
      },
    };
  }

  if (path.startsWith('/api/v1/admin/workflows/') && !path.startsWith('/api/v1/admin/workflows/runs') && !path.endsWith('/trigger')) {
    const parts = path.split('/');
    const wfId = decodeURIComponent(parts[5] || '');
    const action = parts[6] || '';
    const idx = state.workflows.findIndex((w: any) => w.id === wfId);
    if (idx === -1) throw notFound('workflow');
    const cur: any = state.workflows[idx];
    const detail = (w: any) => ({
      workflow: {
        ...w,
        source: w.source ?? 'db',
        read_only: Boolean(w.read_only),
        draft_version: w.draft_version ?? 1,
        published_version: w.published_version ?? 1,
        issues: w.issues ?? [],
        issues_count: w.issues_count ?? 0,
      },
      draft: w,
      published: (w.published_version ?? 1) > 0 ? w : null,
      versions: w._versions ?? [],
      issues: w.issues ?? [],
      yaml: `id: ${w.id}\nname: ${w.name || w.id}\nsteps: ${(w.steps || []).length}\n`,
      has_unpublished_changes: Boolean(w.has_unpublished_changes),
    });

    if (method === 'GET' && !action) {
      return { handled: true, response: { data: detail(cur) } };
    }
    if (method === 'PUT' && !action) {
      const nextDraft = payload?.draft || payload;
      const updated = {
        ...cur,
        ...nextDraft,
        id: cur.id,
        draft_version: (cur.draft_version ?? 1) + 1,
        has_unpublished_changes: true,
        updated_at: new Date().toISOString(),
      };
      state.workflows[idx] = updated;
      h.save(state);
      return { handled: true, response: { data: detail(updated) } };
    }
    if (method === 'POST' && action === 'publish') {
      const nextVer = (cur.published_version ?? 0) + 1;
      const now = new Date().toISOString();
      const versions = Array.isArray(cur._versions) ? [...cur._versions] : [];
      versions.unshift({
        id: h.newId('wfv'),
        workflow_id: cur.id,
        version: nextVer,
        definition: cur,
        published_by: 'admin@example.com',
        created_at: now,
      });
      const updated = {
        ...cur,
        enabled: true,
        published_version: nextVer,
        has_unpublished_changes: false,
        published_at: now,
        _versions: versions,
      };
      state.workflows[idx] = updated;
      h.audit(state, 'workflow.definition.publish', cur.id, 'POST');
      h.save(state);
      return { handled: true, response: { data: detail(updated) } };
    }
    if (method === 'POST' && action === 'toggle') {
      const updated = { ...cur, enabled: Boolean(payload?.enabled), updated_at: new Date().toISOString() };
      state.workflows[idx] = updated;
      h.save(state);
      return { handled: true, response: { data: detail(updated) } };
    }
    if (method === 'POST' && action === 'versions' && parts[8] === 'restore') {
      const ver = Number(parts[7]);
      const match = (cur._versions || []).find((v: any) => v.version === ver);
      if (!match) throw notFound('version');
      const updated = {
        ...cur,
        ...match.definition,
        id: cur.id,
        draft_version: (cur.draft_version ?? 1) + 1,
        has_unpublished_changes: true,
      };
      state.workflows[idx] = updated;
      h.save(state);
      return { handled: true, response: { data: detail(updated) } };
    }
    if (method === 'DELETE' && !action) {
      state.workflows.splice(idx, 1);
      h.save(state);
      return { handled: true, response: { data: { deleted: true, id: cur.id } } };
    }
  }

  if (path.startsWith('/api/v1/admin/workflows/runs')) {
    const parts = path.split('/');
    const runId = parts[6];
    const action = parts[7];
    if (!runId) {
      const wfFilter = params.get('workflow_id') || '';
      const stFilter = params.get('status') || '';
      const runs = state.workflowRuns.filter(
        (r) => (!wfFilter || r.workflow_id === wfFilter) && (!stFilter || r.status === stFilter),
      );
      return { handled: true, response: { data: { runs } } };
    }
    const run = state.workflowRuns.find((r) => r.id === runId);
    if (!run) throw notFound('workflow run');
    if (method === 'POST' && action === 'replay') {
      run.attempts += 1;
      run.status = 'completed';
      run.updated_at = new Date().toISOString();
      run.completed_at = run.updated_at;
      h.audit(state, 'workflow.run.replay', run.id, 'POST');
      h.save(state);
      return { handled: true, response: { data: { run } } };
    }
    return {
      handled: true,
      response: {
        data: {
          run,
          steps: [
            {
              id: `wfs_${run.id}_0`,
              run_id: run.id,
              step_index: 0,
              step_id: run.current_step_id || 'step_0',
              action: run.workflow_id === 'expense_approval' ? 'approval' : 'email',
              status: run.status,
              attempt: Math.max(1, run.attempts),
              output_json: run.state_json || '{}',
              started_at: run.created_at,
              finished_at: run.completed_at || null,
            },
          ],
        },
      },
    };
  }

  if (path.startsWith('/api/v1/admin/workflows/') && path.endsWith('/trigger') && method === 'POST') {
    const wfId = path.split('/')[5];
    const wf = state.workflows.find((w) => w.id === wfId);
    if (!wf) throw notFound('workflow');
    const now = new Date().toISOString();
    const hasApproval = wf.steps.some((s) => s.action === 'approval');
    const runId = h.newId('wfr');
    const run = {
      id: runId,
      workflow_id: wf.id,
      trigger_topic: 'manual',
      status: hasApproval ? 'waiting_approval' : 'completed',
      payload_json: JSON.stringify(payload || {}),
      state_json: JSON.stringify({ manual: true }),
      current_step_index: hasApproval ? 0 : wf.steps.length,
      current_step_id: hasApproval ? wf.steps[0]?.id : '',
      attempts: 1,
      next_run_at: now,
      created_at: now,
      updated_at: now,
      completed_at: hasApproval ? null : now,
    };
    state.workflowRuns.unshift(run);
    if (hasApproval) {
      state.approvals.unshift({
        id: h.newId('wfa'),
        run_id: runId,
        workflow_id: wf.id,
        step_index: 0,
        step_id: wf.steps[0]?.id || 'approval',
        title: `${wf.name || wf.id} (Manual Trigger)`,
        summary: payload && Object.keys(payload).length > 0 ? payload : { source: 'manual_trigger' },
        approver_roles: ['admin'],
        min_approvals: 1,
        approved_count: 0,
        status: 'pending',
        require_comment_on_reject: true,
        expires_at: new Date(Date.now() + 86400_000).toISOString(),
        version: 1,
        created_at: now,
        updated_at: now,
        can_decide: true,
        decisions: [],
      });
    }
    h.audit(state, 'workflow.trigger', runId, 'POST');
    h.save(state);
    return { handled: true, response: { data: { run } } };
  }

  return { handled: false };
}

function handleLedger(
  state: DemoState,
  path: string,
  method: string,
  payload: any,
  h: DemoHandlerHelpers,
): DemoHandlerResult {
  if (path === '/api/v1/admin/ledger/accounts') {
    if (method === 'POST') {
      const now = new Date().toISOString();
      const created = {
        id: h.newId('lacc'),
        code: String(payload?.code || ''),
        name: String(payload?.name || ''),
        type: String(payload?.type || 'asset'),
        currency: String(payload?.currency || 'TRY'),
        active: true,
        created_at: now,
        updated_at: now,
        debit_total_minor: 0,
        credit_total_minor: 0,
        balance_minor: 0,
      };
      state.ledgerAccounts.push(created);
      h.audit(state, 'ledger.account.create', created.id, 'POST');
      h.save(state);
      return { handled: true, response: { data: { account: created } } };
    }
    return { handled: true, response: { data: { accounts: state.ledgerAccounts } } };
  }

  if (path.startsWith('/api/v1/admin/ledger/accounts/')) {
    const parts = path.split('/');
    const id = parts[6];
    const sub = parts[7];
    const acc = state.ledgerAccounts.find((a) => a.id === id);
    if (!acc) throw notFound('ledger account');
    if (sub === 'statement') {
      let running = 0;
      const entries = [];
      for (const jrn of state.ledgerJournals) {
        for (const line of jrn.lines ?? []) {
          if (line.account_id !== acc.id) continue;
          const isCreditNormal = acc.type === 'liability' || acc.type === 'equity' || acc.type === 'revenue';
          running += isCreditNormal ? line.credit_minor - line.debit_minor : line.debit_minor - line.credit_minor;
          entries.push({
            line_id: line.id,
            journal_id: jrn.id,
            posted_at: jrn.posted_at,
            reference_type: jrn.reference_type,
            reference_id: jrn.reference_id,
            journal_memo: jrn.memo,
            reversed_by: jrn.reversed_by,
            reverses_id: jrn.reverses_id,
            debit_minor: line.debit_minor,
            credit_minor: line.credit_minor,
            balance_after_minor: running,
          });
        }
      }
      return {
        handled: true,
        response: {
          data: { account: acc, opening_balance_minor: 0, entries, total_count: entries.length, limit: 50, offset: 0, has_more: false },
        },
      };
    }
    return { handled: true, response: { data: { account: acc } } };
  }

  if (path === '/api/v1/admin/ledger/reconcile') {
    const acc = state.ledgerAccounts[0];
    return {
      handled: true,
      response: {
        data: {
          account: acc,
          date: new Date().toISOString().slice(0, 10),
          opening_balance_minor: 0,
          day_debit_minor: acc?.debit_total_minor ?? 0,
          day_credit_minor: acc?.credit_total_minor ?? 0,
          closing_balance_minor: acc?.balance_minor ?? 0,
          journal_count: state.ledgerJournals.length,
        },
      },
    };
  }

  if (path === '/api/v1/admin/ledger/journals' && method === 'POST') {
    const linesInput = Array.isArray(payload?.lines) ? payload.lines : [];
    const totalDebit = linesInput.reduce((s: number, l: any) => s + Number(l.debit_minor || 0), 0);
    const totalCredit = linesInput.reduce((s: number, l: any) => s + Number(l.credit_minor || 0), 0);
    if (totalDebit <= 0 || totalDebit !== totalCredit) {
      const err: Error & { status?: number } = new Error('Journal entry is not balanced');
      err.status = 400;
      throw err;
    }
    const now = new Date().toISOString();
    const jrnId = h.newId('ljrn');
    const lines = linesInput.map((l: any) => {
      const debit = Number(l.debit_minor || 0);
      const credit = Number(l.credit_minor || 0);
      const acc = state.ledgerAccounts.find((a) => a.id === l.account_id);
      if (acc) {
        acc.debit_total_minor += debit;
        acc.credit_total_minor += credit;
        const isCreditNormal = acc.type === 'liability' || acc.type === 'equity' || acc.type === 'revenue';
        acc.balance_minor = isCreditNormal ? acc.credit_total_minor - acc.debit_total_minor : acc.debit_total_minor - acc.credit_total_minor;
      }
      return { id: h.newId('ll'), journal_id: jrnId, account_id: l.account_id, debit_minor: debit, credit_minor: credit, created_at: now };
    });
    const journal = { id: jrnId, posted_at: now, memo: String(payload?.memo || 'Manual journal'), created_by: state.user.email, created_at: now, lines };
    state.ledgerJournals.push(journal);
    h.audit(state, 'ledger.journal.create', jrnId, 'POST');
    h.save(state);
    return { handled: true, response: { data: { journal } } };
  }

  if (path.startsWith('/api/v1/admin/ledger/journals/') && path.endsWith('/reverse') && method === 'POST') {
    const jrnId = path.split('/')[6];
    const orig = state.ledgerJournals.find((j) => j.id === jrnId);
    if (!orig) throw notFound('journal');
    const now = new Date().toISOString();
    const revId = h.newId('ljrn');
    orig.reversed_by = revId;
    const revLines = (orig.lines ?? []).map((l) => {
      const acc = state.ledgerAccounts.find((a) => a.id === l.account_id);
      if (acc) {
        acc.debit_total_minor += l.credit_minor;
        acc.credit_total_minor += l.debit_minor;
        const isCreditNormal = acc.type === 'liability' || acc.type === 'equity' || acc.type === 'revenue';
        acc.balance_minor = isCreditNormal ? acc.credit_total_minor - acc.debit_total_minor : acc.debit_total_minor - acc.credit_total_minor;
      }
      return { id: h.newId('ll'), journal_id: revId, account_id: l.account_id, debit_minor: l.credit_minor, credit_minor: l.debit_minor, created_at: now };
    });
    const rev = { id: revId, posted_at: now, memo: `Reversal: ${orig.memo}`, reverses_id: orig.id, created_by: state.user.email, created_at: now, lines: revLines };
    state.ledgerJournals.push(rev);
    h.audit(state, 'ledger.journal.reverse', revId, 'POST');
    h.save(state);
    return { handled: true, response: { data: { journal: rev } } };
  }

  return { handled: false };
}

function handleCommerce(
  state: DemoState,
  path: string,
  method: string,
  params: URLSearchParams,
  payload: any,
  h: DemoHandlerHelpers,
): DemoHandlerResult {
  if (path === '/api/v1/admin/commerce/refunds-required/count') {
    const count = state.refundsRequired.filter((r) => !r.resolved_at).length;
    return { handled: true, response: { data: { count } } };
  }
  if (path.startsWith('/api/v1/admin/commerce/refunds-required')) {
    return { handled: true, response: { data: state.refundsRequired } };
  }

  if (path.startsWith('/api/v1/admin/commerce/discount-codes')) {
    const id = path.split('/')[6];
    if (method === 'POST') {
      const created = {
        id: h.newId('dsc'),
        code: String(payload?.code || 'NEWCODE').toUpperCase(),
        kind: payload?.kind === 'fixed' ? ('fixed' as const) : ('percent' as const),
        value: Number(payload?.value || 10),
        min_subtotal_cents: Number(payload?.min_subtotal_cents || 0),
        max_redemptions: Number(payload?.max_redemptions || 100),
        redeemed_count: 0,
        active: true,
        starts_at: payload?.starts_at || new Date().toISOString(),
        ends_at: payload?.ends_at || new Date(Date.now() + 30 * 86400_000).toISOString(),
      };
      state.discountCodes.unshift(created);
      h.audit(state, 'commerce.discount.create', created.id, 'POST');
      h.save(state);
      return { handled: true, response: { data: created } };
    }
    if (method === 'DELETE' && id) {
      state.discountCodes = state.discountCodes.filter((d) => d.id !== id);
      h.audit(state, 'commerce.discount.delete', id, 'DELETE');
      h.save(state);
      return { handled: true, response: { ok: true } };
    }
    return { handled: true, response: { data: state.discountCodes } };
  }

  if (path === '/api/v1/admin/commerce/stock/low') {
    const threshold = Number(params.get('threshold') || 3);
    const items = Object.entries(state.stock)
      .filter(([, s]) => s.available <= threshold)
      .map(([variant_id, s]) => ({ variant_id, available: s.available, reserved: s.reserved }));
    return { handled: true, response: { data: items } };
  }

  if (path === '/api/v1/admin/commerce/stock/adjust' && method === 'POST') {
    const vid = String(payload?.variant_id || '');
    const delta = Number(payload?.delta || 0);
    const cur = state.stock[vid] ?? { available: 0, reserved: 0 };
    const nextAvail = Math.max(0, cur.available + delta);
    state.stock[vid] = { ...cur, available: nextAvail };
    const list = state.stockMovements[vid] ?? [];
    list.unshift({
      id: h.newId('smv'),
      variant_id: vid,
      delta,
      available_before: cur.available,
      available_after: nextAvail,
      kind: String(payload?.kind || 'restock'),
      note: String(payload?.note || ''),
      created_at: new Date().toISOString(),
    });
    state.stockMovements[vid] = list;
    h.audit(state, 'commerce.stock.adjust', vid, 'POST');
    h.save(state);
    return { handled: true, response: { data: { variant_id: vid, available: nextAvail, reserved: cur.reserved } } };
  }

  if (path.startsWith('/api/v1/admin/commerce/stock/') && path.endsWith('/movements')) {
    const vid = path.split('/')[6];
    return { handled: true, response: { data: state.stockMovements[vid] ?? [] } };
  }

  if (path === '/api/v1/admin/commerce/stock') {
    if (method === 'POST') {
      const vid = String(payload?.variant_id || '');
      const avail = Math.max(0, Number(payload?.available ?? 0));
      const cur = state.stock[vid] ?? { available: 0, reserved: 0 };
      const delta = avail - cur.available;
      state.stock[vid] = { ...cur, available: avail };
      const list = state.stockMovements[vid] ?? [];
      list.unshift({
        id: h.newId('smv'),
        variant_id: vid,
        delta,
        available_before: cur.available,
        available_after: avail,
        kind: 'physical_count',
        note: String(payload?.note || 'Physical count'),
        created_at: new Date().toISOString(),
      });
      state.stockMovements[vid] = list;
      h.audit(state, 'commerce.stock.set', vid, 'POST');
      h.save(state);
      return { handled: true, response: { data: { variant_id: vid, available: avail, reserved: cur.reserved } } };
    }
    const reqIds = (params.get('variant_ids') || '').split(',').map((s) => s.trim()).filter(Boolean);
    const items = (reqIds.length > 0 ? reqIds : Object.keys(state.stock)).map((id) => ({
      variant_id: id,
      available: state.stock[id]?.available ?? 0,
      reserved: state.stock[id]?.reserved ?? 0,
    }));
    return { handled: true, response: { data: items } };
  }

  if (path.startsWith('/api/v1/admin/commerce/orders')) {
    const id = path.split('/')[6];
    if (id) {
      const order = state.orders.find((o) => o.id === id);
      if (!order) throw notFound('order');
      return { handled: true, response: { data: order } };
    }
    return { handled: true, response: { data: state.orders, metadata: { has_more: false, total: state.orders.length } } };
  }

  return { handled: false };
}

export function handleErpDemoRequest(
  state: DemoState,
  path: string,
  method: string,
  params: URLSearchParams,
  payload: any,
  h: DemoHandlerHelpers,
): DemoHandlerResult {
  if (path === '/api/v1/admin/sidebar-data') {
    const pendingApprovals = state.approvals.filter((a) => a.status === 'pending').length;
    const lowStock = Object.values(state.stock).filter((s) => s.available <= 3).length;
    return {
      handled: true,
      response: {
        data: {
          badges: {
            approvals: { count: pendingApprovals, tone: 'warning' },
          },
          queues: [
            {
              id: 'ops_queue',
              title: 'Live Queues',
              slot: 'sidebar-bottom',
              items: [
                { id: 'pending_approvals', label: 'Pending approvals', count: pendingApprovals, href: '/approvals', tone: 'warning' },
                { id: 'low_stock', label: 'Low stock SKUs', count: lowStock, href: '/commerce/stock', tone: 'danger' },
              ],
            },
          ],
        },
      },
    };
  }

  if (path === '/api/v1/admin/dashboards') {
    const summaries = state.dashboards.map((d) => ({
      id: d.id,
      title: d.title,
      titles: d.titles,
      description: d.description,
      path: `/dashboards/${d.id}`,
      widget_count: d.widgets.length,
    }));
    return { handled: true, response: { data: { dashboards: summaries } } };
  }

  if (path.startsWith('/api/v1/admin/dashboards/')) {
    const id = path.split('/')[5];
    const dash = state.dashboards.find((d) => d.id === id);
    if (!dash) throw notFound('dashboard');
    return { handled: true, response: { data: { dashboard: dash } } };
  }

  if (path.startsWith('/api/v1/admin/content/')) {
    const parts = path.split('/');
    const typeId = parts[5];
    const subId = parts[6];
    const action = parts[7];
    if (subId === 'aggregate') {
      return { handled: true, response: { data: computeAggregate(state.content[typeId] ?? [], params) } };
    }
    if (subId && action === 'activity') {
      return { handled: true, response: { data: state.contentActivity[subId] ?? [], metadata: { has_more: false } } };
    }
    if (subId && action === 'related') {
      return { handled: true, response: { data: [] } };
    }
    if (subId && action === 'state' && method === 'POST') {
      const list = state.content[typeId] ?? [];
      const item = list.find((r) => r.id === subId);
      if (!item) throw notFound(typeId);
      const prev = item.status;
      item.status = String(payload?.to || item.status);
      item.version = (Number(item.version) || 1) + 1;
      item.updated_at = new Date().toISOString();
      const act = state.contentActivity[subId] ?? [];
      act.unshift({ kind: 'audit', id: h.newId('act'), action: 'content.state', actor: state.user.email, at: item.updated_at, version: item.version, changes: [{ field: 'status', from: prev, to: item.status }] });
      state.contentActivity[subId] = act;
      h.audit(state, `${typeId}.state`, subId, 'POST');
      h.save(state);
      return { handled: true, response: { data: item } };
    }
    if (subId && action === 'amend' && method === 'POST') {
      const list = state.content[typeId] ?? [];
      const orig = list.find((r) => r.id === subId);
      if (!orig) throw notFound(typeId);
      const now = new Date().toISOString();
      orig.status = 'cancelled';
      orig.updated_at = now;
      const copyId = h.newId(typeId.slice(0, 3));
      const copy = {
        ...orig,
        id: copyId,
        invoice_no: orig.invoice_no ? `${orig.invoice_no}-v2` : orig.invoice_no,
        status: 'draft',
        amended_from: orig.id,
        version: 1,
        created_at: now,
        updated_at: now,
      };
      list.unshift(copy);
      h.audit(state, `${typeId}.amend`, copyId, 'POST');
      h.save(state);
      return { handled: true, response: { data: copy } };
    }
  }

  const wfRes = handleWorkflowsAndApprovals(state, path, method, params, payload, h);
  if (wfRes.handled) return wfRes;

  const ledgerRes = handleLedger(state, path, method, payload, h);
  if (ledgerRes.handled) return ledgerRes;

  const comRes = handleCommerce(state, path, method, params, payload, h);
  if (comRes.handled) return comRes;

  if (path === '/api/v1/admin/account/sessions') {
    return { handled: true, response: { data: state.sessions } };
  }
  if (path === '/api/v1/admin/account/devices/revoke-all' && method === 'POST') {
    state.devices = [];
    h.audit(state, 'account.devices.revoke_all', 'devices', 'POST');
    h.save(state);
    return { handled: true, response: { ok: true } };
  }
  if (path.startsWith('/api/v1/admin/account/devices')) {
    const id = path.split('/')[6];
    if (method === 'DELETE' && id) {
      state.devices = state.devices.filter((d) => d.device_id !== id);
      h.audit(state, 'account.device.revoke', id, 'DELETE');
      h.save(state);
      return { handled: true, response: { ok: true } };
    }
    return { handled: true, response: { data: { devices: state.devices } } };
  }
  if (path.startsWith('/api/v1/admin/account/tokens')) {
    return { handled: true, response: { data: state.tokens } };
  }
  if (path === '/api/v1/admin/ai-access') {
    return { handled: true, response: { data: state.aiAccess } };
  }
  if (path.startsWith('/api/v1/admin/ai-access/tokens/') && path.endsWith('/revoke') && method === 'POST') {
    const id = path.split('/')[6];
    state.aiAccess.tokens = state.aiAccess.tokens.filter((t) => t.id !== id);
    h.audit(state, 'ai.token.revoke', id, 'POST');
    h.save(state);
    return { handled: true, response: { data: { revoked: true, id } } };
  }

  return { handled: false };
}
