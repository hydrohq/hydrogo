package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/security"
)

type stubAuditSink struct {
	action string
	target string
	after  map[string]any
}

func (s *stubAuditSink) RecordDetails(_ context.Context, action, targetID string, _ []byte, after []byte) error {
	s.action = action
	s.target = targetID
	_ = json.Unmarshal(after, &s.after)
	return nil
}

func TestOnPremOllamaAndVLLMAdapterAndEgress(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "" {
			t.Fatalf("expected no Authorization header when local API key is empty, got %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "local-ok"}}],
			"usage": {"prompt_tokens": 120, "completion_tokens": 30, "total_tokens": 150}
		}`))
	}))
	defer srv.Close()

	t.Cleanup(func() {
		security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressOpen})
	})

	// 1. Open mode works with local loopback /v1 base path and zero APIKey
	adapter := NewAdapter(AdapterConfig{
		Provider: "vllm",
		Model:    "llama-3.1-8b",
		Endpoint: srv.URL + "/v1",
	})
	resp, err := adapter.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "ping"}}})
	if err != nil {
		t.Fatalf("local vllm adapter failed: %v", err)
	}
	if resp.Content != "local-ok" || resp.PromptTokens != 120 || resp.CompletionTokens != 30 || resp.TokensUsed != 150 || resp.Provider != "vllm" {
		t.Fatalf("unexpected local response: %+v", resp)
	}

	// 2. Airgapped egress blocks outbound local AI call
	security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressAirgapped})
	if _, err := adapter.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "ping"}}}); !errors.Is(err, security.ErrEgressBlocked) {
		t.Fatalf("expected ErrEgressBlocked under airgapped mode, got %v", err)
	}

	// 3. Allowlist permits explicit loopback host:port
	hostPort := strings.TrimPrefix(srv.URL, "http://")
	security.SetDefaultEgressPolicy(security.EgressPolicy{Mode: security.EgressAllowlist, AllowedHosts: []string{hostPort}})
	if _, err := adapter.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "ping"}}}); err != nil {
		t.Fatalf("expected allowlisted local AI endpoint to succeed, got %v", err)
	}
}

func TestAuditedAdapterEnforcesBudgetAndLogsAttribution(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "ok"}}],
			"usage": {"prompt_tokens": 500, "completion_tokens": 500, "total_tokens": 1000}
		}`))
	}))
	defer srv.Close()

	ledger := &MemoryLedger{}
	audit := &stubAuditSink{}
	fixedNow := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	governed := AuditedAdapter{
		Inner: NewAdapter(AdapterConfig{
			Provider: "ollama",
			Model:    "qwen2.5",
			Endpoint: srv.URL + "/v1",
			Client:   srv.Client(),
		}),
		Provider: "ollama",
		Model:    "qwen2.5",
		TenantID: "clinic-a",
		ActorID:  "user-1",
		Endpoint: srv.URL + "/v1",
		Pricing:  CostPricing{PromptMicroUSDPer1K: 1000, CompletionMicroUSDPer1K: 2000},
		Budget:   BudgetPolicy{MaxDailyTokens: 1500, MaxMonthlyTokens: 5000, MaxMonthlyMicroUSD: 10000},
		Ledger:   ledger,
		Audit:    audit,
		Now:      func() time.Time { return fixedNow },
	}

	// First call (1000 tokens, cost = 500 + 1000 = 1500 micro-USD) succeeds
	if _, err := governed.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}); err != nil {
		t.Fatalf("first call failed: %v", err)
	}
	daily, monthly, cost := ledger.Totals("clinic-a", fixedNow)
	if daily != 1000 || monthly != 1000 || cost != 1500 {
		t.Fatalf("unexpected ledger totals: daily=%d monthly=%d cost=%d", daily, monthly, cost)
	}
	if audit.action != "ai.completion" || audit.after["total_tokens"] != float64(1000) || audit.after["cost_micro_usd"] != float64(1500) {
		t.Fatalf("unexpected audit payload: action=%q after=%+v", audit.action, audit.after)
	}

	// Second call fits under 1500 daily tokens
	if _, err := governed.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi again"}}}); err != nil {
		t.Fatalf("second call failed: %v", err)
	}

	// Third call exceeds MaxDailyTokens (2000 >= 1500) before hitting upstream
	if _, err := governed.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "over budget"}}}); !errors.Is(err, ErrBudgetExceeded) {
		t.Fatalf("expected ErrBudgetExceeded on third call, got %v", err)
	}
}

