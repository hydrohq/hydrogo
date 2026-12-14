CREATE TABLE push_devices (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    principal_type TEXT NOT NULL DEFAULT 'staff',
    principal_id TEXT NOT NULL,
    platform TEXT NOT NULL,
    token TEXT NOT NULL,
    device_name TEXT NOT NULL DEFAULT '',
    keys_json TEXT NOT NULL DEFAULT '{}',
    last_seen_at TIMESTAMPTZ NOT NULL,
    disabled_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_push_devices_token
    ON push_devices(tenant_id, platform, token);
CREATE INDEX idx_push_devices_principal
    ON push_devices(tenant_id, principal_type, principal_id);

ALTER TABLE push_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE push_devices FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON push_devices;
CREATE POLICY hydrogo_tenant_isolation ON push_devices
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
