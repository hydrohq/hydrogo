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
    require_comment_on_reject INTEGER NOT NULL DEFAULT 1,
    on_timeout TEXT NOT NULL DEFAULT '',
    escalate_roles_json TEXT NOT NULL DEFAULT '[]',
    decided_by TEXT NOT NULL DEFAULT '',
    decided_at TEXT,
    comment TEXT NOT NULL DEFAULT '',
    expires_at TEXT,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_approvals_run_step
    ON workflow_approvals(tenant_id, run_id, step_id);
CREATE INDEX idx_workflow_approvals_status_expires
    ON workflow_approvals(tenant_id, status, expires_at);
CREATE INDEX idx_workflow_approvals_run
    ON workflow_approvals(tenant_id, run_id);

CREATE TABLE workflow_approval_decisions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    approval_id TEXT NOT NULL,
    user_id TEXT NOT NULL,
    decision TEXT NOT NULL,
    comment TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_approval_decisions_user
    ON workflow_approval_decisions(tenant_id, approval_id, user_id);
CREATE UNIQUE INDEX idx_workflow_approval_decisions_idempotency
    ON workflow_approval_decisions(tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
