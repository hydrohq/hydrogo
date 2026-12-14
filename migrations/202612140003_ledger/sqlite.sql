CREATE TABLE ledger_accounts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    currency TEXT NOT NULL,
    entity_type TEXT NOT NULL DEFAULT '',
    entity_id TEXT NOT NULL DEFAULT '',
    active INTEGER NOT NULL DEFAULT 1,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_ledger_accounts_code
    ON ledger_accounts(tenant_id, code);
CREATE INDEX idx_ledger_accounts_entity
    ON ledger_accounts(tenant_id, entity_type, entity_id);

CREATE TABLE ledger_journals (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    posted_at TEXT NOT NULL,
    reference_type TEXT NOT NULL DEFAULT '',
    reference_id TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    request_fingerprint TEXT NOT NULL DEFAULT '',
    memo TEXT NOT NULL DEFAULT '',
    reversed_by TEXT,
    reverses_id TEXT,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX idx_ledger_journals_idempotency
    ON ledger_journals(tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_ledger_journals_posted
    ON ledger_journals(tenant_id, posted_at);
CREATE INDEX idx_ledger_journals_ref
    ON ledger_journals(tenant_id, reference_type, reference_id);

CREATE TABLE ledger_lines (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    journal_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    debit_minor INTEGER NOT NULL DEFAULT 0,
    credit_minor INTEGER NOT NULL DEFAULT 0,
    memo TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    CHECK (debit_minor >= 0 AND credit_minor >= 0 AND NOT (debit_minor > 0 AND credit_minor > 0) AND (debit_minor > 0 OR credit_minor > 0))
);

CREATE INDEX idx_ledger_lines_account
    ON ledger_lines(tenant_id, account_id, created_at);
CREATE INDEX idx_ledger_lines_journal
    ON ledger_lines(tenant_id, journal_id);
