ALTER TABLE tenant_governance ADD COLUMN ai_budget_daily_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN ai_budget_monthly_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN ai_budget_monthly_micro_usd INTEGER NOT NULL DEFAULT 0;
