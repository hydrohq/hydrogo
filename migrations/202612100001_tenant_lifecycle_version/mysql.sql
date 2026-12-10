ALTER TABLE tenant_governance ADD COLUMN version BIGINT NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN archived_at DATETIME(6) NULL;
