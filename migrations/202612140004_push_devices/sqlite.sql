CREATE TABLE IF NOT EXISTS push_devices (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    principal_type TEXT NOT NULL DEFAULT 'staff',
    principal_id TEXT NOT NULL,
    platform TEXT NOT NULL,
    token TEXT NOT NULL,
    device_name TEXT NOT NULL DEFAULT '',
    keys_json TEXT NOT NULL DEFAULT '{}',
    last_seen_at TEXT NOT NULL,
    disabled_at TEXT,
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_push_devices_token
    ON push_devices(tenant_id, platform, token);
CREATE INDEX IF NOT EXISTS idx_push_devices_principal
    ON push_devices(tenant_id, principal_type, principal_id);
