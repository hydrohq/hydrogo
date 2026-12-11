package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hydrohq/hydrogo/internal/auth"
	"github.com/hydrohq/hydrogo/internal/collections"
	"github.com/hydrohq/hydrogo/internal/workflows"
)

type mockWorkflowStore struct {
	runs []workflows.Run
}

func (m *mockWorkflowStore) CreateRun(_ context.Context, run workflows.Run) (workflows.Run, bool, error) {
	m.runs = append(m.runs, run)
	return run, true, nil
}
func (m *mockWorkflowStore) GetRun(_ context.Context, id string) (workflows.Run, error) {
	for _, r := range m.runs {
		if r.ID == id {
			return r, nil
		}
	}
	return workflows.Run{}, workflows.ErrRunNotFound
}
func (m *mockWorkflowStore) ListRuns(_ context.Context, filter workflows.ListRunsFilter) ([]workflows.Run, error) {
	var out []workflows.Run
	for _, r := range m.runs {
		if filter.WorkflowID != "" && r.WorkflowID != filter.WorkflowID {
			continue
		}
		if filter.Status != "" && r.Status != filter.Status {
			continue
		}
		out = append(out, r)
	}
	return out, nil
}
func (m *mockWorkflowStore) ListSteps(_ context.Context, _ string) ([]workflows.StepExecution, error) {
	return nil, nil
}
func (m *mockWorkflowStore) ClaimDueRun(_ context.Context, _ string, _ time.Time, _ time.Duration) (workflows.Run, string, bool, error) {
	return workflows.Run{}, "", false, nil
}
func (m *mockWorkflowStore) UpsertStep(_ context.Context, _ workflows.StepExecution) error {
	return nil
}
func (m *mockWorkflowStore) CheckpointRun(_ context.Context, _, _, _ string, _ workflows.Status, _ int, _, _ string, _ time.Time, _ int, _ string, _ *time.Time) error {
	return nil
}
func (m *mockWorkflowStore) ReplayRun(_ context.Context, _ string, _ time.Time) (workflows.Run, error) {
	return workflows.Run{}, workflows.ErrRunNotFound
}

func TestWorkflowToolsGatingAndExecution(t *testing.T) {
	repo := newMockRepo()
	svc := collections.Service{Repository: repo}

	// 1. Disabled when Workflows/WorkflowStore are nil.
	disabledHandler := NewHandler(Config{CollectionService: svc})
	listReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	listRec := httptest.NewRecorder()
	disabledHandler.ServeHTTP(listRec, listReq)
	if listRec.Code != http.StatusOK {
		t.Fatalf("tools/list status = %d", listRec.Code)
	}
	if bytes.Contains(listRec.Body.Bytes(), []byte("workflow_list")) {
		t.Fatalf("workflow tools must not appear when unconfigured: %s", listRec.Body.String())
	}

	// 2. Enabled: workflow_list and workflow_runs return expected JSON and enforce auth scopes.
	now := time.Now().UTC()
	wfStore := &mockWorkflowStore{
		runs: []workflows.Run{
			{ID: "wfr_1", WorkflowID: "welcome", Status: workflows.StatusCompleted, UpdatedAt: now, CreatedAt: now, NextRunAt: now},
			{ID: "wfr_2", WorkflowID: "sync", Status: workflows.StatusFailed, UpdatedAt: now, CreatedAt: now, NextRunAt: now},
		},
	}
	enabledHandler := NewHandler(Config{
		CollectionService: svc,
		RequireAuth:       true,
		Workflows: func() []workflows.Definition {
			return []workflows.Definition{
				{ID: "welcome", Trigger: workflows.Trigger{Event: "member.registered"}, Steps: []workflows.Step{{ID: "s1", Action: "delay", Duration: "1m"}}},
			}
		},
		WorkflowStore: wfStore,
	})

	// Unauthenticated tools/call fails.
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"workflow_list","arguments":{}}}`))
	unauthRec := httptest.NewRecorder()
	enabledHandler.ServeHTTP(unauthRec, unauthReq)
	var unauthRPC JSONRPCResponse
	if err := json.Unmarshal(unauthRec.Body.Bytes(), &unauthRPC); err != nil || unauthRPC.Error == nil {
		t.Fatalf("expected auth error, got %s", unauthRec.Body.String())
	}

	// Authenticated principal with agent:read succeeds for workflow_list and workflow_runs.
	readCtx := auth.WithPrincipal(context.Background(), auth.Principal{Kind: auth.PrincipalAPIKey, TokenID: "agent-1", Scopes: []string{"agent:read"}})
	listCallReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"workflow_list","arguments":{}}}`)).WithContext(readCtx)
	listCallRec := httptest.NewRecorder()
	enabledHandler.ServeHTTP(listCallRec, listCallReq)
	if !bytes.Contains(listCallRec.Body.Bytes(), []byte("welcome")) {
		t.Fatalf("expected welcome workflow in output: %s", listCallRec.Body.String())
	}

	runsCallReq := httptest.NewRequest(http.MethodPost, "/api/v1/mcp", bytes.NewBufferString(`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"workflow_runs","arguments":{"status":"failed"}}}`)).WithContext(readCtx)
	runsCallRec := httptest.NewRecorder()
	enabledHandler.ServeHTTP(runsCallRec, runsCallReq)
	bodyStr := runsCallRec.Body.String()
	if !strings.Contains(bodyStr, "wfr_2") || strings.Contains(bodyStr, "wfr_1") {
		t.Fatalf("expected only failed wfr_2 in filtered runs output: %s", bodyStr)
	}
}
