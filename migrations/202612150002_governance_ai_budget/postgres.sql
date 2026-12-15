ALTER TABLE tenant_governance ADD COLUMN ai_budget_daily_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN ai_budget_monthly_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE tenant_governance ADD COLUMN ai_budget_monthly_micro_usd BIGINT NOT NULL DEFAULT 0;
