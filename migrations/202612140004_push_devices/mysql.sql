CREATE TABLE push_devices (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    principal_type VARCHAR(32) NOT NULL DEFAULT 'staff',
    principal_id VARCHAR(128) NOT NULL,
    platform VARCHAR(32) NOT NULL,
    token VARCHAR(512) NOT NULL,
    device_name VARCHAR(255) NOT NULL DEFAULT '',
    keys_json TEXT NOT NULL,
    last_seen_at DATETIME(6) NOT NULL,
    disabled_at DATETIME(6) NULL,
    created_at DATETIME(6) NOT NULL,
    UNIQUE KEY idx_push_devices_token (tenant_id, platform, token),
    INDEX idx_push_devices_principal (tenant_id, principal_type, principal_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
