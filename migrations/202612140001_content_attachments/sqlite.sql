-- Record-scoped private file attachments (isolated from global media gallery).
CREATE TABLE IF NOT EXISTS content_attachments (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    content_type TEXT NOT NULL,
    record_id TEXT NOT NULL,
    field_id TEXT NOT NULL,
    storage_key TEXT NOT NULL,
    filename TEXT NOT NULL,
    mime_type TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    visibility TEXT NOT NULL DEFAULT 'private',
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_content_attachments_record
    ON content_attachments(tenant_id, content_type, record_id, field_id, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_content_attachments_key
    ON content_attachments(storage_key);
