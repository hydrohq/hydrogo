CREATE TABLE workflow_definitions (
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    id VARCHAR(128) NOT NULL,
    name VARCHAR(255) NOT NULL DEFAULT '',
    description TEXT NOT NULL,
    enabled TINYINT(1) NOT NULL DEFAULT 0,
    draft_json LONGTEXT NOT NULL,
    published_json LONGTEXT NULL,
    published_version INT NOT NULL DEFAULT 0,
    draft_version INT NOT NULL DEFAULT 1,
    updated_by VARCHAR(128) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    published_at DATETIME(6) NULL,
    PRIMARY KEY (tenant_id, id),
    INDEX idx_workflow_definitions_enabled (tenant_id, enabled, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE workflow_definition_versions (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    workflow_id VARCHAR(128) NOT NULL,
    version INT NOT NULL,
    definition_json LONGTEXT NOT NULL,
    published_by VARCHAR(128) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL,
    UNIQUE KEY idx_workflow_def_versions_unique (tenant_id, workflow_id, version),
    INDEX idx_workflow_def_versions_lookup (tenant_id, workflow_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
