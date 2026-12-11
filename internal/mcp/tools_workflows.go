package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hydrohq/hydrogo/internal/workflows"
)

func (h *Handler) workflowTools() []Tool {
	if h.cfg.Workflows == nil && h.cfg.WorkflowStore == nil {
		return nil
	}
	return []Tool{
		{
			Name:        "workflow_list",
			Description: "List configured durable YAML workflow definitions and their triggers and steps.",
			InputSchema: map[string]any{
				"type": "object",
			},
		},
		{
			Name:        "workflow_runs",
			Description: "List recent durable workflow runs with optional workflow_id, status, and limit filters.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"workflow_id": map[string]any{"type": "string", "description": "Filter by workflow definition ID"},
					"status":      map[string]any{"type": "string", "description": "Filter by status (pending, running, waiting, completed, failed)"},
					"limit":       map[string]any{"type": "integer", "description": "Maximum runs to return (1-200, default 20)"},
				},
			},
		},
	}
}

func (h *Handler) toolWorkflowList(_ context.Context) (ToolCallResult, error) {
	if h.cfg.Workflows == nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "workflows module is not active"}}}, nil
	}
	defs := h.cfg.Workflows()
	if defs == nil {
		defs = []workflows.Definition{}
	}
	data, err := json.MarshalIndent(map[string]any{"workflows": defs, "count": len(defs)}, "", "  ")
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
	}
	return ToolCallResult{Content: []ToolContent{{Type: "text", Text: string(data)}}}, nil
}

func (h *Handler) toolWorkflowRuns(ctx context.Context, rawArgs json.RawMessage) (ToolCallResult, error) {
	if h.cfg.WorkflowStore == nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "workflow store is not active"}}}, nil
	}
	var args struct {
		WorkflowID string `json:"workflow_id"`
		Status     string `json:"status"`
		Limit      int    `json:"limit"`
	}
	if len(strings.TrimSpace(string(rawArgs))) > 0 {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: "invalid arguments: " + err.Error()}}}, nil
		}
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	runs, err := h.cfg.WorkflowStore.ListRuns(ctx, workflows.ListRunsFilter{
		WorkflowID: strings.TrimSpace(args.WorkflowID),
		Status:     workflows.Status(strings.TrimSpace(args.Status)),
		Limit:      limit,
	})
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: fmt.Sprintf("list runs failed: %v", err)}}}, nil
	}
	if runs == nil {
		runs = []workflows.Run{}
	}
	data, err := json.MarshalIndent(map[string]any{"runs": runs, "count": len(runs)}, "", "  ")
	if err != nil {
		return ToolCallResult{IsError: true, Content: []ToolContent{{Type: "text", Text: err.Error()}}}, nil
	}
	return ToolCallResult{Content: []ToolContent{{Type: "text", Text: string(data)}}}, nil
}
