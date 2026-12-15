package tenant

// defaultAIBudget derives the daily token and monthly cost caps from the
// plan's monthly token quota so the copilot budget policy inside the AI
// ledger is enforced instead of silently comparing against zero (unlimited).
func defaultAIBudget(plan string, monthlyTokens int64) AIBudget {
	if monthlyTokens <= 0 {
		monthlyTokens = 500000
	}
	daily := monthlyTokens / 20
	switch plan {
	case PlanVIP:
		if daily < 500000 {
			daily = 500000
		}
	case PlanPro:
		if daily < 100000 {
			daily = 100000
		}
	default:
		if daily < 25000 {
			daily = 25000
		}
	}
	// One micro-USD per token is a conservative default ceiling; operators can
	// raise it when UpsertGovernance persists an explicit AIBudget.
	return AIBudget{
		MaxDailyTokens:     daily,
		MaxMonthlyTokens:   monthlyTokens,
		MaxMonthlyMicroUSD: monthlyTokens,
	}
}

// resolveAIBudget fills missing budget caps from the plan preset before a
// governance row is persisted or read, preserving any explicit caps.
func resolveAIBudget(gov *Governance) {
	if gov == nil {
		return
	}
	defaults := defaultAIBudget(gov.Plan, gov.AIMonthlyTokenLimit)
	if gov.AIBudget.MaxDailyTokens <= 0 {
		gov.AIBudget.MaxDailyTokens = defaults.MaxDailyTokens
	}
	if gov.AIBudget.MaxMonthlyTokens <= 0 {
		gov.AIBudget.MaxMonthlyTokens = defaults.MaxMonthlyTokens
	}
	if gov.AIBudget.MaxMonthlyMicroUSD <= 0 {
		gov.AIBudget.MaxMonthlyMicroUSD = defaults.MaxMonthlyMicroUSD
	}
}
