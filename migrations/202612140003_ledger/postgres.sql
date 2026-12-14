CREATE TABLE ledger_accounts (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    code TEXT NOT NULL,
    name TEXT NOT NULL,
    type TEXT NOT NULL,
    currency TEXT NOT NULL,
    entity_type TEXT NOT NULL DEFAULT '',
    entity_id TEXT NOT NULL DEFAULT '',
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_at TIMESTAMPTZ NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_ledger_accounts_code
    ON ledger_accounts(tenant_id, code);
CREATE INDEX idx_ledger_accounts_entity
    ON ledger_accounts(tenant_id, entity_type, entity_id);

ALTER TABLE ledger_accounts ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_accounts FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON ledger_accounts;
CREATE POLICY hydrogo_tenant_isolation ON ledger_accounts
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

CREATE TABLE ledger_journals (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    posted_at TIMESTAMPTZ NOT NULL,
    reference_type TEXT NOT NULL DEFAULT '',
    reference_id TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    request_fingerprint TEXT NOT NULL DEFAULT '',
    memo TEXT NOT NULL DEFAULT '',
    reversed_by TEXT,
    reverses_id TEXT,
    created_by TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL
);

CREATE UNIQUE INDEX idx_ledger_journals_idempotency
    ON ledger_journals(tenant_id, idempotency_key)
    WHERE idempotency_key IS NOT NULL AND idempotency_key <> '';
CREATE INDEX idx_ledger_journals_posted
    ON ledger_journals(tenant_id, posted_at);
CREATE INDEX idx_ledger_journals_ref
    ON ledger_journals(tenant_id, reference_type, reference_id);

ALTER TABLE ledger_journals ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_journals FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON ledger_journals;
CREATE POLICY hydrogo_tenant_isolation ON ledger_journals
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));

CREATE TABLE ledger_lines (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    journal_id TEXT NOT NULL,
    account_id TEXT NOT NULL,
    debit_minor BIGINT NOT NULL DEFAULT 0,
    credit_minor BIGINT NOT NULL DEFAULT 0,
    memo TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL,
    CHECK (debit_minor >= 0 AND credit_minor >= 0 AND NOT (debit_minor > 0 AND credit_minor > 0) AND (debit_minor > 0 OR credit_minor > 0))
);

CREATE INDEX idx_ledger_lines_account
    ON ledger_lines(tenant_id, account_id, created_at);
CREATE INDEX idx_ledger_lines_journal
    ON ledger_lines(tenant_id, journal_id);

ALTER TABLE ledger_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE ledger_lines FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON ledger_lines;
CREATE POLICY hydrogo_tenant_isolation ON ledger_lines
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
