-- Collection record trash (soft-delete), per-user sidebar favorites, and inbound communications.
CREATE TABLE IF NOT EXISTS hydro_collection_trash (
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    id TEXT NOT NULL,
    label TEXT NOT NULL DEFAULT '',
    data_json TEXT NOT NULL,
    version INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    deleted_at TEXT NOT NULL,
    deleted_by TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, collection_id, id)
);

CREATE INDEX IF NOT EXISTS idx_hydro_collection_trash_deleted
    ON hydro_collection_trash(tenant_id, collection_id, deleted_at);

CREATE TABLE IF NOT EXISTS admin_favorites (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    owner_actor TEXT NOT NULL,
    kind TEXT NOT NULL,
    collection_id TEXT NOT NULL DEFAULT '',
    target_id TEXT NOT NULL DEFAULT '',
    label TEXT NOT NULL,
    path TEXT NOT NULL,
    position INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_admin_favorites_owner_path
    ON admin_favorites(tenant_id, owner_actor, path);

CREATE INDEX IF NOT EXISTS idx_admin_favorites_owner_order
    ON admin_favorites(tenant_id, owner_actor, position, created_at);

CREATE TABLE IF NOT EXISTS inbound_communications (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    record_id TEXT NOT NULL,
    channel TEXT NOT NULL DEFAULT 'email',
    sender_address TEXT NOT NULL DEFAULT '',
    sender_masked TEXT NOT NULL DEFAULT '',
    subject TEXT NOT NULL DEFAULT '',
    snippet TEXT NOT NULL,
    message_id TEXT NOT NULL DEFAULT '',
    received_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_inbound_comms_record
    ON inbound_communications(tenant_id, collection_id, record_id, received_at);

CREATE INDEX IF NOT EXISTS idx_inbound_comms_msgid
    ON inbound_communications(tenant_id, collection_id, record_id, message_id);
