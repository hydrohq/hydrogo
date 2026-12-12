-- Ledger of atomic admin stock adjustments (+N/-N deltas) and CAS physical counts.
CREATE TABLE IF NOT EXISTS commerce_stock_movements (
    id VARCHAR(128) PRIMARY KEY,
    tenant_id VARCHAR(128) NOT NULL DEFAULT '',
    variant_id VARCHAR(128) NOT NULL,
    delta INTEGER NOT NULL,
    available_before INTEGER NOT NULL CHECK (available_before >= 0),
    available_after INTEGER NOT NULL CHECK (available_after >= 0),
    kind VARCHAR(32) NOT NULL,
    note TEXT NOT NULL,
    actor_id VARCHAR(128) NOT NULL DEFAULT '',
    idempotency_key VARCHAR(191) NULL,
    created_at DATETIME(6) NOT NULL,
    KEY idx_commerce_stock_movements_variant (tenant_id, variant_id, created_at),
    UNIQUE KEY idx_commerce_stock_movements_idem (tenant_id, idempotency_key)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4;
