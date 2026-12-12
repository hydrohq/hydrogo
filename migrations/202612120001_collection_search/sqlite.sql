CREATE TABLE collection_search_documents (
    tenant_id TEXT NOT NULL DEFAULT '',
    collection_id TEXT NOT NULL,
    record_id TEXT NOT NULL,
    locale TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'published',
    title TEXT NOT NULL DEFAULT '',
    body TEXT NOT NULL DEFAULT '',
    weight_title INTEGER NOT NULL DEFAULT 1,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (tenant_id, collection_id, record_id, locale)
);

CREATE INDEX idx_collection_search_docs_lookup
    ON collection_search_documents(tenant_id, collection_id, status, locale);

CREATE VIRTUAL TABLE collection_search_fts USING fts5(
    title,
    body,
    content='collection_search_documents',
    content_rowid='rowid',
    tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER collection_search_fts_insert AFTER INSERT ON collection_search_documents BEGIN
    INSERT INTO collection_search_fts(rowid, title, body)
    VALUES (new.rowid, new.title, new.body);
END;

CREATE TRIGGER collection_search_fts_delete AFTER DELETE ON collection_search_documents BEGIN
    INSERT INTO collection_search_fts(collection_search_fts, rowid, title, body)
    VALUES ('delete', old.rowid, old.title, old.body);
END;

CREATE TRIGGER collection_search_fts_update AFTER UPDATE ON collection_search_documents BEGIN
    INSERT INTO collection_search_fts(collection_search_fts, rowid, title, body)
    VALUES ('delete', old.rowid, old.title, old.body);
    INSERT INTO collection_search_fts(rowid, title, body)
    VALUES (new.rowid, new.title, new.body);
END;

INSERT INTO collection_search_fts(collection_search_fts) VALUES ('rebuild');
