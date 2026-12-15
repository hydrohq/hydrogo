-- Per-user and shared saved list views for content-type collections.
CREATE TABLE IF NOT EXISTS admin_saved_views (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    collection_id VARCHAR(128) NOT NULL,
    owner_actor VARCHAR(191) NOT NULL DEFAULT '',
    name VARCHAR(128) NOT NULL,
    shared TINYINT(1) NOT NULL DEFAULT 0,
    config_json LONGTEXT NOT NULL,
    created_at VARCHAR(64) NOT NULL,
    updated_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_admin_saved_views_owner
    ON admin_saved_views(tenant_id, collection_id, owner_actor, created_at);

CREATE INDEX idx_admin_saved_views_shared
    ON admin_saved_views(tenant_id, collection_id, shared, created_at);
