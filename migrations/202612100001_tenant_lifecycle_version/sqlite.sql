ALTER TABLE tenant_governance ADD COLUMN version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN archived_at TEXT NOT NULL DEFAULT '';
