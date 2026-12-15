CREATE TABLE workflow_definitions (
    tenant_id TEXT NOT NULL DEFAULT '',
    id TEXT NOT NULL,
    name TEXT NOT NULL DEFAULT '',
    description TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 0,
    draft_json TEXT NOT NULL,
    published_json TEXT,
    published_version INTEGER NOT NULL DEFAULT 0,
    draft_version INTEGER NOT NULL DEFAULT 1,
    updated_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    published_at TEXT,
    PRIMARY KEY (tenant_id, id)
);

CREATE INDEX idx_workflow_definitions_enabled
    ON workflow_definitions(tenant_id, enabled, updated_at);

CREATE TABLE workflow_definition_versions (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    workflow_id TEXT NOT NULL,
    version INTEGER NOT NULL,
    definition_json TEXT NOT NULL,
    published_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_workflow_def_versions_unique
    ON workflow_definition_versions(tenant_id, workflow_id, version);
CREATE INDEX idx_workflow_def_versions_lookup
    ON workflow_definition_versions(tenant_id, workflow_id, created_at);
