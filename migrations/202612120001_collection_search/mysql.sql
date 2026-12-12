CREATE TABLE collection_search_documents (
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    collection_id VARCHAR(128) NOT NULL,
    record_id VARCHAR(128) NOT NULL,
    locale VARCHAR(32) NOT NULL DEFAULT '',
    status VARCHAR(32) NOT NULL DEFAULT 'published',
    title VARCHAR(512) NOT NULL DEFAULT '',
    body LONGTEXT NOT NULL,
    weight_title INT NOT NULL DEFAULT 1,
    updated_at DATETIME(6) NOT NULL,
    PRIMARY KEY (tenant_id, collection_id, record_id, locale),
    INDEX idx_collection_search_docs_lookup (tenant_id, collection_id, status, locale),
    FULLTEXT KEY idx_collection_search_docs_ft (title, body)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
