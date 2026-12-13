package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

// ErrBudgetExceeded is returned fail-closed when a tenant exceeds configured AI token or cost caps.
var ErrBudgetExceeded = errors.New("ai: token or cost budget exceeded")

// CostPricing defines exact integer micro-USD rates per 1,000 tokens (1 USD = 1,000,000 micro-USD).
type CostPricing struct {
	PromptMicroUSDPer1K     int64 `json:"prompt_micro_usd_per_1k"`
	CompletionMicroUSDPer1K int64 `json:"completion_micro_usd_per_1k"`
}

// EstimateMicroUSD computes exact integer micro-USD spend without floating-point drift.
func (c CostPricing) EstimateMicroUSD(promptTokens, completionTokens, totalTokens int64) int64 {
	if c.PromptMicroUSDPer1K <= 0 && c.CompletionMicroUSDPer1K <= 0 {
		return 0
	}
	if promptTokens > 0 || completionTokens > 0 {
		promptCost := (promptTokens * c.PromptMicroUSDPer1K) / 1000
		compCost := (completionTokens * c.CompletionMicroUSDPer1K) / 1000
		return promptCost + compCost
	}
	if totalTokens > 0 {
		avgRate := c.PromptMicroUSDPer1K
		if c.CompletionMicroUSDPer1K > avgRate {
			avgRate = c.CompletionMicroUSDPer1K
		}
		return (totalTokens * avgRate) / 1000
	}
	return 0
}

// BudgetPolicy bounds daily/monthly token usage and monthly micro-USD spend per tenant.
type BudgetPolicy struct {
	MaxDailyTokens     int64 `json:"max_daily_tokens,omitempty"`
	MaxMonthlyTokens   int64 `json:"max_monthly_tokens,omitempty"`
	MaxMonthlyMicroUSD int64 `json:"max_monthly_micro_usd,omitempty"`
}

// UsageEntry records attribution, latency, token counts, and cost for a single AI completion call.
type UsageEntry struct {
	TenantID         string    `json:"tenant_id"`
	ActorID          string    `json:"actor_id,omitempty"`
	Provider         string    `json:"provider"`
	Model            string    `json:"model"`
	PromptTokens     int64     `json:"prompt_tokens"`
	CompletionTokens int64     `json:"completion_tokens"`
	TotalTokens      int64     `json:"total_tokens"`
	CostMicroUSD     int64     `json:"cost_micro_usd"`
	LatencyMs        int64     `json:"latency_ms"`
	Succeeded        bool      `json:"succeeded"`
	ErrorCode        string    `json:"error_code,omitempty"`
	CreatedAt        time.Time `json:"created_at"`
}

// UsageRecorder enforces tenant AI budgets and persists metering entries.
type UsageRecorder interface {
	CheckBudget(ctx context.Context, tenantID string, policy BudgetPolicy, now time.Time) error
	RecordUsage(ctx context.Context, entry UsageEntry) error
}

// AuditSink records structured completion metadata into the repository audit log without creating package cycles.
type AuditSink interface {
	RecordDetails(ctx context.Context, action, targetID string, before, after []byte) error
}

// MemoryLedger provides thread-safe in-memory AI token/cost tracking and budget enforcement.
type MemoryLedger struct {
	mu      sync.RWMutex
	entries []UsageEntry
}

// CheckBudget verifies whether tenantID has remaining daily/monthly token and cost budget at now.
func (m *MemoryLedger) CheckBudget(_ context.Context, tenantID string, policy BudgetPolicy, now time.Time) error {
	if m == nil {
		return nil
	}
	dailyTokens, monthlyTokens, monthlyCost := m.Totals(tenantID, now)
	if policy.MaxDailyTokens > 0 && dailyTokens >= policy.MaxDailyTokens {
		return fmt.Errorf("%w: daily tokens %d >= %d", ErrBudgetExceeded, dailyTokens, policy.MaxDailyTokens)
	}
	if policy.MaxMonthlyTokens > 0 && monthlyTokens >= policy.MaxMonthlyTokens {
		return fmt.Errorf("%w: monthly tokens %d >= %d", ErrBudgetExceeded, monthlyTokens, policy.MaxMonthlyTokens)
	}
	if policy.MaxMonthlyMicroUSD > 0 && monthlyCost >= policy.MaxMonthlyMicroUSD {
		return fmt.Errorf("%w: monthly cost %d micro-usd >= %d", ErrBudgetExceeded, monthlyCost, policy.MaxMonthlyMicroUSD)
	}
	return nil
}

