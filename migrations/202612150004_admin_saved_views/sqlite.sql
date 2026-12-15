-- Per-user and shared saved list views for content-type collections.
CREATE TABLE IF NOT EXISTS admin_saved_views (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    owner_actor TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    shared INTEGER NOT NULL DEFAULT 0,
    config_json TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_admin_saved_views_owner
    ON admin_saved_views(tenant_id, collection_id, owner_actor, created_at);

CREATE INDEX IF NOT EXISTS idx_admin_saved_views_shared
    ON admin_saved_views(tenant_id, collection_id, shared, created_at);
