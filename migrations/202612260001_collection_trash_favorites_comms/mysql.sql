-- Collection record trash (soft-delete), per-user sidebar favorites, and inbound communications.
CREATE TABLE IF NOT EXISTS hydro_collection_trash (
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    collection_id VARCHAR(128) NOT NULL,
    id VARCHAR(128) NOT NULL,
    label VARCHAR(255) NOT NULL DEFAULT '',
    data_json LONGTEXT NOT NULL,
    version INT NOT NULL DEFAULT 1,
    created_at VARCHAR(64) NOT NULL,
    deleted_at VARCHAR(64) NOT NULL,
    deleted_by VARCHAR(191) NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, collection_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_hydro_collection_trash_deleted
    ON hydro_collection_trash(tenant_id, collection_id, deleted_at);

CREATE TABLE IF NOT EXISTS admin_favorites (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    owner_actor VARCHAR(191) NOT NULL,
    kind VARCHAR(32) NOT NULL,
    collection_id VARCHAR(128) NOT NULL DEFAULT '',
    target_id VARCHAR(128) NOT NULL DEFAULT '',
    label VARCHAR(191) NOT NULL,
    path VARCHAR(255) NOT NULL,
    position INT NOT NULL DEFAULT 0,
    created_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE UNIQUE INDEX idx_admin_favorites_owner_path
    ON admin_favorites(tenant_id, owner_actor, path);

CREATE INDEX idx_admin_favorites_owner_order
    ON admin_favorites(tenant_id, owner_actor, position, created_at);

CREATE TABLE IF NOT EXISTS inbound_communications (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    collection_id VARCHAR(128) NOT NULL,
    record_id VARCHAR(128) NOT NULL,
    channel VARCHAR(32) NOT NULL DEFAULT 'email',
    sender_address VARCHAR(255) NOT NULL DEFAULT '',
    sender_masked VARCHAR(255) NOT NULL DEFAULT '',
    subject VARCHAR(255) NOT NULL DEFAULT '',
    snippet TEXT NOT NULL,
    message_id VARCHAR(255) NOT NULL DEFAULT '',
    received_at VARCHAR(64) NOT NULL,
    created_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_inbound_comms_record
    ON inbound_communications(tenant_id, collection_id, record_id, received_at);

CREATE INDEX idx_inbound_comms_msgid
    ON inbound_communications(tenant_id, collection_id, record_id, message_id);
