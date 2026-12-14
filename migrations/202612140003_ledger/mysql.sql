CREATE TABLE ledger_accounts (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    code VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    type VARCHAR(32) NOT NULL,
    currency VARCHAR(8) NOT NULL,
    entity_type VARCHAR(64) NOT NULL DEFAULT '',
    entity_id VARCHAR(128) NOT NULL DEFAULT '',
    active TINYINT(1) NOT NULL DEFAULT 1,
    created_at DATETIME(6) NOT NULL,
    updated_at DATETIME(6) NOT NULL,
    UNIQUE KEY idx_ledger_accounts_code (tenant_id, code),
    INDEX idx_ledger_accounts_entity (tenant_id, entity_type, entity_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE ledger_journals (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    posted_at DATETIME(6) NOT NULL,
    reference_type VARCHAR(64) NOT NULL DEFAULT '',
    reference_id VARCHAR(128) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(191) NULL,
    request_fingerprint VARCHAR(128) NOT NULL DEFAULT '',
    memo TEXT NOT NULL,
    reversed_by VARCHAR(128) NULL,
    reverses_id VARCHAR(128) NULL,
    created_by VARCHAR(128) NOT NULL DEFAULT '',
    created_at DATETIME(6) NOT NULL,
    UNIQUE KEY idx_ledger_journals_idempotency (tenant_id, idempotency_key),
    INDEX idx_ledger_journals_posted (tenant_id, posted_at),
    INDEX idx_ledger_journals_ref (tenant_id, reference_type, reference_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;

CREATE TABLE ledger_lines (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    journal_id VARCHAR(128) NOT NULL,
    account_id VARCHAR(128) NOT NULL,
    debit_minor BIGINT NOT NULL DEFAULT 0,
    credit_minor BIGINT NOT NULL DEFAULT 0,
    memo TEXT NOT NULL,
    created_at DATETIME(6) NOT NULL,
    CONSTRAINT chk_ledger_lines_amounts CHECK (debit_minor >= 0 AND credit_minor >= 0 AND NOT (debit_minor > 0 AND credit_minor > 0) AND (debit_minor > 0 OR credit_minor > 0)),
    INDEX idx_ledger_lines_account (tenant_id, account_id, created_at),
    INDEX idx_ledger_lines_journal (tenant_id, journal_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
