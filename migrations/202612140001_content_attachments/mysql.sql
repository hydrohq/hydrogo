-- Record-scoped private file attachments (isolated from global media gallery).
CREATE TABLE IF NOT EXISTS content_attachments (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    content_type VARCHAR(128) NOT NULL,
    record_id VARCHAR(128) NOT NULL,
    field_id VARCHAR(128) NOT NULL,
    storage_key VARCHAR(191) NOT NULL,
    filename VARCHAR(191) NOT NULL,
    mime_type VARCHAR(191) NOT NULL,
    size_bytes BIGINT NOT NULL,
    visibility VARCHAR(32) NOT NULL DEFAULT 'private',
    created_by VARCHAR(191) NOT NULL DEFAULT '',
    created_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_content_attachments_record
    ON content_attachments(tenant_id, content_type, record_id, field_id, created_at);

CREATE UNIQUE INDEX idx_content_attachments_key
    ON content_attachments(storage_key);
