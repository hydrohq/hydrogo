package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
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
