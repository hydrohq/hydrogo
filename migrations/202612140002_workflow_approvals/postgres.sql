CREATE TABLE workflow_approvals (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL,
    workflow_id TEXT NOT NULL,
    step_index INTEGER NOT NULL,
    step_id TEXT NOT NULL,
    title TEXT NOT NULL,
    summary_json TEXT NOT NULL DEFAULT '{}',
    approver_roles_json TEXT NOT NULL DEFAULT '[]',
    approver_permissions_json TEXT NOT NULL DEFAULT '[]',
    approver_users_json TEXT NOT NULL DEFAULT '[]',
    min_approvals INTEGER NOT NULL DEFAULT 1,
    approved_count INTEGER NOT NULL DEFAULT 0,
    status TEXT NOT NULL DEFAULT 'pending',
    require_comment_on_reject BOOLEAN NOT NULL DEFAULT TRUE,
    on_timeout TEXT NOT NULL DEFAULT '',
    escalate_roles_json TEXT NOT NULL DEFAULT '[]',
    decided_by TEXT NOT NULL DEFAULT '',
    decided_at TIMESTAMPTZ,
    comment TEXT NOT NULL DEFAULT '',
    expires_at TIMESTAMPTZ,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_approvals_run_step
    ON workflow_approvals(tenant_id, run_id, step_id);
CREATE INDEX idx_workflow_approvals_status_expires
    ON workflow_approvals(tenant_id, status, expires_at);
CREATE INDEX idx_workflow_approvals_run
    ON workflow_approvals(tenant_id, run_id);

ALTER TABLE workflow_approvals ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_approvals FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_approvals;
CREATE POLICY hydrogo_tenant_isolation ON workflow_approvals
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

CREATE TABLE workflow_approval_decisions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    approval_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    decision TEXT NOT NULL,
    comment TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_approval_decisions_user
    ON workflow_approval_decisions(tenant_id, approval_id, user_id);
CREATE UNIQUE INDEX idx_workflow_approval_decisions_idempotency
    ON workflow_approval_decisions(tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';

ALTER TABLE workflow_approval_decisions ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_approval_decisions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_approval_decisions;
CREATE POLICY hydrogo_tenant_isolation ON workflow_approval_decisions
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
