-- Internal record notes, comments, attachment references, mentions, and follow-up tasks.
CREATE TABLE IF NOT EXISTS record_notes (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    record_id TEXT NOT NULL,
    author_actor TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL,
    attachments_json TEXT NOT NULL DEFAULT '[]',
    mentions_json TEXT NOT NULL DEFAULT '[]',
    pinned INTEGER NOT NULL DEFAULT 0,
    assignee_id TEXT NOT NULL DEFAULT '',
    due_at TEXT,
    completed_at TEXT,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_record_notes_lookup
    ON record_notes(tenant_id, collection_id, record_id, pinned, created_at);

CREATE INDEX IF NOT EXISTS idx_record_notes_assignee
    ON record_notes(tenant_id, assignee_id, completed_at, due_at);
