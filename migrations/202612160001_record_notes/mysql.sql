-- Internal record notes, comments, attachment references, mentions, and follow-up tasks.
CREATE TABLE IF NOT EXISTS record_notes (
    id VARCHAR(64) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    collection_id VARCHAR(128) NOT NULL,
    record_id VARCHAR(128) NOT NULL,
    author_actor VARCHAR(255) NOT NULL DEFAULT '',
    body LONGTEXT NOT NULL,
    attachments_json LONGTEXT NOT NULL,
    mentions_json LONGTEXT NOT NULL,
    pinned TINYINT(1) NOT NULL DEFAULT 0,
    assignee_id VARCHAR(255) NOT NULL DEFAULT '',
    due_at VARCHAR(64),
    completed_at VARCHAR(64),
    created_at VARCHAR(64) NOT NULL,
    updated_at VARCHAR(64) NOT NULL
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE INDEX idx_record_notes_lookup
    ON record_notes(tenant_id, collection_id, record_id, pinned, created_at);

CREATE INDEX idx_record_notes_assignee
    ON record_notes(tenant_id, assignee_id, completed_at, due_at);
