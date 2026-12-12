-- Ledger of atomic admin stock adjustments (+N/-N deltas) and CAS physical counts.
CREATE TABLE IF NOT EXISTS commerce_stock_movements (
    id TEXT PRIMARY KEY,
    tenant_id TEXT NOT NULL DEFAULT '',
    variant_id TEXT NOT NULL,
    delta INTEGER NOT NULL,
    available_before INTEGER NOT NULL CHECK (available_before >= 0),
    available_after INTEGER NOT NULL CHECK (available_after >= 0),
    kind TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    actor_id TEXT NOT NULL DEFAULT '',
    idempotency_key TEXT,
    created_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_commerce_stock_movements_variant
    ON commerce_stock_movements(tenant_id, variant_id, created_at DESC);

CREATE UNIQUE INDEX IF NOT EXISTS idx_commerce_stock_movements_idem
    ON commerce_stock_movements(tenant_id, idempotency_key);

ALTER TABLE commerce_stock_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE commerce_stock_movements FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS hydrogo_tenant_isolation ON commerce_stock_movements;
CREATE POLICY hydrogo_tenant_isolation ON commerce_stock_movements
    FOR ALL
    USING (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''))
    WITH CHECK (tenant_id = coalesce(current_setting('app.current_tenant_id', true), ''));
