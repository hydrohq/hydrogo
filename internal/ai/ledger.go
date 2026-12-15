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

const (
	maxMemoryLedgerEntries = 1024
	maxMemoryLedgerTenants = 1024
	maxDailyUsageBuckets   = 64
	maxMonthlyUsageBuckets = 24
)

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

// BudgetLocker is implemented by ledgers that can serialize budget check,
// completion call and usage recording for one tenant.
type BudgetLocker interface {
	LockBudget(tenantID string) func()
}

// AuditSink records structured completion metadata into the repository audit log without creating package cycles.
type AuditSink interface {
	RecordDetails(ctx context.Context, action, targetID string, before, after []byte) error
}

type usageTotals struct {
	tokens int64
	cost   int64
}

type tenantUsageBuckets struct {
	daily    map[string]int64
	monthly  map[string]usageTotals
	lastSeen time.Time
}

type tenantBudgetLock struct {
	mu   sync.Mutex
	refs int
}

// MemoryLedger provides thread-safe, memory-bounded in-memory AI token/cost
// tracking and budget enforcement. Daily and monthly rollups are kept as
// bounded buckets while a capped ring of recent entries serves inspection.
type MemoryLedger struct {
	mu      sync.Mutex
	entries []UsageEntry
	tenants map[string]*tenantUsageBuckets
	locks   map[string]*tenantBudgetLock
}

func normalizeLedgerTenant(tenantID string) string {
	target := strings.TrimSpace(tenantID)
	if target == "" {
		return "default"
	}
	return target
}

// LockBudget serializes budget check, provider call and usage recording for a
// tenant so concurrent requests cannot all pass the same stale budget check.
func (m *MemoryLedger) LockBudget(tenantID string) func() {
	if m == nil {
		return func() {}
	}
	target := normalizeLedgerTenant(tenantID)
	m.mu.Lock()
	if m.locks == nil {
		m.locks = make(map[string]*tenantBudgetLock)
	}
	lock, ok := m.locks[target]
	if !ok {
		lock = &tenantBudgetLock{}
		m.locks[target] = lock
	}
	lock.refs++
	m.mu.Unlock()

	lock.mu.Lock()
	return func() {
		lock.mu.Unlock()
		m.mu.Lock()
		lock.refs--
		if lock.refs == 0 {
			delete(m.locks, target)
		}
		m.mu.Unlock()
	}
}

// CheckBudget verifies whether tenantID has remaining daily/monthly token and cost budget at now.
func (m *MemoryLedger) CheckBudget(_ context.Context, tenantID string, policy BudgetPolicy, now time.Time) error {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	dailyTokens, monthlyTokens, monthlyCost := m.totalsLocked(normalizeLedgerTenant(tenantID), now)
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

// RecordUsage appends an immutable usage entry to the in-memory ledger and
// updates the bounded daily/monthly rollup buckets.
func (m *MemoryLedger) RecordUsage(_ context.Context, entry UsageEntry) error {
	if m == nil {
		return nil
	}
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	target := normalizeLedgerTenant(entry.TenantID)
	ts := entry.CreatedAt.UTC()

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tenants == nil {
		m.tenants = make(map[string]*tenantUsageBuckets)
	}
	buckets, ok := m.tenants[target]
	if !ok {
		if len(m.tenants) >= maxMemoryLedgerTenants {
			m.evictOldestTenantLocked()
		}
		buckets = &tenantUsageBuckets{daily: make(map[string]int64), monthly: make(map[string]usageTotals)}
		m.tenants[target] = buckets
	}
	buckets.lastSeen = ts
	dayKey := ts.Format("2006-01-02")
	monthKey := ts.Format("2006-01")
	if _, exists := buckets.daily[dayKey]; !exists && len(buckets.daily) >= maxDailyUsageBuckets {
		evictOldestKey(buckets.daily)
	}
	buckets.daily[dayKey] += entry.TotalTokens
	if _, exists := buckets.monthly[monthKey]; !exists && len(buckets.monthly) >= maxMonthlyUsageBuckets {
		evictOldestKey(buckets.monthly)
	}
	totals := buckets.monthly[monthKey]
	totals.tokens += entry.TotalTokens
	totals.cost += entry.CostMicroUSD
	buckets.monthly[monthKey] = totals

	if len(m.entries) < maxMemoryLedgerEntries {
		m.entries = append(m.entries, entry)
	} else {
		copy(m.entries, m.entries[1:])
		m.entries[len(m.entries)-1] = entry
	}
	return nil
}

func evictOldestKey[V any](buckets map[string]V) {
	oldest := ""
	for key := range buckets {
		if oldest == "" || key < oldest {
			oldest = key
		}
	}
	if oldest != "" {
		delete(buckets, oldest)
	}
}

func (m *MemoryLedger) evictOldestTenantLocked() {
	oldestTenant := ""
	var oldestSeen time.Time
	for name, buckets := range m.tenants {
		if oldestTenant == "" || buckets.lastSeen.Before(oldestSeen) || (buckets.lastSeen.Equal(oldestSeen) && name < oldestTenant) {
			oldestTenant = name
			oldestSeen = buckets.lastSeen
		}
	}
	if oldestTenant != "" {
		delete(m.tenants, oldestTenant)
	}
}

func (m *MemoryLedger) totalsLocked(target string, now time.Time) (dailyTokens, monthlyTokens, monthlyMicroUSD int64) {
	if m == nil || m.tenants == nil {
		return 0, 0, 0
	}
	utcNow := now.UTC()
	buckets, ok := m.tenants[target]
	if !ok {
		return 0, 0, 0
	}
	dailyTokens = buckets.daily[utcNow.Format("2006-01-02")]
	monthly := buckets.monthly[utcNow.Format("2006-01")]
	return dailyTokens, monthly.tokens, monthly.cost
}

// Totals computes daily tokens, monthly tokens, and monthly micro-USD spend for tenantID at now (UTC).
func (m *MemoryLedger) Totals(tenantID string, now time.Time) (dailyTokens, monthlyTokens, monthlyMicroUSD int64) {
	if m == nil {
		return 0, 0, 0
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.totalsLocked(normalizeLedgerTenant(tenantID), now)
}

// Entries returns a copy of the most recent recorded usage entries (bounded).
func (m *MemoryLedger) Entries() []UsageEntry {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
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
		if locker, ok := a.Ledger.(BudgetLocker); ok {
			unlock := locker.LockBudget(tenantID)
			defer unlock()
		}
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
