CREATE TABLE collection_search_documents (
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    record_id TEXT NOT NULL,
    locale TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'published',
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    weight_title INTEGER NOT NULL DEFAULT 1,
    updated_at TIMESTAMPTZ NOT NULL,
    search_vector tsvector GENERATED ALWAYS AS (
        setweight(to_tsvector('simple', coalesce(title, '')), 'A') ||
        setweight(to_tsvector('simple', coalesce(body, '')), 'B')
    ) STORED,
    PRIMARY KEY (tenant_id, collection_id, record_id, locale)
);

CREATE INDEX idx_collection_search_docs_lookup
    ON collection_search_documents(tenant_id, collection_id, status, locale);

CREATE INDEX idx_collection_search_docs_fts
    ON collection_search_documents USING GIN (search_vector);

ALTER TABLE collection_search_documents ENABLE ROW LEVEL SECURITY;
ALTER TABLE collection_search_documents FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON collection_search_documents;
CREATE POLICY hydrogo_tenant_isolation ON collection_search_documents
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