// RecordUsage appends an immutable usage entry to the in-memory ledger.
func (m *MemoryLedger) RecordUsage(_ context.Context, entry UsageEntry) error {
	if m == nil {
		return nil
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	m.mu.Lock()
	m.entries = append(m.entries, entry)
	m.mu.Unlock()
	return nil
}

// Totals computes daily tokens, monthly tokens, and monthly micro-USD spend for tenantID at now (UTC).
func (m *MemoryLedger) Totals(tenantID string, now time.Time) (dailyTokens, monthlyTokens, monthlyMicroUSD int64) {
	if m == nil {
		return 0, 0, 0
	}
	utcNow := now.UTC()
	dayKey := utcNow.Format("2006-01-02")
	monthKey := utcNow.Format("2006-01")
	target := strings.TrimSpace(tenantID)
	if target == "" {
		target = "default"
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, entry := range m.entries {
		entryTenant := strings.TrimSpace(entry.TenantID)
		if entryTenant == "" {
			entryTenant = "default"
		}
		if entryTenant != target {
			continue
		}
		ts := entry.CreatedAt.UTC()
		if ts.Format("2006-01") == monthKey {
			monthlyTokens += entry.TotalTokens
			monthlyMicroUSD += entry.CostMicroUSD
		}
		if ts.Format("2006-01-02") == dayKey {
			dailyTokens += entry.TotalTokens
		}
	}
	return dailyTokens, monthlyTokens, monthlyMicroUSD
}

// Entries returns a copy of all recorded usage entries.
func (m *MemoryLedger) Entries() []UsageEntry {
	if m == nil {
		return nil
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return append([]UsageEntry(nil), m.entries...)
}

// AuditedAdapter enforces egress policy, checks tenant budget fail-closed,
// executes Inner.Generate, and logs token/cost/latency attribution to Ledger + Audit.
type AuditedAdapter struct {
	Inner    Adapter
	Provider string
	Model    string
	TenantID string
	ActorID  string
	Endpoint string
	Pricing  CostPricing
	Budget   BudgetPolicy
	Ledger   UsageRecorder
	Audit    AuditSink
	Egress   *security.EgressPolicy
	Now      func() time.Time
}

// Generate runs the governed AI completion flow with egress, budget, metering, and audit logging.
func (a AuditedAdapter) Generate(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	if a.Inner == nil {
		return ChatResponse{}, ErrProvider
	}
	now := time.Now().UTC()
	if a.Now != nil {
		now = a.Now().UTC()
	}
	tenantID := strings.TrimSpace(a.TenantID)
	if tenantID == "" {
		tenantID = "default"
	}
	if strings.TrimSpace(a.Endpoint) != "" {
		policy := security.DefaultEgressPolicy()
		if a.Egress != nil {
			policy = *a.Egress
		}
		if err := policy.CheckURL(a.Endpoint); err != nil {
			return ChatResponse{}, fmt.Errorf("%w: %w", ErrProvider, err)
		}
	}
	if a.Ledger != nil {
		if err := a.Ledger.CheckBudget(ctx, tenantID, a.Budget, now); err != nil {
			return ChatResponse{}, err
		}
	}

	start := time.Now()
	resp, err := a.Inner.Generate(ctx, req)
	latencyMs := resp.LatencyMs
	if latencyMs <= 0 {
		latencyMs = time.Since(start).Milliseconds()
	}

	provider := strings.TrimSpace(resp.Provider)
	if provider == "" {
		provider = strings.TrimSpace(a.Provider)
	}
	model := strings.TrimSpace(resp.Model)
	if model == "" {
		model = strings.TrimSpace(a.Model)
	}
	costMicroUSD := a.Pricing.EstimateMicroUSD(resp.PromptTokens, resp.CompletionTokens, resp.TokensUsed)
	entry := UsageEntry{
		TenantID:         tenantID,
		ActorID:          strings.TrimSpace(a.ActorID),
		Provider:         provider,
		Model:            model,
		PromptTokens:     resp.PromptTokens,
		CompletionTokens: resp.CompletionTokens,
		TotalTokens:      resp.TokensUsed,
		CostMicroUSD:     costMicroUSD,
		LatencyMs:        latencyMs,
		Succeeded:        err == nil,
		CreatedAt:        now,
	}
	if err != nil {
		entry.ErrorCode = classifyAIError(err)
	}
	if a.Ledger != nil {
		_ = a.Ledger.RecordUsage(ctx, entry)
	}
	if a.Audit != nil {
		details, marshalErr := json.Marshal(map[string]any{
			"provider":          entry.Provider,
			"model":             entry.Model,
			"prompt_tokens":     entry.PromptTokens,
			"completion_tokens": entry.CompletionTokens,
			"total_tokens":      entry.TotalTokens,
			"cost_micro_usd":    entry.CostMicroUSD,
			"latency_ms":        entry.LatencyMs,
			"succeeded":         entry.Succeeded,
			"error_code":        entry.ErrorCode,
		})
		if marshalErr == nil {
			target := provider + ":" + model
			if target == ":" {
				target = "ai"
			}
			_ = a.Audit.RecordDetails(ctx, "ai.completion", target, nil, details)
		}
	}
	return resp, err
}

func classifyAIError(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, security.ErrEgressBlocked):
		return "egress_blocked"
	case errors.Is(err, ErrBudgetExceeded):
		return "budget_exceeded"
	case errors.Is(err, ErrProvider):
		return "provider_error"
	default:
		return "execution_error"
	}
}