func TestAuditedAdapterBudgetCheckIsAtomicUnderConcurrency(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		time.Sleep(25 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices": [{"message": {"role": "assistant", "content": "ok"}}],
			"usage": {"prompt_tokens": 500, "completion_tokens": 500, "total_tokens": 1000}
		}`))
	}))
	defer srv.Close()

	ledger := &MemoryLedger{}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	governed := AuditedAdapter{
		Inner: NewAdapter(AdapterConfig{
			Provider: "ollama",
			Model:    "qwen2.5",
			Endpoint: srv.URL + "/v1",
			Client:   srv.Client(),
		}),
		Provider: "ollama",
		TenantID: "clinic-a",
		Endpoint: srv.URL + "/v1",
		Budget:   BudgetPolicy{MaxDailyTokens: 1000},
		Ledger:   ledger,
		Now:      func() time.Time { return now },
	}

	const callers = 16
	var wg sync.WaitGroup
	var success, budgetErrors atomic.Int32
	for range callers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := governed.Generate(ctx, ChatRequest{Messages: []ChatMessage{{Role: "user", Content: "hi"}}}); err != nil {
				if errors.Is(err, ErrBudgetExceeded) {
					budgetErrors.Add(1)
				}
			} else {
				success.Add(1)
			}
		}()
	}
	wg.Wait()
	if success.Load() != 1 || budgetErrors.Load() != callers-1 {
		t.Fatalf("concurrent budget calls: success=%d budget_errors=%d, want 1/%d", success.Load(), budgetErrors.Load(), callers-1)
	}
	if daily, _, _ := ledger.Totals("clinic-a", now); daily != 1000 {
		t.Fatalf("daily tokens = %d, want 1000", daily)
	}
}

func TestMemoryLedgerKeepsBoundedEntriesAndBuckets(t *testing.T) {
	ledger := &MemoryLedger{}
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 5000; i++ {
		if err := ledger.RecordUsage(context.Background(), UsageEntry{
			TenantID: "clinic-a", TotalTokens: 10, CostMicroUSD: 5, CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(ledger.Entries()); got != maxMemoryLedgerEntries {
		t.Fatalf("entries length = %d, want bounded %d", got, maxMemoryLedgerEntries)
	}
	daily, monthly, cost := ledger.Totals("clinic-a", now)
	if daily != 50000 || monthly != 50000 || cost != 25000 {
		t.Fatalf("totals after pruning = daily:%d monthly:%d cost:%d", daily, monthly, cost)
	}
	// Historical days from earlier months are capped as well.
	for day := 0; day < 200; day++ {
		ts := now.AddDate(0, 0, -day-40)
		if err := ledger.RecordUsage(context.Background(), UsageEntry{TenantID: "clinic-a", TotalTokens: 1, CreatedAt: ts}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(ledger.tenants["clinic-a"].daily); got > maxDailyUsageBuckets {
		t.Fatalf("daily buckets = %d, want <= %d", got, maxDailyUsageBuckets)
	}
	if _, monthlyTokens, _ := ledger.Totals("clinic-a", now); monthlyTokens != 50000 {
		t.Fatalf("current month total changed by older pruning: %d", monthlyTokens)
	}
	for i := 0; i < maxMemoryLedgerTenants+300; i++ {
		tenant := fmt.Sprintf("tenant-%04d", i)
		if err := ledger.RecordUsage(context.Background(), UsageEntry{TenantID: tenant, TotalTokens: 1, CreatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(ledger.tenants); got > maxMemoryLedgerTenants {
		t.Fatalf("tenants tracked = %d, want <= %d", got, maxMemoryLedgerTenants)
	}
	// Per-tenant budget locks are released and removed.
	unlock := ledger.LockBudget("clinic-a")
	if len(ledger.locks) != 1 {
		t.Fatalf("active tenant locks = %d, want 1", len(ledger.locks))
	}
	unlock()
	if len(ledger.locks) != 0 {
		t.Fatalf("stale tenant locks remain: %d", len(ledger.locks))
	}
}
