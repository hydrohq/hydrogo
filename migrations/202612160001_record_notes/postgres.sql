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
    pinned BOOLEAN NOT NULL DEFAULT FALSE,
    assignee_id TEXT NOT NULL DEFAULT '',
    due_at TIMESTAMPTZ,
    completed_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_record_notes_lookup
    ON record_notes(tenant_id, collection_id, record_id, pinned, created_at);

CREATE INDEX IF NOT EXISTS idx_record_notes_assignee
    ON record_notes(tenant_id, assignee_id, completed_at, due_at);

ALTER TABLE record_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE record_notes FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON record_notes;
CREATE POLICY hydrogo_tenant_isolation ON record_notes
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
