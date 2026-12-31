package mcp

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToolsMaxCoverage(t *testing.T) {
	h := NewHandler(Config{})

	// requireTypeAccess with unknown type returns nil (not restricted).
	if err := h.requireTypeAccess(context.Background(), "unknown_type", false); err != nil {
		t.Fatalf("unexpected requireTypeAccess error: %v", err)
	}
	// toolListContentTypes succeeds with empty registry.
	res, err := h.toolListContentTypes(context.Background())
	if err != nil || res.IsError {
		t.Fatalf("toolListContentTypes: res=%+v err=%v", res, err)
	}
	// toolSystemVerifyAudit reports unsupported without live SQL DB.
	res, err = h.toolSystemVerifyAudit(context.Background())
	if err != nil || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, `"supported": false`) {
		t.Fatalf("toolSystemVerifyAudit: res=%+v err=%v", res, err)
	}
	// handleResourcesRead returns JSON-RPC error for unknown URI and malformed params.
	rec := httptest.NewRecorder()
	h.handleResourcesRead(context.Background(), rec, JSONRPCRequest{ID: 1, Params: json.RawMessage(`{"uri":"hydrogo://unknown"}`)})
	if !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("expected error response for unknown URI, got %s", rec.Body.String())
	}
	rec = httptest.NewRecorder()
	h.handleResourcesRead(context.Background(), rec, JSONRPCRequest{ID: 2, Params: json.RawMessage(`{bad`)})
	if !strings.Contains(rec.Body.String(), `"error"`) {
		t.Fatalf("expected error response for malformed params, got %s", rec.Body.String())
	}
}
