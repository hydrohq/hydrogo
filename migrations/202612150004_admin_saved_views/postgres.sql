-- Per-user and shared saved list views for content-type collections.
CREATE TABLE IF NOT EXISTS admin_saved_views (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    owner_actor TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    shared BOOLEAN NOT NULL DEFAULT FALSE,
    config_json TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_admin_saved_views_owner
    ON admin_saved_views(tenant_id, collection_id, owner_actor, created_at);

CREATE INDEX IF NOT EXISTS idx_admin_saved_views_shared
    ON admin_saved_views(tenant_id, collection_id, shared, created_at);

ALTER TABLE admin_saved_views ENABLE ROW LEVEL SECURITY;
ALTER TABLE admin_saved_views FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON admin_saved_views;
CREATE POLICY hydrogo_tenant_isolation ON admin_saved_views
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
