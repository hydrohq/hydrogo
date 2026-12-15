CREATE TABLE workflow_definitions (
    tenant_id TEXT NOT NULL DEFAULT '',
    id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    enabled BOOLEAN NOT NULL DEFAULT FALSE,
    draft_json TEXT NOT NULL,
    published_json TEXT,
    published_version INTEGER NOT NULL DEFAULT 0,
    draft_version INTEGER NOT NULL DEFAULT 1,
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL,
    published_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, id)
);

CREATE INDEX idx_workflow_definitions_enabled
    ON workflow_definitions(tenant_id, enabled, updated_at);

ALTER TABLE workflow_definitions ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_definitions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_definitions;
CREATE POLICY hydrogo_tenant_isolation ON workflow_definitions
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

CREATE TABLE workflow_definition_versions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    workflow_id TEXT NOT NULL,
    version INTEGER NOT NULL,
    definition_json TEXT NOT NULL,
    published_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_def_versions_unique
    ON workflow_definition_versions(tenant_id, workflow_id, version);
CREATE INDEX idx_workflow_def_versions_lookup
    ON workflow_definition_versions(tenant_id, workflow_id, created_at);

ALTER TABLE workflow_definition_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_definition_versions FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON workflow_definition_versions;
CREATE POLICY hydrogo_tenant_isolation ON workflow_definition_versions
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
