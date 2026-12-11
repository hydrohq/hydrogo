CREATE TABLE workflow_runs (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    workflow_id TEXT NOT NULL,
    trigger_topic TEXT NOT NULL DEFAULT '',
    trigger_event_id TEXT,
    status TEXT NOT NULL DEFAULT 'pending',
    payload_json TEXT NOT NULL DEFAULT '{}',
    state_json TEXT NOT NULL DEFAULT '{}',
    current_step_index INTEGER NOT NULL DEFAULT 0,
    current_step_id TEXT NOT NULL DEFAULT '',
    attempts INTEGER NOT NULL DEFAULT 0,
    next_run_at TIMESTAMPTZ NOT NULL,
    lease_owner TEXT,
    lease_token TEXT,
    lease_until TIMESTAMPTZ,
    last_error TEXT,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    completed_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX idx_workflow_runs_idempotency
    ON workflow_runs(tenant_id, workflow_id, trigger_event_id)
    WHERE trigger_event_id IS NOT NULL AND trigger_event_id <> '';
CREATE INDEX idx_workflow_runs_due
    ON workflow_runs(status, next_run_at);
CREATE INDEX idx_workflow_runs_tenant_created
    ON workflow_runs(tenant_id, workflow_id, status, created_at);

ALTER TABLE workflow_runs ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_runs FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_runs;
CREATE POLICY hydrogo_tenant_isolation ON workflow_runs
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

CREATE TABLE workflow_steps (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    run_id TEXT NOT NULL,
    step_index INTEGER NOT NULL,
    step_id TEXT NOT NULL,
    action TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'pending',
    attempt INTEGER NOT NULL DEFAULT 0,
    output_json TEXT NOT NULL DEFAULT '{}',
    last_error TEXT,
    started_at TIMESTAMPTZ NOT NULL,
    finished_at TIMESTAMPTZ
);

CREATE UNIQUE INDEX idx_workflow_steps_run_step
    ON workflow_steps(run_id, step_id);
CREATE INDEX idx_workflow_steps_run_order
    ON workflow_steps(tenant_id, run_id, step_index);

ALTER TABLE workflow_steps ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_steps FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_steps;
CREATE POLICY hydrogo_tenant_isolation ON workflow_steps
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
